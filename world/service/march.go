package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/zhenhuasu/mgame/world/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

var (
	ErrMarchUnavailable = errors.New("march unavailable")
	ErrMarchInvalid     = errors.New("invalid march")
	ErrMarchNotFound    = errors.New("march not found")
	ErrMarchLimit       = errors.New("march limit reached")
	ErrMarchBusy        = errors.New("tile battle in progress")
)

func marchClientKey(roleID, seq int64) string {
	return fmt.Sprintf("%d:%d", roleID, seq)
}

func marchMemberIndex(march *model.March, roleID int64) int {
	if march == nil {
		return -1
	}
	for i := range march.Members {
		if march.Members[i].RoleID == roleID {
			return i
		}
	}
	return -1
}

func (m *Manager) activeMarchCountLocked(roleID int64) int {
	count := 0
	for _, march := range m.marches {
		if march == nil {
			continue
		}
		if march.RoleID == roleID || marchMemberIndex(march, roleID) >= 0 {
			count++
		}
	}
	return count
}

// CreateMarch 创建一次通用行军并写入持久层。Intent 决定到达后的处理器。
func (m *Manager) CreateMarch(ctx context.Context, roleID, guildID int64, req *pb.MarchCreateReq) (*model.March, error) {
	if req == nil {
		return nil, ErrMarchInvalid
	}
	if m.data == nil {
		return nil, ErrMarchUnavailable
	}
	city := m.store.City(roleID)
	if city == nil {
		return nil, fmt.Errorf("role has no city")
	}
	if req.ClientSeq != 0 {
		m.mu.Lock()
		if id := m.marchByClient[marchClientKey(roleID, req.ClientSeq)]; id != 0 {
			march := m.marches[id]
			m.mu.Unlock()
			if march != nil {
				return march, nil
			}
		}
		m.mu.Unlock()
	}
	intent := model.MarchIntent(req.Intent)
	if intent == model.MarchIntentUnspecified {
		intent = model.IntentFromPurpose(model.MarchPurpose(req.Purpose))
	}
	if intent == model.MarchIntentUnspecified {
		intent = model.MarchIntentAttack
	}
	if intent == model.MarchIntentReturn {
		return nil, fmt.Errorf("unsupported intent")
	}
	units, speed, err := m.normalizeUnits(req.Units)
	if err != nil {
		return nil, err
	}
	tx, tz := int32(req.TargetX), int32(req.TargetZ)
	if req.TargetTileId != 0 {
		tx, tz = model.TileCoords(req.TargetTileId)
	}
	if tx < 0 || tz < 0 || tx >= m.gen.Width() || tz >= m.gen.Height() {
		return nil, ErrTileNotFound
	}
	targetID := model.TileID(tx, tz)
	if targetID == city.TileID {
		return nil, fmt.Errorf("target is departure city")
	}
	target := m.store.Tile(targetID)
	now := time.Now().UnixMilli()
	handler := m.intentHandler(intent)
	if err := handler.ValidateCreate(m, &intentCreateInput{
		RoleID: roleID, GuildID: guildID, City: city, TargetTileID: targetID, Tile: target, Now: now,
	}); err != nil {
		return nil, err
	}
	if target != nil && target.BattleID != 0 && intent != model.MarchIntentGarrison {
		return nil, ErrMarchBusy
	}
	m.mu.Lock()
	if int32(m.activeMarchCountLocked(roleID)) >= m.opts.March.MaxPerRole {
		m.mu.Unlock()
		return nil, ErrMarchLimit
	}
	m.mu.Unlock()

	steps, err := m.findPath(ctx, city.X, city.Z, tx, tz)
	if err != nil {
		return nil, fmt.Errorf("find path: %w", err)
	}
	marchID, err := m.repo.NextID(ctx, m.opts.WorldID, "march")
	if err != nil {
		return nil, fmt.Errorf("allocate march id: %w", err)
	}
	travel := m.travelMS(steps, speed)
	member := model.MarchMember{
		RoleID: roleID, GuildID: guildID, LockID: req.LockId, ClientSeq: req.ClientSeq,
		OriginTileID: city.TileID, Units: model.CloneUnits(units), JoinedAtMS: now,
	}
	march := &model.March{
		MarchID:        marchID,
		WorldID:        m.opts.WorldID,
		RoleID:         roleID,
		GuildID:        guildID,
		FromTileID:     city.TileID,
		ToTileID:       targetID,
		Path:           steps,
		PathVersion:    m.opts.MapVersion,
		Purpose:        model.PurposeFromIntent(intent),
		Intent:         intent,
		Members:        []model.MarchMember{member},
		Units:          units,
		Speed:          speed,
		DepartAtMS:     now,
		ArriveAtMS:     now + travel,
		NextActionAtMS: now + travel,
		State:          model.MarchMarching,
		ClientSeq:      req.ClientSeq,
		Version:        1,
		CreatedAtMS:    now,
		UpdatedAtMS:    now,
	}
	if target != nil {
		march.Target = m.targetSnapshot(march, target, now)
	} else {
		march.Target = model.TargetSnapshot{TileID: targetID, CapturedAtMS: now}
	}
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		return nil, fmt.Errorf("save march: %w", err)
	}
	m.mu.Lock()
	m.putMarchLocked(march)
	m.mu.Unlock()
	m.push([]int64{roleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
	return march, nil
}

// CancelMarch 取消行军/采集；多成员时普通成员只撤回自己，队长取消整支行军。
func (m *Manager) CancelMarch(ctx context.Context, roleID, marchID int64) (*model.March, error) {
	m.mu.Lock()
	march := m.marches[marchID]
	if march == nil || (march.RoleID != roleID && marchMemberIndex(march, roleID) < 0) {
		m.mu.Unlock()
		return nil, ErrMarchNotFound
	}
	if march.State != model.MarchMarching && march.State != model.MarchCollecting {
		m.mu.Unlock()
		return nil, fmt.Errorf("march cannot be cancelled in state %d", march.State)
	}
	normalizeMarch(march)
	if march.RoleID != roleID && len(march.Members) > 1 {
		idx := marchMemberIndex(march, roleID)
		member := march.Members[idx]
		march.Members = append(march.Members[:idx], march.Members[idx+1:]...)
		march.Units = aggregateMemberUnits(march.Members)
		march.Version++
		march.UpdatedAtMS = time.Now().UnixMilli()
		m.mu.Unlock()
		if err := m.repo.SaveMarch(ctx, march); err != nil {
			log.Warnf("save march after member leave=%d: %v", march.MarchID, err)
		}
		m.emitMemberReturn(march, member, member.Units, nil, "cancelled")
		m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
		m.push([]int64{roleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
		return march, nil
	}
	members := append([]model.MarchMember(nil), march.Members...)
	march.State = model.MarchCancelled
	march.Loot = nil
	march.UpdatedAtMS = time.Now().UnixMilli()
	march.Version++
	m.removeMarchLocked(march)
	m.mu.Unlock()
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save cancelled march=%d: %v", march.MarchID, err)
	}
	for _, member := range members {
		m.emitMemberReturn(march, member, member.Units, nil, "cancelled")
	}
	m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
	return march, nil
}

// Marches 返回角色当前行军快照（包括作为集结成员被带上的队长 March）。
func (m *Manager) Marches(roleID int64) []*pb.MarchInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*pb.MarchInfo, 0)
	for _, march := range m.marches {
		if march == nil {
			continue
		}
		if march.RoleID == roleID || marchMemberIndex(march, roleID) >= 0 {
			out = append(out, m.marchPB(march))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MarchId < out[j].MarchId })
	return out
}

func (m *Manager) normalizeUnits(in []*pb.UnitStack) ([]model.UnitStack, int32, error) {
	if len(in) == 0 || len(in) > int(m.opts.March.MaxUnitsPerSide) {
		return nil, 0, fmt.Errorf("unit stack count must be 1..%d", m.opts.March.MaxUnitsPerSide)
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
		tpl := m.units[stack.UnitId]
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

func (m *Manager) travelMS(pathXY []int32, speed int32) int64 {
	steps := len(pathXY)/2 - 1
	if steps <= 0 {
		return 0
	}
	if speed <= 0 {
		speed = 60
	}
	return int64(steps) * m.opts.March.MsPerTile * 60 / int64(speed)
}

func (m *Manager) marchPB(march *model.March) *pb.MarchInfo {
	units := make([]*pb.UnitStack, 0, len(march.Units))
	for _, u := range march.Units {
		units = append(units, &pb.UnitStack{UnitId: u.UnitID, Count: u.Count, Hp: u.HP, Morale: u.Morale})
	}
	members := make([]*pb.MarchMemberInfo, 0, len(march.Members))
	for _, member := range march.Members {
		members = append(members, &pb.MarchMemberInfo{
			RoleId: member.RoleID, GuildId: member.GuildID, Units: m.pbUnits(member.Units),
			OriginTileId: member.OriginTileID, JoinedAtMs: member.JoinedAtMS,
			Contribution: member.Contribution, LockId: member.LockID, ClientSeq: member.ClientSeq,
		})
	}
	intent := marchIntentOf(march)
	purpose := march.Purpose
	if purpose == model.MarchPurposeNone {
		purpose = model.PurposeFromIntent(intent)
	}
	leader := march.RoleID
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
		LeaderRoleId:   leader,
		Target: &pb.WorldTargetSnapshot{
			TileId: march.Target.TileID, TargetType: pb.WorldTargetType(march.Target.TargetType),
			ObjectId: march.Target.ObjectID, OwnerRoleId: march.Target.OwnerRoleID,
			OwnerGuildId: march.Target.OwnerGuildID, Level: march.Target.Level,
			TileVersion: march.Target.TileVersion, CapturedAtMs: march.Target.CapturedAtMS,
		},
	}
}

func aggregateMemberUnits(members []model.MarchMember) []model.UnitStack {
	var out []model.UnitStack
	for _, member := range members {
		out = model.MergeUnitStacks(out, member.Units)
	}
	return out
}

func marchRoles(march *model.March) []int64 {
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

func attachSettlementFields(ev *pb.WorldEvent, march *model.March, member model.MarchMember, kind string) {
	if ev == nil {
		return
	}
	ev.LockId = member.LockID
	ev.RallyId = march.RallyID
	ev.ParticipantId = member.RoleID
	ev.SettlementKey = fmt.Sprintf("m%d:role%d:%s", march.MarchID, member.RoleID, kind)
}

func (m *Manager) emitMemberReturn(march *model.March, member model.MarchMember, survivors, losses []model.UnitStack, reason string) {
	ev := m.newEvent(member.RoleID, pb.WorldEventType_WORLD_EVENT_RETURN, march.MarchID, 0, march.ToTileID, member.ClientSeq, reason)
	if ev == nil {
		return
	}
	attachSettlementFields(ev, march, member, "return")
	ev.Return = &pb.WorldReturnResult{Survivors: m.pbUnits(survivors), Losses: m.pbUnits(losses), Reason: reason}
	m.dispatchEvent(ev)
}

func (m *Manager) emitMemberReinforce(march *model.March, member model.MarchMember, units []model.UnitStack) {
	ev := m.newEvent(member.RoleID, pb.WorldEventType_WORLD_EVENT_REINFORCE, march.MarchID, 0, march.ToTileID, member.ClientSeq, "")
	if ev == nil {
		return
	}
	attachSettlementFields(ev, march, member, "reinforce")
	ev.Transferred = m.pbUnits(units)
	m.dispatchEvent(ev)
}

func (m *Manager) pbUnits(in []model.UnitStack) []*pb.UnitStack {
	out := make([]*pb.UnitStack, 0, len(in))
	for _, u := range in {
		out = append(out, &pb.UnitStack{UnitId: u.UnitID, Count: u.Count, Hp: u.HP, Morale: u.Morale})
	}
	return out
}

func memberSurvivors(survivors map[int64][]model.UnitStack, member model.MarchMember) []model.UnitStack {
	if survivors == nil {
		return model.CloneUnits(member.Units)
	}
	units, ok := survivors[member.RoleID]
	if !ok {
		return model.CloneUnits(member.Units)
	}
	return model.CloneUnits(units)
}

// startMarchReturn 单人沿用原 March 返程；集结多人时拆成逐成员返程子 March，
// 各自按 OriginTileID 路由，战后分别回投 RETURN 事件。
func (m *Manager) startMarchReturn(ctx context.Context, march *model.March, survivors map[int64][]model.UnitStack, now int64) {
	if march == nil {
		return
	}
	normalizeMarch(march)
	if len(march.Members) <= 1 {
		member := &march.Members[0]
		unitSurvivors := memberSurvivors(survivors, *member)
		member.Units = unitSurvivors
		march.Units = model.CloneUnits(unitSurvivors)
		m.startSoloReturn(ctx, march, now)
		return
	}
	parentRoles := marchRoles(march)
	parent := *march
	parent.State = model.MarchDone
	parent.UpdatedAtMS = now
	parent.Version++
	parent.Loot = nil
	// 先为每个成员创建独立返程 March，保证各自的到达时间与结算互不影响。
	for _, member := range march.Members {
		unitSurvivors := memberSurvivors(survivors, member)
		member.Units = unitSurvivors
		childID, err := m.repo.NextID(ctx, m.opts.WorldID, "march")
		if err != nil {
			log.Warnf("allocate return march for role=%d: %v", member.RoleID, err)
			m.emitMemberReturn(&parent, member, unitSurvivors, nil, "return")
			continue
		}
		origin := member.OriginTileID
		if origin == 0 {
			origin = march.FromTileID
		}
		child := &model.March{
			MarchID: childID, WorldID: m.opts.WorldID, RoleID: member.RoleID, GuildID: member.GuildID,
			FromTileID: origin, ToTileID: march.ToTileID, Purpose: model.MarchPurposeReturn,
			Intent: model.MarchIntentReturn, Members: []model.MarchMember{member},
			Units: model.CloneUnits(unitSurvivors), Speed: march.Speed, DepartAtMS: now,
			ArriveAtMS: now, State: model.MarchReturning, RallyID: march.RallyID,
			ClientSeq: member.ClientSeq, PathVersion: m.opts.MapVersion,
			Target: march.Target, Version: 1, CreatedAtMS: now, UpdatedAtMS: now,
		}
		fx, fz := model.TileCoords(march.ToTileID)
		tx, tz := model.TileCoords(origin)
		if p, err := m.findPath(ctx, fx, fz, tx, tz); err == nil {
			child.Path = p
			child.ReturnArriveMS = now + m.travelMS(p, child.Speed)
		} else {
			child.ReturnArriveMS = now + m.opts.March.MsPerTile
		}
		child.ReturnStartMS = now
		child.NextActionAtMS = child.ReturnArriveMS
		if err := m.repo.SaveMarch(ctx, child); err != nil {
			log.Warnf("save returning child march=%d role=%d: %v", child.MarchID, child.RoleID, err)
		}
		m.mu.Lock()
		m.putMarchLocked(child)
		m.mu.Unlock()
		m.push([]int64{child.RoleID}, &pb.MarchUpdateNotify{March: m.marchPB(child)})
	}
	march.State = parent.State
	march.UpdatedAtMS = now
	march.Version = parent.Version
	march.Loot = nil
	m.mu.Lock()
	m.removeMarchLocked(march)
	m.mu.Unlock()
	// 集结父 March 结束即视为本轮集结结束，成员返程子 March 各自继续结算。
	m.retireRallyForMarch(ctx, march.RallyID)
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save done parent march=%d: %v", march.MarchID, err)
	}
	m.push(parentRoles, &pb.MarchUpdateNotify{March: m.marchPB(march)})
}

func (m *Manager) startSoloReturn(ctx context.Context, march *model.March, now int64) {
	march.State = model.MarchReturning
	march.ArriveAtMS = now
	march.ReturnStartMS = now
	origin := march.FromTileID
	if len(march.Members) > 0 && march.Members[0].OriginTileID != 0 {
		origin = march.Members[0].OriginTileID
	}
	fromX, fromZ := model.TileCoords(march.ToTileID)
	toX, toZ := model.TileCoords(origin)
	if p, err := m.findPath(ctx, fromX, fromZ, toX, toZ); err == nil {
		march.Path = p
		march.ReturnArriveMS = now + m.travelMS(p, march.Speed)
	} else {
		march.ReturnArriveMS = now + m.opts.March.MsPerTile
	}
	march.NextActionAtMS = march.ReturnArriveMS
	march.UpdatedAtMS = now
	march.Version++
	m.scheduleMarchDue(march)
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save returning march=%d: %v", march.MarchID, err)
	}
	m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
}

func (m *Manager) tickMarches(ctx context.Context, now int64) {
	due := m.due.popDue(now)
	for _, entry := range due {
		switch entry.kind {
		case dueRally:
			timerDueTotal.WithLabelValues("rally").Inc()
			m.expireRally(ctx, entry.targetID, now)
		case dueMonster:
			timerDueTotal.WithLabelValues("monster").Inc()
			m.respawnMonster(ctx, entry.targetID, now)
		default:
			m.mu.Lock()
			march := m.marches[entry.marchID]
			valid := march != nil && march.RoleID == entry.roleID &&
				march.State == entry.state && march.Version == entry.version
			m.mu.Unlock()
			if !valid {
				continue
			}
			marchDueTotal.WithLabelValues(fmt.Sprint(entry.state)).Inc()
			switch entry.state {
			case model.MarchMarching:
				m.arriveMarch(ctx, march, now)
			case model.MarchCollecting:
				m.intentHandler(marchIntentOf(march)).OnTimer(ctx, m, march, now)
			case model.MarchReturning:
				m.finishMarch(ctx, march, now)
			}
		}
	}
}

func (m *Manager) arriveMarch(ctx context.Context, march *model.March, now int64) {
	tile := m.store.Tile(march.ToTileID)
	if tile == nil {
		m.failMarch(ctx, march, now, "target gone")
		return
	}
	if march.Target.TileID == 0 {
		march.Target = m.targetSnapshot(march, tile, now)
	}
	handler := m.intentHandler(marchIntentOf(march))
	handler.OnArrive(ctx, m, march, tile, now)
}

// joinBattleDefender 把增援部队并入进行中战斗的防守方；返回 true 表示已并入。
func (m *Manager) joinBattleDefender(ctx context.Context, march *model.March, tile *model.Tile, now int64) bool {
	m.mu.Lock()
	battle := m.battles[tile.BattleID]
	if battle == nil || battle.State != model.BattleRunning {
		m.mu.Unlock()
		return false
	}
	normalizeMarch(march)
	next := battle.NextUnitID
	for _, member := range march.Members {
		units := model.CloneUnits(member.Units)
		if len(units) == 0 {
			continue
		}
		def := model.BattleParticipant{
			RoleID: member.RoleID, GuildID: member.GuildID, Side: model.SideDefender,
			LockID: member.LockID, ClientSeq: member.ClientSeq, SourceMarchID: march.MarchID,
			OriginTileID: member.OriginTileID,
		}
		m.addBattleParticipantLocked(battle, def)
		battle.Defender = append(battle.Defender, m.battleUnits(member.RoleID, model.SideDefender, units, now, &next)...)
	}
	battle.NextUnitID = next
	battle.Version++
	m.mu.Unlock()

	march.State = model.MarchReinforcing
	march.BattleID = battle.BattleID
	march.UpdatedAtMS = now
	march.Version++
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save reinforce march=%d: %v", march.MarchID, err)
	}
	m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
	return true
}

func (m *Manager) occupyTile(ctx context.Context, march *model.March, tile *model.Tile, now int64) {
	tile.OwnerRoleID = march.RoleID
	tile.OwnerGuildID = march.GuildID
	tile.OccupyRoleID = march.RoleID
	tile.ProtectUntilMS = now + objectProtectMS(m, tile)
	tile.Garrisons = nil
	tile.Garrison = nil
	tile.GarrisonRoleID = 0
	tile.GarrisonGuildID = 0
	tile.StateFlags &^= 1
	if tile.ResourceStockMax > 0 {
		tile.ResourceStock = m.resourceStockAt(tile, now)
		tile.ResourceStockAtMS = now
	}
	tile.Version++
	tile.UpdatedAtMS = now
	m.saveTile(ctx, tile)
	m.markChunkDirty(tile.ChunkID)
	occs := make([]model.MarchMember, 0, len(march.Members))
	if len(march.Members) == 0 {
		normalizeMarch(march)
	}
	occs = append(occs, march.Members...)
	for _, member := range occs {
		ev := m.newEvent(member.RoleID, pb.WorldEventType_WORLD_EVENT_OCCUPY, march.MarchID, 0, tile.TileID, member.ClientSeq, "")
		if ev == nil {
			continue
		}
		attachSettlementFields(ev, march, member, "occupy")
		ev.Occupy = &pb.WorldOccupyResult{TileId: tile.TileID, OwnerRoleId: tile.OwnerRoleID, OwnerGuildId: tile.OwnerGuildID, ProtectUntilMs: tile.ProtectUntilMS}
		m.dispatchEvent(ev)
	}
	m.push(marchRoles(march), &pb.WorldChunkNotify{World: m.Info(), Chunks: m.chunkForTile(tile.TileID)})
}

func objectProtectMS(m *Manager, tile *model.Tile) int64 {
	if obj, ok := genObjectAt(m.gen, tile.TileID); ok {
		return obj.ProtectMS
	}
	return 0
}

func (m *Manager) startCollect(ctx context.Context, march *model.March, tile *model.Tile, now int64) {
	stock := m.resourceStockAt(tile, now)
	rate, carry := m.collectRates(march.Units)
	amount := stock
	if carry > 0 && amount > carry {
		amount = carry
	}
	if rate <= 0 || amount <= 0 {
		m.failMarch(ctx, march, now, "nothing to collect")
		return
	}
	duration := amount * 1000 / rate
	if duration > m.opts.March.CollectMaxMs {
		duration = m.opts.March.CollectMaxMs
		amount = duration * rate / 1000
	}
	if duration <= 0 {
		duration = m.opts.March.MsPerTile
	}
	march.State = model.MarchCollecting
	march.CollectEndMS = now + duration
	march.NextActionAtMS = march.CollectEndMS
	march.Loot = []model.Loot{{CurrencyID: tile.ResourceCurrencyID, Amount: amount}}
	march.UpdatedAtMS = now
	march.Version++
	m.scheduleMarchDue(march)
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save collecting march=%d: %v", march.MarchID, err)
	}
	m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
}

func (m *Manager) finishCollect(ctx context.Context, march *model.March, now int64) {
	tile := m.store.Tile(march.ToTileID)
	if tile == nil || len(march.Loot) == 0 {
		m.failMarch(ctx, march, now, "collect target gone")
		return
	}
	remaining := m.resourceStockAt(tile, now)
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
	m.saveTile(ctx, tile)
	m.markChunkDirty(tile.ChunkID)
	march.Loot[0].Amount = amount
	if len(march.Members) == 0 {
		normalizeMarch(march)
	}
	for _, member := range march.Members {
		ev := m.newEvent(member.RoleID, pb.WorldEventType_WORLD_EVENT_COLLECT, march.MarchID, 0, tile.TileID, member.ClientSeq, "")
		if ev == nil {
			continue
		}
		attachSettlementFields(ev, march, member, "collect")
		ev.Collect = &pb.WorldCollectResult{TileId: tile.TileID, CurrencyId: tile.ResourceCurrencyID, Amount: amount, RemainingStock: tile.ResourceStock}
		m.dispatchEvent(ev)
	}
	m.startMarchReturn(ctx, march, nil, now)
}

func (m *Manager) finishMarch(ctx context.Context, march *model.March, now int64) {
	normalizeMarch(march)
	for _, member := range march.Members {
		m.emitMemberReturn(march, member, member.Units, nil, "arrived")
	}
	march.State = model.MarchDone
	march.UpdatedAtMS = now
	march.Version++
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save done march=%d: %v", march.MarchID, err)
	}
	m.mu.Lock()
	m.removeMarchLocked(march)
	m.mu.Unlock()
	m.retireRallyForMarch(ctx, march.RallyID)
	m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
}

func (m *Manager) failMarch(ctx context.Context, march *model.March, now int64, reason string) {
	normalizeMarch(march)
	for _, member := range march.Members {
		m.emitMemberReturn(march, member, member.Units, nil, reason)
	}
	march.State = model.MarchDone
	march.UpdatedAtMS = now
	march.Version++
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save failed march=%d: %v", march.MarchID, err)
	}
	m.mu.Lock()
	m.removeMarchLocked(march)
	m.mu.Unlock()
	m.retireRallyForMarch(ctx, march.RallyID)
	m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
}

// finishReinforce 为每个成员生成 REINFORCE 结算事件并结束 March；transferred 为空时取成员当前部队。
func (m *Manager) finishReinforce(ctx context.Context, march *model.March, transferred map[int64][]model.UnitStack, now int64) {
	normalizeMarch(march)
	for _, member := range march.Members {
		units := member.Units
		if transferred != nil {
			units = memberSurvivors(transferred, member)
		}
		m.emitMemberReinforce(march, member, units)
	}
	march.State = model.MarchDone
	march.UpdatedAtMS = now
	march.Version++
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save reinforced march=%d: %v", march.MarchID, err)
	}
	m.mu.Lock()
	m.removeMarchLocked(march)
	m.mu.Unlock()
	m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
}

func (m *Manager) collectRates(units []model.UnitStack) (int64, int64) {
	var rate, carry int64
	for _, u := range units {
		tpl := m.units[u.UnitID]
		if tpl == nil || u.Count <= 0 {
			continue
		}
		rate += tpl.CollectRate * u.Count
		carry += tpl.Carry * u.Count
	}
	return rate, carry
}

func (m *Manager) resourceStockAt(tile *model.Tile, now int64) int64 {
	stock := tile.ResourceStock
	if tile.ResourceStockMax <= 0 {
		return 0
	}
	if stock > tile.ResourceStockMax {
		stock = tile.ResourceStockMax
	}
	if tile.ResourceRegenPerHr > 0 && tile.ResourceStockAtMS > 0 && now > tile.ResourceStockAtMS {
		add := (now - tile.ResourceStockAtMS) * tile.ResourceRegenPerHr / 3600000
		stock += add
		if stock > tile.ResourceStockMax {
			stock = tile.ResourceStockMax
		}
	}
	return stock
}

func (m *Manager) saveTile(ctx context.Context, tile *model.Tile) {
	if tile == nil {
		return
	}
	tile.NormalizeGarrison()
	m.store.PutTile(tile)
	if m.persist != nil {
		if err := m.persist.flushTile(ctx, tile); err != nil {
			log.Warnf("save world tile=%d: %v", tile.TileID, err)
		}
		return
	}
	if err := m.repo.SaveTile(ctx, tile); err != nil {
		log.Warnf("save world tile=%d: %v", tile.TileID, err)
	}
	if err := m.repo.CacheTile(ctx, tile); err != nil {
		log.Warnf("cache world tile=%d: %v", tile.TileID, err)
	}
}

func (m *Manager) chunkForTile(tileID int64) []*pb.WorldChunk {
	x, z := model.TileCoords(tileID)
	chunkID := model.TileChunkID(x, z, m.gen.ChunkSize())
	return m.chunkForChunkID(chunkID, model.ChunkX(x, m.gen.ChunkSize()), model.ChunkY(z, m.gen.ChunkSize()), m.gen.ChunkSize())
}

func (m *Manager) chunkForChunkID(chunkID int64, cx, cy, chunkSize int32) []*pb.WorldChunk {
	tiles, version := m.store.Chunk(chunkID)
	changes := make([]*pb.WorldTile, 0, len(tiles))
	for i := range tiles {
		changes = append(changes, m.tilePB(&tiles[i]))
	}
	rle, ok := m.gen.ChunkRLE(cx, cy)
	if !ok {
		return nil
	}
	return []*pb.WorldChunk{{
		ChunkId: chunkID, ChunkX: cx, ChunkY: cy, TerrainRle: rle,
		Version: version, Changes: changes,
	}}
}

// StartTicker 启动 world 定时推进；ctx 取消后退出。
func (m *Manager) StartTicker(ctx context.Context) {
	m.runtimeOnce.Do(func() {
		m.paths.start(ctx)
		m.persist.start(ctx)
	})
	interval := time.Duration(m.opts.Battle.TickMs) * time.Millisecond
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				tctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				m.tickMarches(tctx, now.UnixMilli())
				cancel()
			}
		}
	}()
	for shard := 0; shard < m.opts.BattleShards; shard++ {
		go m.battleTickLoop(ctx, shard, interval)
	}
	go func() {
		interval := time.Duration(m.opts.ViewportBatchMs) * time.Millisecond
		if interval <= 0 {
			interval = 200 * time.Millisecond
		}
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				m.flushViewChanges()
			}
		}
	}()
	go func() {
		t := time.NewTicker(m.opts.Outbox.Retry)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				tctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				m.flushOutbox(tctx)
				cancel()
			}
		}
	}()
}

func (m *Manager) battleTickLoop(ctx context.Context, shard int, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			tctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			m.AdvanceBattleShard(tctx, now.UnixMilli(), shard)
			cancel()
		}
	}
}

// Shutdown 停止后台 worker 并 flush 剩余持久化数据。
func (m *Manager) Shutdown(ctx context.Context) {
	if m.persist != nil {
		m.persist.shutdown(ctx)
	}
}

// NotifyMarchFailed 通知 game 释放因创建失败而预锁定的单位。
func (m *Manager) NotifyMarchFailed(roleID, clientSeq int64, reason string) {
	if roleID <= 0 {
		return
	}
	m.dispatchEvent(m.newEvent(roleID, pb.WorldEventType_WORLD_EVENT_MARCH_FAILED, 0, 0, 0, clientSeq, reason))
}
