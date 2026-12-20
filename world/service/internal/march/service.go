// Package march 负责行军状态、单位校验、返程/采集/增援收尾与持久化。
// 跨域副作用（事件、推送、集结、地块）通过 Host 接口交回组合根编排。
package march

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	logx "github.com/zhenhuasu/mgame/core/log"
	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
	worldpb "github.com/zhenhuasu/mgame/worlddata/pb"
)

var log = logx.New("world.service")

// Options 是行军域不可变配置。
type Options struct {
	WorldID         int64
	MapVersion      int32
	MsPerTile       int64
	MaxPerRole      int32
	MaxUnitsPerSide int32
	CollectMaxMs    int64
}

// Repo 是行军包所需的最小持久化接口。
type Repo interface {
	NextID(ctx context.Context, worldID int64, kind string) (int64, error)
	SaveMarch(ctx context.Context, march *model.March) error
}

// DueScheduler 安排 March 的到期回调，由根包 timer.Index 适配。
type DueScheduler interface {
	ScheduleMarch(march *model.March)
}

// Host 提供跨域动作，避免 march 包反向依赖根 service 或 battle 包。
type Host interface {
	NewEvent(roleID int64, typ pb.WorldEventType, marchID, battleID, tileID, clientSeq int64, reason string) *pb.WorldEvent
	DispatchEvent(ev *pb.WorldEvent)
	Push(roleIDs []int64, msg interface{})
	RetireRally(ctx context.Context, rallyID int64)
	FindPath(ctx context.Context, x1, z1, x2, z2 int32) ([]int32, error)
	ResourceStockAt(tile *model.Tile, now int64) int64
	Tile(tileID int64) *model.Tile
	SaveTile(ctx context.Context, tile *model.Tile)
	MarkChunkDirty(chunkID int64)
}

// Service 持有全部运行中行军状态，并复用根包传入的共享世界锁。
type Service struct {
	mu       *sync.Mutex
	opts     Options
	repo     Repo
	units    map[int64]*worldpb.Unit
	due      DueScheduler
	host     Host
	marches  map[int64]*model.March
	byRole   map[int64]map[int64]struct{}
	byClient map[string]int64
}

// New 构造行军服务；mu 必须由根包传入以保持与地块/战斗状态串行。
func New(mu *sync.Mutex, opts Options, repo Repo, units map[int64]*worldpb.Unit, due DueScheduler, host Host) *Service {
	if mu == nil {
		mu = &sync.Mutex{}
	}
	if opts.MsPerTile <= 0 {
		opts.MsPerTile = 1000
	}
	if opts.MaxPerRole <= 0 {
		opts.MaxPerRole = 4
	}
	if opts.MaxUnitsPerSide <= 0 {
		opts.MaxUnitsPerSide = 20
	}
	if opts.CollectMaxMs <= 0 {
		opts.CollectMaxMs = 6 * 60 * 60 * 1000
	}
	if units == nil {
		units = make(map[int64]*worldpb.Unit)
	}
	return &Service{
		mu: mu, opts: opts, repo: repo, units: units, due: due, host: host,
		marches:  make(map[int64]*model.March),
		byRole:   make(map[int64]map[int64]struct{}),
		byClient: make(map[string]int64),
	}
}

// ClientKey 生成幂等创建索引键。
func ClientKey(roleID, seq int64) string { return fmt.Sprintf("%d:%d", roleID, seq) }

// MemberIndex 返回角色在 March 成员列表中的下标，不存在返回 -1。
func MemberIndex(march *model.March, roleID int64) int {
	for i, member := range march.Members {
		if member.RoleID == roleID {
			return i
		}
	}
	return -1
}

// Normalize 补齐旧数据字段与默认成员，所有入口和加载均调用。
func Normalize(march *model.March) {
	if march == nil {
		return
	}
	if march.Intent == model.MarchIntentUnspecified {
		march.Intent = model.IntentFromPurpose(march.Purpose)
	}
	if march.Intent == model.MarchIntentUnspecified {
		march.Intent = model.MarchIntentAttack
	}
	if march.Purpose == model.MarchPurposeNone {
		march.Purpose = model.PurposeFromIntent(march.Intent)
	}
	if len(march.Members) == 0 {
		units := model.CloneUnits(march.Units)
		march.Members = []model.MarchMember{{
			RoleID:       march.RoleID,
			GuildID:      march.GuildID,
			LockID:       "",
			ClientSeq:    march.ClientSeq,
			OriginTileID: march.FromTileID,
			Units:        units,
		}}
	}
	for i := range march.Members {
		march.Members[i].Units = model.CloneUnits(march.Members[i].Units)
		if march.Members[i].OriginTileID == 0 {
			march.Members[i].OriginTileID = march.FromTileID
		}
	}
	if march.NextActionAtMS == 0 {
		march.NextActionAtMS = march.ArriveAtMS
	}
}

// AggregateMemberUnits 合并全部成员部队，写入 March 总览字段。
func AggregateMemberUnits(members []model.MarchMember) []model.UnitStack {
	var out []model.UnitStack
	for _, member := range members {
		out = model.MergeUnitStacks(out, member.Units)
	}
	return out
}

// Roles 返回 March 涉及的全部角色 ID（队长在前并去重）。
func Roles(march *model.March) []int64 {
	if march == nil {
		return nil
	}
	seen := map[int64]bool{}
	var out []int64
	if march.RoleID != 0 {
		out = append(out, march.RoleID)
		seen[march.RoleID] = true
	}
	for _, member := range march.Members {
		if member.RoleID != 0 && !seen[member.RoleID] {
			seen[member.RoleID] = true
			out = append(out, member.RoleID)
		}
	}
	return out
}

func (s *Service) putLocked(march *model.March) {
	s.marches[march.MarchID] = march
	if s.byRole[march.RoleID] == nil {
		s.byRole[march.RoleID] = make(map[int64]struct{})
	}
	s.byRole[march.RoleID][march.MarchID] = struct{}{}
	if march.ClientSeq != 0 {
		s.byClient[ClientKey(march.RoleID, march.ClientSeq)] = march.MarchID
	}
	if s.due != nil {
		s.due.ScheduleMarch(march)
	}
}

func (s *Service) removeLocked(march *model.March) {
	delete(s.marches, march.MarchID)
	if set := s.byRole[march.RoleID]; set != nil {
		delete(set, march.MarchID)
		if len(set) == 0 {
			delete(s.byRole, march.RoleID)
		}
	}
	if march.ClientSeq != 0 {
		delete(s.byClient, ClientKey(march.RoleID, march.ClientSeq))
	}
}

// PutLocked 在持有共享世界锁时登记行军。
func (s *Service) PutLocked(march *model.March) { s.putLocked(march) }

// RemoveLocked 在持有共享世界锁时移除行军。
func (s *Service) RemoveLocked(march *model.March) { s.removeLocked(march) }

// GetLocked 在持有共享世界锁时按 ID 查询行军。
func (s *Service) GetLocked(marchID int64) *model.March { return s.marches[marchID] }

// Get 按 ID 查询行军。
func (s *Service) Get(marchID int64) *model.March {
	if marchID == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.marches[marchID]
}

// ByClientLocked 在持有共享锁时按角色与客户端序号查询幂等行军。
func (s *Service) ByClientLocked(roleID, seq int64) *model.March {
	if seq == 0 {
		return nil
	}
	id := s.byClient[ClientKey(roleID, seq)]
	if id == 0 {
		return nil
	}
	return s.marches[id]
}

// ActiveCountLocked 统计角色作为队长或成员参与的活跃行军数。
func (s *Service) ActiveCountLocked(roleID int64) int {
	count := 0
	for _, march := range s.marches {
		if march == nil {
			continue
		}
		if march.RoleID == roleID || MemberIndex(march, roleID) >= 0 {
			count++
		}
	}
	return count
}

// AllLocked 返回全部行军引用，调用方必须持有共享锁且只读遍历。
func (s *Service) AllLocked() []*model.March {
	out := make([]*model.March, 0, len(s.marches))
	for _, march := range s.marches {
		out = append(out, march)
	}
	return out
}

// LookupFightingLocked 找到指定战斗对应的进攻 March，调用方需持锁。
func (s *Service) LookupFightingLocked(battleID int64) *model.March {
	for _, march := range s.marches {
		if march.BattleID == battleID && march.State == model.MarchFighting {
			return march
		}
	}
	return nil
}

// Load 恢复启动时的进行中行军并重建索引/到期队列。
func (s *Service) Load(marches []model.March) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range marches {
		Normalize(&marches[i])
		s.putLocked(&marches[i])
	}
}

// Marches 返回角色作为队长或成员参与的 March 快照。
func (s *Service) Marches(roleID int64) []*pb.MarchInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*pb.MarchInfo, 0)
	for _, march := range s.marches {
		if march == nil {
			continue
		}
		if march.RoleID == roleID || MemberIndex(march, roleID) >= 0 {
			out = append(out, s.PB(march))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MarchId < out[j].MarchId })
	return out
}

// NormalizeUnits 校验前端单位栈并换算行军速度。
func (s *Service) NormalizeUnits(in []*pb.UnitStack) ([]model.UnitStack, int32, error) {
	if len(in) == 0 || len(in) > int(s.opts.MaxUnitsPerSide) {
		return nil, 0, fmt.Errorf("unit stack count must be 1..%d", s.opts.MaxUnitsPerSide)
	}
	seen := make(map[int64]bool, len(in))
	out := make([]model.UnitStack, 0, len(in))
	speed := int32(0)
	for _, stack := range in {
		if stack == nil || stack.UnitId <= 0 || stack.Count <= 0 {
			return nil, 0, fmt.Errorf("invalid unit stack")
		}
		if seen[stack.UnitId] {
			return nil, 0, fmt.Errorf("duplicate unit id %d", stack.UnitId)
		}
		seen[stack.UnitId] = true
		tpl := s.units[stack.UnitId]
		if tpl == nil {
			return nil, 0, fmt.Errorf("unknown unit %d", stack.UnitId)
		}
		if speed == 0 || tpl.Speed < speed {
			speed = tpl.Speed
		}
		hp := stack.Hp
		if hp <= 0 {
			hp = stack.Count * tpl.Hp
		}
		out = append(out, model.UnitStack{UnitID: stack.UnitId, Count: stack.Count, HP: hp, Morale: stack.Morale})
	}
	if speed <= 0 {
		speed = 60
	}
	return out, speed, nil
}

// TravelMS 按路径步数与最慢单位速度计算旅行时间。
func (s *Service) TravelMS(pathXY []int32, speed int32) int64 {
	steps := len(pathXY)/2 - 1
	if steps <= 0 {
		return 0
	}
	if speed <= 0 {
		speed = 60
	}
	return int64(steps) * s.opts.MsPerTile * 60 / int64(speed)
}

// PB 转换 March 为客户端协议快照。
func (s *Service) PB(march *model.March) *pb.MarchInfo {
	units := make([]*pb.UnitStack, 0, len(march.Units))
	for _, u := range march.Units {
		units = append(units, &pb.UnitStack{UnitId: u.UnitID, Count: u.Count, Hp: u.HP, Morale: u.Morale})
	}
	members := make([]*pb.MarchMemberInfo, 0, len(march.Members))
	for _, member := range march.Members {
		members = append(members, &pb.MarchMemberInfo{
			RoleId: member.RoleID, GuildId: member.GuildID, Units: PBUnits(member.Units),
			OriginTileId: member.OriginTileID, JoinedAtMs: member.JoinedAtMS,
			Contribution: member.Contribution, LockId: member.LockID, ClientSeq: member.ClientSeq,
		})
	}
	intent := march.Intent
	if intent == model.MarchIntentUnspecified {
		intent = model.IntentFromPurpose(march.Purpose)
	}
	purpose := march.Purpose
	if purpose == model.MarchPurposeNone {
		purpose = model.PurposeFromIntent(intent)
	}
	return &pb.MarchInfo{
		MarchId:        march.MarchID,
		RoleId:         march.RoleID,
		FromTileId:     march.FromTileID,
		ToTileId:       march.ToTileID,
		Purpose:        pb.MarchPurpose(purpose),
		Intent:         pb.MarchIntent(intent),
		State:          pb.MarchState(march.State),
		Units:          units,
		Members:        members,
		DepartAtMs:     march.DepartAtMS,
		ArriveAtMs:     march.ArriveAtMS,
		NextActionAtMs: march.NextActionAtMS,
		BattleId:       march.BattleID,
		ClientSeq:      march.ClientSeq,
		Version:        march.Version,
		Path:           march.Path,
		CollectEndMs:   march.CollectEndMS,
		RallyId:        march.RallyID,
		LeaderRoleId:   march.RoleID,
		Target: &pb.WorldTargetSnapshot{
			TileId: march.Target.TileID, TargetType: pb.WorldTargetType(march.Target.TargetType),
			ObjectId: march.Target.ObjectID, OwnerRoleId: march.Target.OwnerRoleID,
			OwnerGuildId: march.Target.OwnerGuildID, Level: march.Target.Level,
			TileVersion: march.Target.TileVersion, CapturedAtMs: march.Target.CapturedAtMS,
		},
	}
}

// PBUnits 转换部队栈为协议结构。
func PBUnits(in []model.UnitStack) []*pb.UnitStack {
	out := make([]*pb.UnitStack, 0, len(in))
	for _, u := range in {
		out = append(out, &pb.UnitStack{UnitId: u.UnitID, Count: u.Count, Hp: u.HP, Morale: u.Morale})
	}
	return out
}

// AttachSettlementFields 填充事件中的 LockID/RallyID/参与者与幂等结算键。
func AttachSettlementFields(ev *pb.WorldEvent, march *model.March, member model.MarchMember, kind string) {
	attachSettlementFields(ev, march, member, kind)
}

func attachSettlementFields(ev *pb.WorldEvent, march *model.March, member model.MarchMember, kind string) {
	if ev == nil {
		return
	}
	ev.LockId = member.LockID
	ev.RallyId = march.RallyID
	ev.ParticipantId = member.RoleID
	ev.SettlementKey = fmt.Sprintf("m%d:role%d:%s", march.MarchID, member.RoleID, kind)
}

// EmitMemberReturn 为单个成员写入并广播带 LockID 的 RETURN 事件。
func (s *Service) EmitMemberReturn(march *model.March, member model.MarchMember, survivors, losses []model.UnitStack, reason string) {
	if s.host == nil {
		return
	}
	ev := s.host.NewEvent(member.RoleID, pb.WorldEventType_WORLD_EVENT_RETURN, march.MarchID, 0, march.ToTileID, member.ClientSeq, reason)
	if ev == nil {
		return
	}
	attachSettlementFields(ev, march, member, "return")
	ev.Return = &pb.WorldReturnResult{Survivors: PBUnits(survivors), Losses: PBUnits(losses), Reason: reason}
	s.host.DispatchEvent(ev)
}

// EmitMemberReinforce 为单个增援成员写入 REINFORCE 事件。
func (s *Service) EmitMemberReinforce(march *model.March, member model.MarchMember, units []model.UnitStack) {
	if s.host == nil {
		return
	}
	ev := s.host.NewEvent(member.RoleID, pb.WorldEventType_WORLD_EVENT_REINFORCE, march.MarchID, 0, march.ToTileID, member.ClientSeq, "")
	if ev == nil {
		return
	}
	attachSettlementFields(ev, march, member, "reinforce")
	ev.Transferred = PBUnits(units)
	s.host.DispatchEvent(ev)
}

// MemberSurvivors 取战后某成员存活部队；缺失时保留其原部队。
func MemberSurvivors(survivors map[int64][]model.UnitStack, member model.MarchMember) []model.UnitStack {
	if survivors == nil {
		return model.CloneUnits(member.Units)
	}
	units, ok := survivors[member.RoleID]
	if !ok {
		return model.CloneUnits(member.Units)
	}
	return model.CloneUnits(units)
}

// StartMarchReturn 单人沿用原 March 返程；集结多人时拆成逐成员返程子 March。
func (s *Service) StartMarchReturn(ctx context.Context, march *model.March, survivors map[int64][]model.UnitStack, now int64) {
	if march == nil {
		return
	}
	Normalize(march)
	if len(march.Members) <= 1 {
		member := &march.Members[0]
		unitSurvivors := MemberSurvivors(survivors, *member)
		member.Units = unitSurvivors
		march.Units = model.CloneUnits(unitSurvivors)
		s.startSoloReturn(ctx, march, now)
		return
	}
	parentRoles := Roles(march)
	parent := *march
	parent.State = model.MarchDone
	parent.UpdatedAtMS = now
	parent.Version++
	parent.Loot = nil
	for _, member := range march.Members {
		unitSurvivors := MemberSurvivors(survivors, member)
		member.Units = unitSurvivors
		childID, err := s.repo.NextID(ctx, s.opts.WorldID, "march")
		if err != nil {
			log.Warnf("allocate return march for role=%d: %v", member.RoleID, err)
			s.EmitMemberReturn(&parent, member, unitSurvivors, nil, "return")
			continue
		}
		origin := member.OriginTileID
		if origin == 0 {
			origin = march.FromTileID
		}
		child := &model.March{
			MarchID: childID, WorldID: s.opts.WorldID, RoleID: member.RoleID, GuildID: member.GuildID,
			FromTileID: origin, ToTileID: march.ToTileID, Purpose: model.MarchPurposeReturn,
			Intent: model.MarchIntentReturn, Members: []model.MarchMember{member},
			Units: model.CloneUnits(unitSurvivors), Speed: march.Speed, DepartAtMS: now,
			ArriveAtMS: now, State: model.MarchReturning, RallyID: march.RallyID,
			ClientSeq: member.ClientSeq, PathVersion: s.opts.MapVersion,
			Target: march.Target, Version: 1, CreatedAtMS: now, UpdatedAtMS: now,
		}
		fx, fz := model.TileCoords(march.ToTileID)
		tx, tz := model.TileCoords(origin)
		if s.host != nil {
			if p, err := s.host.FindPath(ctx, fx, fz, tx, tz); err == nil {
				child.Path = p
				child.ReturnArriveMS = now + s.TravelMS(p, child.Speed)
			} else {
				child.ReturnArriveMS = now + s.opts.MsPerTile
			}
		} else {
			child.ReturnArriveMS = now + s.opts.MsPerTile
		}
		child.ReturnStartMS = now
		child.NextActionAtMS = child.ReturnArriveMS
		if err := s.repo.SaveMarch(ctx, child); err != nil {
			log.Warnf("save returning child march=%d role=%d: %v", child.MarchID, child.RoleID, err)
		}
		s.mu.Lock()
		s.putLocked(child)
		s.mu.Unlock()
		if s.host != nil {
			s.host.Push([]int64{child.RoleID}, &pb.MarchUpdateNotify{March: s.PB(child)})
		}
	}
	march.State = parent.State
	march.UpdatedAtMS = now
	march.Version = parent.Version
	march.Loot = nil
	s.mu.Lock()
	s.removeLocked(march)
	s.mu.Unlock()
	if s.host != nil {
		s.host.RetireRally(ctx, march.RallyID)
	}
	if err := s.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save done parent march=%d: %v", march.MarchID, err)
	}
	if s.host != nil {
		s.host.Push(parentRoles, &pb.MarchUpdateNotify{March: s.PB(march)})
	}
}

func (s *Service) startSoloReturn(ctx context.Context, march *model.March, now int64) {
	march.State = model.MarchReturning
	march.ArriveAtMS = now
	march.ReturnStartMS = now
	origin := march.FromTileID
	if len(march.Members) > 0 && march.Members[0].OriginTileID != 0 {
		origin = march.Members[0].OriginTileID
	}
	fromX, fromZ := model.TileCoords(march.ToTileID)
	toX, toZ := model.TileCoords(origin)
	if s.host != nil {
		if p, err := s.host.FindPath(ctx, fromX, fromZ, toX, toZ); err == nil {
			march.Path = p
			march.ReturnArriveMS = now + s.TravelMS(p, march.Speed)
		} else {
			march.ReturnArriveMS = now + s.opts.MsPerTile
		}
	} else {
		march.ReturnArriveMS = now + s.opts.MsPerTile
	}
	march.NextActionAtMS = march.ReturnArriveMS
	march.UpdatedAtMS = now
	march.Version++
	if s.due != nil {
		s.due.ScheduleMarch(march)
	}
	if err := s.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save returning march=%d: %v", march.MarchID, err)
	}
	if s.host != nil {
		s.host.Push(Roles(march), &pb.MarchUpdateNotify{March: s.PB(march)})
	}
}

// StartCollect 进入采集状态，按库存/采集速率与携带上限计算时长和收益。
func (s *Service) StartCollect(ctx context.Context, march *model.March, tile *model.Tile, now int64) {
	stock := s.host.ResourceStockAt(tile, now)
	rate, carry := s.CollectRates(march.Units)
	amount := stock
	if carry > 0 && amount > carry {
		amount = carry
	}
	if rate <= 0 || amount <= 0 {
		s.FailMarch(ctx, march, now, "nothing to collect")
		return
	}
	duration := amount * 1000 / rate
	if duration > s.opts.CollectMaxMs {
		duration = s.opts.CollectMaxMs
		amount = duration * rate / 1000
	}
	if duration <= 0 {
		duration = s.opts.MsPerTile
	}
	march.State = model.MarchCollecting
	march.CollectEndMS = now + duration
	march.NextActionAtMS = march.CollectEndMS
	march.Loot = []model.Loot{{CurrencyID: tile.ResourceCurrencyID, Amount: amount}}
	march.UpdatedAtMS = now
	march.Version++
	if s.due != nil {
		s.due.ScheduleMarch(march)
	}
	if err := s.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save collecting march=%d: %v", march.MarchID, err)
	}
	if s.host != nil {
		s.host.Push(Roles(march), &pb.MarchUpdateNotify{March: s.PB(march)})
	}
}

// FinishCollect 结算采集库存与逐成员 COLLECT 事件，然后转返程。
func (s *Service) FinishCollect(ctx context.Context, march *model.March, now int64) {
	tile := s.host.Tile(march.ToTileID)
	if tile == nil || len(march.Loot) == 0 {
		s.FailMarch(ctx, march, now, "collect target gone")
		return
	}
	remaining := s.host.ResourceStockAt(tile, now)
	amount := march.Loot[0].Amount
	if amount > remaining {
		amount = remaining
	}
	if amount < 0 {
		amount = 0
	}
	tile.ResourceStock = remaining - amount
	tile.ResourceStockAtMS = now
	tile.Version++
	tile.UpdatedAtMS = now
	s.host.SaveTile(ctx, tile)
	s.host.MarkChunkDirty(tile.ChunkID)
	march.Loot[0].Amount = amount
	if len(march.Members) == 0 {
		Normalize(march)
	}
	for _, member := range march.Members {
		ev := s.host.NewEvent(member.RoleID, pb.WorldEventType_WORLD_EVENT_COLLECT, march.MarchID, 0, tile.TileID, member.ClientSeq, "")
		if ev == nil {
			continue
		}
		attachSettlementFields(ev, march, member, "collect")
		ev.Collect = &pb.WorldCollectResult{TileId: tile.TileID, CurrencyId: tile.ResourceCurrencyID, Amount: amount, RemainingStock: tile.ResourceStock}
		s.host.DispatchEvent(ev)
	}
	s.StartMarchReturn(ctx, march, nil, now)
}

// FinishMarch 返程到达后为每个成员写 RETURN 事件并结束 March。
func (s *Service) FinishMarch(ctx context.Context, march *model.March, now int64) {
	Normalize(march)
	for _, member := range march.Members {
		s.EmitMemberReturn(march, member, member.Units, nil, "arrived")
	}
	march.State = model.MarchDone
	march.UpdatedAtMS = now
	march.Version++
	if err := s.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save done march=%d: %v", march.MarchID, err)
	}
	s.mu.Lock()
	s.removeLocked(march)
	s.mu.Unlock()
	if s.host != nil {
		s.host.RetireRally(ctx, march.RallyID)
		s.host.Push(Roles(march), &pb.MarchUpdateNotify{March: s.PB(march)})
	}
}

// FailMarch 因目标变化/不可用等原因失败，逐成员回投 RETURN 事件。
func (s *Service) FailMarch(ctx context.Context, march *model.March, now int64, reason string) {
	Normalize(march)
	for _, member := range march.Members {
		s.EmitMemberReturn(march, member, member.Units, nil, reason)
	}
	march.State = model.MarchDone
	march.UpdatedAtMS = now
	march.Version++
	if err := s.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save failed march=%d: %v", march.MarchID, err)
	}
	s.mu.Lock()
	s.removeLocked(march)
	s.mu.Unlock()
	if s.host != nil {
		s.host.RetireRally(ctx, march.RallyID)
		s.host.Push(Roles(march), &pb.MarchUpdateNotify{March: s.PB(march)})
	}
}

// FinishReinforce 为每个成员生成 REINFORCE 结算事件并结束增援 March。
func (s *Service) FinishReinforce(ctx context.Context, march *model.March, transferred map[int64][]model.UnitStack, now int64) {
	Normalize(march)
	for _, member := range march.Members {
		units := member.Units
		if transferred != nil {
			units = MemberSurvivors(transferred, member)
		}
		s.EmitMemberReinforce(march, member, units)
	}
	march.State = model.MarchDone
	march.UpdatedAtMS = now
	march.Version++
	if err := s.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save reinforced march=%d: %v", march.MarchID, err)
	}
	s.mu.Lock()
	s.removeLocked(march)
	s.mu.Unlock()
	if s.host != nil {
		s.host.Push(Roles(march), &pb.MarchUpdateNotify{March: s.PB(march)})
	}
}

// CollectRates 按部队单位计算每秒采集速率与携带上限。
func (s *Service) CollectRates(units []model.UnitStack) (int64, int64) {
	var rate, carry int64
	for _, u := range units {
		tpl := s.units[u.UnitID]
		if tpl == nil || u.Count <= 0 {
			continue
		}
		rate += tpl.CollectRate * u.Count
		carry += tpl.Carry * u.Count
	}
	return rate, carry
}

// NeutralizeGuildLocked 在持有共享锁时清理解散公会在活跃 March 上的归属。
func (s *Service) NeutralizeGuildLocked(ctx context.Context, guildID int64) {
	if guildID <= 0 {
		return
	}
	now := time.Now().UnixMilli()
	for _, march := range s.marches {
		if march.GuildID != guildID {
			continue
		}
		march.GuildID = 0
		march.Version++
		march.UpdatedAtMS = now
		if err := s.repo.SaveMarch(ctx, march); err != nil {
			log.Warnf("neutralize guild march=%d guild=%d: %v", march.MarchID, guildID, err)
		}
	}
}
