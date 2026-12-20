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
	ErrRallyNotFound = errors.New("rally not found")
	ErrRallyInvalid  = errors.New("invalid rally")
	ErrRallyState    = errors.New("rally state unavailable")
	ErrRallyLimit    = errors.New("rally limit reached")
)

func rallyRoles(r *model.Rally) []int64 {
	if r == nil {
		return nil
	}
	seen := make(map[int64]bool, len(r.Members)+1)
	out := make([]int64, 0, len(r.Members)+1)
	add := func(id int64) {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	add(r.LeaderRoleID)
	for _, member := range r.Members {
		add(member.RoleID)
	}
	return out
}

func (m *Manager) putRallyLocked(r *model.Rally) {
	if r == nil || r.RallyID == 0 {
		return
	}
	m.rallies[r.RallyID] = r
	for _, roleID := range rallyRoles(r) {
		if old := m.rallyByRole[roleID]; old != 0 && old != r.RallyID {
			if prev := m.rallies[old]; prev != nil && prev.State == model.RallyRecruiting {
				delete(m.rallyByRole, roleID)
			}
		}
		if m.rallyByRole[roleID] == 0 {
			m.rallyByRole[roleID] = r.RallyID
		}
	}
	m.scheduleRallyDue(r)
}

func (m *Manager) removeRallyLocked(r *model.Rally) {
	if r == nil {
		return
	}
	if m.rallies[r.RallyID] == r {
		delete(m.rallies, r.RallyID)
	}
	for _, roleID := range rallyRoles(r) {
		if m.rallyByRole[roleID] == r.RallyID {
			delete(m.rallyByRole, roleID)
		}
	}
}

func (m *Manager) rallyPB(r *model.Rally) *pb.RallyInfo {
	if r == nil {
		return nil
	}
	members := make([]*pb.RallyMemberInfo, 0, len(r.Members))
	for _, member := range r.Members {
		members = append(members, &pb.RallyMemberInfo{
			RoleId: member.RoleID, GuildId: member.GuildID, Units: m.pbUnits(member.Units),
			OriginTileId: member.OriginTileID, JoinedAtMs: member.JoinedAtMS, Contribution: member.Contribution,
		})
	}
	return &pb.RallyInfo{
		RallyId: r.RallyID, LeaderRoleId: r.LeaderRoleID, LeaderGuildId: r.LeaderGuildID,
		TargetTileId: r.TargetTileID, Intent: pb.MarchIntent(r.Intent), State: pb.RallyState(r.State),
		Members: members, CreatedAtMs: r.CreatedAtMS, ExpireAtMs: r.ExpireAtMS,
		MarchId: r.MarchID, Version: r.Version,
	}
}

func (m *Manager) pushRally(r *model.Rally) {
	if r == nil {
		return
	}
	m.push(rallyRoles(r), &pb.RallyNotify{Rally: m.rallyPB(r)})
}

func (m *Manager) emitRallyLeft(r *model.Rally, member model.RallyMember, reason string) {
	ev := m.newEvent(member.RoleID, pb.WorldEventType_WORLD_EVENT_RALLY_LEFT, 0, 0, r.TargetTileID, member.ClientSeq, reason)
	if ev == nil {
		return
	}
	ev.LockId = member.LockID
	ev.RallyId = r.RallyID
	ev.ParticipantId = member.RoleID
	ev.SettlementKey = fmt.Sprintf("rally:%d:role:%d:left", r.RallyID, member.RoleID)
	m.dispatchEvent(ev)
}

func (m *Manager) validateRallyTarget(roleID, guildID, targetTileID int64, intent model.MarchIntent) (*model.Tile, error) {
	if intent != model.MarchIntentAttack && intent != model.MarchIntentOccupy && intent != model.MarchIntentHunt {
		return nil, fmt.Errorf("rally supports attack/occupy/hunt only")
	}
	if targetTileID == 0 {
		return nil, ErrTileNotFound
	}
	tile := m.store.Tile(targetTileID)
	city := m.store.City(roleID)
	if city == nil {
		return nil, fmt.Errorf("role has no city")
	}
	if tile != nil {
		m.ensureTileGarrison(tile)
	}
	handler := m.intentHandler(intent)
	if err := handler.ValidateCreate(m, &intentCreateInput{
		RoleID: roleID, GuildID: guildID, City: city, TargetTileID: targetTileID, Tile: tile, Now: time.Now().UnixMilli(),
	}); err != nil {
		return nil, err
	}
	if tile != nil && tile.BattleID != 0 {
		return nil, ErrMarchBusy
	}
	return tile, nil
}

// RallyCreate 创建集结招募；发起者成为队长并立即锁定其部队（LockID 由 game 透传）。
func (m *Manager) RallyCreate(ctx context.Context, roleID, guildID int64, req *pb.RallyCreateReq) (*model.Rally, error) {
	if req == nil || m.data == nil {
		return nil, ErrRallyInvalid
	}
	intent := model.MarchIntent(req.Intent)
	if intent == model.MarchIntentUnspecified {
		intent = model.MarchIntentAttack
	}
	if _, err := m.validateRallyTarget(roleID, guildID, req.TargetTileId, intent); err != nil {
		return nil, err
	}
	units, _, err := m.normalizeUnits(req.Units)
	if err != nil {
		return nil, err
	}
	city := m.store.City(roleID)
	if city == nil {
		return nil, fmt.Errorf("role has no city")
	}
	now := time.Now().UnixMilli()
	m.mu.Lock()
	if id := m.rallyByRole[roleID]; id != 0 {
		if old := m.rallies[id]; old != nil && (old.State == model.RallyRecruiting || old.State == model.RallyLaunched) {
			m.mu.Unlock()
			return nil, ErrRallyLimit
		}
		// 仅清理已终止的陈旧映射，避免把进行中集结误判为可重复创建。
		delete(m.rallyByRole, roleID)
	}
	if int32(m.activeMarchCountLocked(roleID)) >= m.opts.March.MaxPerRole {
		m.mu.Unlock()
		return nil, ErrMarchLimit
	}
	m.mu.Unlock()
	rallyID, err := m.repo.NextID(ctx, m.opts.WorldID, "rally")
	if err != nil {
		return nil, fmt.Errorf("allocate rally id: %w", err)
	}
	target := m.store.Tile(req.TargetTileId)
	var snap model.TargetSnapshot
	if target != nil {
		snap = m.targetSnapshot(&model.March{MarchID: 0, ToTileID: req.TargetTileId}, target, now)
	} else {
		snap = model.TargetSnapshot{TileID: req.TargetTileId, CapturedAtMS: now}
	}
	_ = snap
	rally := &model.Rally{
		RallyID: rallyID, WorldID: m.opts.WorldID, LeaderRoleID: roleID, LeaderGuildID: guildID,
		TargetTileID: req.TargetTileId, Intent: intent, State: model.RallyRecruiting,
		CreatedAtMS: now, ExpireAtMS: now + int64(m.opts.Rally.RecruitTTLSeconds)*1000, Version: 1,
		Members: []model.RallyMember{{
			RoleID: roleID, GuildID: guildID, OriginTileID: city.TileID, LockID: req.LockId,
			ClientSeq: req.ClientSeq, Units: model.CloneUnits(units), JoinedAtMS: now,
		}},
	}
	if err := m.repo.SaveRally(ctx, rally); err != nil {
		return nil, fmt.Errorf("save rally: %w", err)
	}
	m.mu.Lock()
	m.putRallyLocked(rally)
	m.mu.Unlock()
	m.pushRally(rally)
	return rally.Clone(), nil
}

// RallyJoin 加入招募中的集结；成员仅逻辑加入，发起时由队长 March 统一携带。
func (m *Manager) RallyJoin(ctx context.Context, roleID, guildID int64, req *pb.RallyJoinReq) (*model.Rally, error) {
	if req == nil {
		return nil, ErrRallyInvalid
	}
	units, _, err := m.normalizeUnits(req.Units)
	if err != nil {
		return nil, err
	}
	city := m.store.City(roleID)
	if city == nil {
		return nil, fmt.Errorf("role has no city")
	}
	now := time.Now().UnixMilli()
	m.mu.Lock()
	rally := m.rallies[req.RallyId]
	if rally == nil {
		m.mu.Unlock()
		return nil, ErrRallyNotFound
	}
	if rally.State != model.RallyRecruiting {
		m.mu.Unlock()
		return nil, ErrRallyState
	}
	if rally.ExpireAtMS > 0 && rally.ExpireAtMS <= now {
		m.mu.Unlock()
		m.expireRally(ctx, rally.RallyID, now)
		return nil, ErrRallyState
	}
	if rally.MemberIndex(roleID) >= 0 {
		// 同一成员重复加入视为幂等成功，避免 game 因错误重发而误释放已锁部队。
		copy := rally.Clone()
		m.mu.Unlock()
		return copy, nil
	}
	if id := m.rallyByRole[roleID]; id != 0 && id != rally.RallyID {
		m.mu.Unlock()
		return nil, ErrRallyLimit
	}
	if int32(len(rally.Members)) >= m.opts.Rally.MaxMembers {
		m.mu.Unlock()
		return nil, fmt.Errorf("rally full")
	}
	if int32(m.activeMarchCountLocked(roleID)) >= m.opts.March.MaxPerRole {
		m.mu.Unlock()
		return nil, ErrMarchLimit
	}
	normalizeRally(rally)
	rally.Members = append(rally.Members, model.RallyMember{
		RoleID: roleID, GuildID: guildID, OriginTileID: city.TileID, LockID: req.LockId,
		ClientSeq: req.ClientSeq, Units: model.CloneUnits(units), JoinedAtMS: now,
	})
	rally.Version++
	m.putRallyLocked(rally)
	copy := rally.Clone()
	m.mu.Unlock()
	if err := m.repo.SaveRally(ctx, rally); err != nil {
		log.Warnf("save rally join=%d role=%d: %v", rally.RallyID, roleID, err)
	}
	m.pushRally(copy)
	return copy, nil
}

// RallyLeave 成员离开招募中的集结；队长须取消集结而非离开。
func (m *Manager) RallyLeave(ctx context.Context, roleID, rallyID, clientSeq int64) (*model.Rally, error) {
	m.mu.Lock()
	rally := m.rallies[rallyID]
	if rally == nil {
		m.mu.Unlock()
		return nil, ErrRallyNotFound
	}
	if rally.State != model.RallyRecruiting {
		m.mu.Unlock()
		return nil, ErrRallyState
	}
	idx := rally.MemberIndex(roleID)
	if idx < 0 {
		m.mu.Unlock()
		return nil, fmt.Errorf("not a rally member")
	}
	if roleID == rally.LeaderRoleID {
		m.mu.Unlock()
		return nil, fmt.Errorf("leader must cancel rally")
	}
	member := rally.Members[idx]
	if clientSeq != 0 {
		member.ClientSeq = clientSeq
	}
	rally.Members = append(rally.Members[:idx], rally.Members[idx+1:]...)
	rally.Version++
	m.putRallyLocked(rally)
	copy := rally.Clone()
	m.mu.Unlock()
	m.emitRallyLeft(rally, member, "left")
	if err := m.repo.SaveRally(ctx, rally); err != nil {
		log.Warnf("save rally leave=%d role=%d: %v", rally.RallyID, roleID, err)
	}
	m.pushRally(copy)
	return copy, nil
}

// RallyLaunch 发起集结：生成队长 March（携带全部成员队伍），成员各自返程来源记录在成员中。
func (m *Manager) RallyLaunch(ctx context.Context, roleID, rallyID, clientSeq int64) (*model.Rally, *model.March, error) {
	now := time.Now().UnixMilli()
	m.mu.Lock()
	rally := m.rallies[rallyID]
	if rally == nil {
		m.mu.Unlock()
		return nil, nil, ErrRallyNotFound
	}
	if rally.LeaderRoleID != roleID {
		m.mu.Unlock()
		return nil, nil, fmt.Errorf("only leader can launch rally")
	}
	if rally.State != model.RallyRecruiting {
		m.mu.Unlock()
		return nil, nil, ErrRallyState
	}
	if rally.ExpireAtMS > 0 && rally.ExpireAtMS <= now {
		m.mu.Unlock()
		m.expireRally(ctx, rallyID, now)
		return nil, nil, ErrRallyState
	}
	normalizeRally(rally)
	if len(rally.Members) == 0 {
		m.mu.Unlock()
		return nil, nil, ErrRallyInvalid
	}
	for _, member := range rally.Members {
		if int32(m.activeMarchCountLocked(member.RoleID)) >= m.opts.March.MaxPerRole {
			m.mu.Unlock()
			return nil, nil, ErrMarchLimit
		}
	}
	m.mu.Unlock()
	intent := rally.Intent
	if _, err := m.validateRallyTarget(roleID, rally.LeaderGuildID, rally.TargetTileID, intent); err != nil {
		return nil, nil, err
	}
	city := m.store.City(roleID)
	if city == nil {
		return nil, nil, fmt.Errorf("role has no city")
	}
	target := m.store.Tile(rally.TargetTileID)
	if target != nil && target.BattleID != 0 {
		return nil, nil, ErrMarchBusy
	}
	tx, tz := model.TileCoords(rally.TargetTileID)
	steps, err := m.findPath(ctx, city.X, city.Z, tx, tz)
	if err != nil {
		return nil, nil, fmt.Errorf("find path: %w", err)
	}
	// 速度取成员队伍中最慢单位，确保整支集结同时到达。
	speed := int32(0)
	allUnits := make([]model.UnitStack, 0)
	members := make([]model.MarchMember, 0, len(rally.Members))
	for _, rm := range rally.Members {
		rmUnits := model.CloneUnits(rm.Units)
		allUnits = model.MergeUnitStacks(allUnits, rmUnits)
		_, unitSpeed, err := m.normalizeUnits(unitStacksPB(rmUnits))
		if err != nil {
			return nil, nil, err
		}
		if speed == 0 || unitSpeed < speed {
			speed = unitSpeed
		}
		origin := rm.OriginTileID
		if origin == 0 {
			if c := m.store.City(rm.RoleID); c != nil {
				origin = c.TileID
			}
		}
		seq := rm.ClientSeq
		if rm.RoleID == rally.LeaderRoleID && clientSeq != 0 {
			seq = clientSeq
		}
		members = append(members, model.MarchMember{
			RoleID: rm.RoleID, GuildID: rm.GuildID, LockID: rm.LockID, ClientSeq: seq,
			OriginTileID: origin, Units: rmUnits, JoinedAtMS: rm.JoinedAtMS,
		})
	}
	if len(allUnits) == 0 {
		return nil, nil, ErrRallyInvalid
	}
	if speed == 0 {
		speed = 1
	}
	marchID, err := m.repo.NextID(ctx, m.opts.WorldID, "march")
	if err != nil {
		return nil, nil, fmt.Errorf("allocate march id: %w", err)
	}
	travel := m.travelMS(steps, speed)
	march := &model.March{
		MarchID: marchID, WorldID: m.opts.WorldID, RoleID: rally.LeaderRoleID, GuildID: rally.LeaderGuildID,
		FromTileID: city.TileID, ToTileID: rally.TargetTileID, Path: steps, PathVersion: m.opts.MapVersion,
		Purpose: model.PurposeFromIntent(intent), Intent: intent, Members: members, Units: allUnits,
		Speed: speed, DepartAtMS: now, ArriveAtMS: now + travel, NextActionAtMS: now + travel,
		State: model.MarchMarching, ClientSeq: clientSeq, RallyID: rally.RallyID,
		Version: 1, CreatedAtMS: now, UpdatedAtMS: now,
	}
	if target != nil {
		march.Target = m.targetSnapshot(march, target, now)
	} else {
		march.Target = model.TargetSnapshot{TileID: rally.TargetTileID, CapturedAtMS: now}
	}
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		return nil, nil, fmt.Errorf("save march: %w", err)
	}
	m.mu.Lock()
	rally.State = model.RallyLaunched
	rally.MarchID = march.MarchID
	rally.Version++
	m.putMarchLocked(march)
	m.putRallyLocked(rally)
	copy := rally.Clone()
	m.mu.Unlock()
	if err := m.repo.SaveRally(ctx, rally); err != nil {
		log.Warnf("save launched rally=%d: %v", rally.RallyID, err)
	}
	m.pushRally(copy)
	m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
	return copy, march, nil
}

func unitStacksPB(units []model.UnitStack) []*pb.UnitStack {
	out := make([]*pb.UnitStack, 0, len(units))
	for _, u := range units {
		out = append(out, &pb.UnitStack{UnitId: u.UnitID, Count: u.Count, Hp: u.HP, Morale: u.Morale})
	}
	return out
}

// RallyCancel 取消集结；已发起时同时取消队长 March，成员由 CancelMarch 逐人返程解锁。
func (m *Manager) RallyCancel(ctx context.Context, roleID, rallyID, clientSeq int64) (*model.Rally, error) {
	m.mu.Lock()
	rally := m.rallies[rallyID]
	if rally == nil {
		m.mu.Unlock()
		return nil, ErrRallyNotFound
	}
	if rally.LeaderRoleID != roleID {
		m.mu.Unlock()
		return nil, fmt.Errorf("only leader can cancel rally")
	}
	state := rally.State
	m.mu.Unlock()
	if state != model.RallyRecruiting && state != model.RallyLaunched {
		return nil, ErrRallyState
	}
	if state == model.RallyLaunched && rally.MarchID != 0 {
		// 战斗中的集结不能取消；返回错误让调用方保留集结状态并等待战斗结算。
		if _, err := m.CancelMarch(ctx, roleID, rally.MarchID); err != nil {
			return nil, err
		}
	}
	m.mu.Lock()
	rally = m.rallies[rallyID]
	if rally == nil {
		m.mu.Unlock()
		return nil, ErrRallyNotFound
	}
	if rally.State == model.RallyCancelled || rally.State == model.RallyExpired {
		copy := rally.Clone()
		m.mu.Unlock()
		return copy, nil
	}
	members := append([]model.RallyMember(nil), rally.Members...)
	rally.State = model.RallyCancelled
	rally.Version++
	m.removeRallyLocked(rally)
	copy := rally.Clone()
	m.mu.Unlock()
	if state == model.RallyRecruiting {
		for _, member := range members {
			m.emitRallyLeft(copy, member, "cancelled")
		}
	}
	if err := m.repo.SaveRally(ctx, copy); err != nil {
		log.Warnf("save cancelled rally=%d: %v", copy.RallyID, err)
	}
	m.push(rallyRoles(copy), &pb.RallyNotify{Rally: m.rallyPB(copy)})
	return copy, nil
}

// NotifyRallyFailed 在创建/加入集结失败时发送 RALLY_LEFT 事件，让 game 释放已锁定的部队。
func (m *Manager) NotifyRallyFailed(roleID, clientSeq int64, lockID, reason string) {
	if roleID <= 0 {
		return
	}
	ev := m.newEvent(roleID, pb.WorldEventType_WORLD_EVENT_RALLY_LEFT, 0, 0, 0, clientSeq, reason)
	if ev == nil {
		return
	}
	ev.LockId = lockID
	ev.ParticipantId = roleID
	ev.SettlementKey = fmt.Sprintf("rally:fail:role:%d:lock:%s", roleID, lockID)
	m.dispatchEvent(ev)
}

// retireRallyForMarch 在集结 March 结束（到达返程/失败）后移除活跃映射，
// 状态标记为 EXPIRED 表示本轮集结结束；重复调用幂等。
func (m *Manager) retireRallyForMarch(ctx context.Context, rallyID int64) {
	if rallyID == 0 {
		return
	}
	m.mu.Lock()
	rally := m.rallies[rallyID]
	if rally == nil {
		m.mu.Unlock()
		return
	}
	if rally.State != model.RallyLaunched {
		m.mu.Unlock()
		return
	}
	rally.State = model.RallyExpired
	rally.Version++
	m.removeRallyLocked(rally)
	copy := rally.Clone()
	m.mu.Unlock()
	if err := m.repo.SaveRally(ctx, copy); err != nil {
		log.Warnf("save retired rally=%d: %v", copy.RallyID, err)
	}
	m.push(rallyRoles(copy), &pb.RallyNotify{Rally: m.rallyPB(copy)})
}

// RallyInfo 返回指定集结当前快照。
func (m *Manager) RallyInfo(rallyID int64) *pb.RallyInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rallyPB(m.rallies[rallyID])
}

// Rallies 返回当前活跃集结快照；服务层保持简单可见性，由 game/客户端按公会过滤。
func (m *Manager) Rallies(_ int64) []*pb.RallyInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*pb.RallyInfo, 0, len(m.rallies))
	for _, rally := range m.rallies {
		if rally == nil || (rally.State != model.RallyRecruiting && rally.State != model.RallyLaunched) {
			continue
		}
		out = append(out, m.rallyPB(rally))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RallyId < out[j].RallyId })
	return out
}

// expireRally 由统一 timer 触发，招募超时自动过期并通知成员解锁。
func (m *Manager) expireRally(ctx context.Context, rallyID int64, now int64) {
	m.mu.Lock()
	rally := m.rallies[rallyID]
	if rally == nil || rally.State != model.RallyRecruiting || rally.ExpireAtMS > now {
		m.mu.Unlock()
		return
	}
	members := append([]model.RallyMember(nil), rally.Members...)
	rally.State = model.RallyExpired
	rally.Version++
	m.removeRallyLocked(rally)
	copy := rally.Clone()
	m.mu.Unlock()
	for _, member := range members {
		m.emitRallyLeft(copy, member, "expired")
	}
	if err := m.repo.SaveRally(ctx, copy); err != nil {
		log.Warnf("save expired rally=%d: %v", copy.RallyID, err)
	}
	m.push(rallyRoles(copy), &pb.RallyNotify{Rally: m.rallyPB(copy)})
}
