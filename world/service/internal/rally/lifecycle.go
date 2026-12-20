package rally

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/world/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

// Create 创建集结招募；发起者成为队长并立即锁定其部队（LockID 由 game 透传）。
func (s *Service) Create(ctx context.Context, roleID, guildID int64, req *pb.RallyCreateReq) (*model.Rally, error) {
	if req == nil || !s.host.HasData() {
		return nil, ErrInvalid
	}
	intent := model.MarchIntent(req.Intent)
	if intent == model.MarchIntentUnspecified {
		intent = model.MarchIntentAttack
	}
	if _, err := s.host.ValidateTarget(roleID, guildID, req.TargetTileId, intent); err != nil {
		return nil, err
	}
	units, _, err := s.host.NormalizeUnits(req.Units)
	if err != nil {
		return nil, err
	}
	city := s.host.City(roleID)
	if city == nil {
		return nil, fmt.Errorf("role has no city")
	}
	now := nowMS()
	s.mu.Lock()
	if id := s.byRole[roleID]; id != 0 {
		if old := s.rallies[id]; old != nil && (old.State == model.RallyRecruiting || old.State == model.RallyLaunched) {
			s.mu.Unlock()
			return nil, ErrLimit
		}
		// 仅清理已终止的陈旧映射，避免把进行中集结误判为可重复创建。
		delete(s.byRole, roleID)
	}
	if err := s.host.CheckMarchLimitLocked(roleID); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.mu.Unlock()
	rallyID, err := s.repo.NextID(ctx, s.opts.WorldID, "rally")
	if err != nil {
		return nil, fmt.Errorf("allocate rally id: %w", err)
	}
	rally := &model.Rally{
		RallyID: rallyID, WorldID: s.opts.WorldID, LeaderRoleID: roleID, LeaderGuildID: guildID,
		TargetTileID: req.TargetTileId, Intent: intent, State: model.RallyRecruiting,
		CreatedAtMS: now, ExpireAtMS: now + int64(s.opts.RecruitTTLSeconds)*1000, Version: 1,
		Members: []model.RallyMember{{
			RoleID: roleID, GuildID: guildID, OriginTileID: city.TileID, LockID: req.LockId,
			ClientSeq: req.ClientSeq, Units: model.CloneUnits(units), JoinedAtMS: now,
		}},
	}
	if err := s.repo.SaveRally(ctx, rally); err != nil {
		return nil, fmt.Errorf("save rally: %w", err)
	}
	s.mu.Lock()
	s.putLocked(rally)
	s.mu.Unlock()
	s.pushRally(rally)
	return rally.Clone(), nil
}

// Join 加入招募中的集结；成员仅逻辑加入，发起时由队长 March 统一携带。
func (s *Service) Join(ctx context.Context, roleID, guildID int64, req *pb.RallyJoinReq) (*model.Rally, error) {
	if req == nil {
		return nil, ErrInvalid
	}
	units, _, err := s.host.NormalizeUnits(req.Units)
	if err != nil {
		return nil, err
	}
	city := s.host.City(roleID)
	if city == nil {
		return nil, fmt.Errorf("role has no city")
	}
	now := nowMS()
	s.mu.Lock()
	rally := s.rallies[req.RallyId]
	if rally == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if rally.State != model.RallyRecruiting {
		s.mu.Unlock()
		return nil, ErrState
	}
	if rally.ExpireAtMS > 0 && rally.ExpireAtMS <= now {
		s.mu.Unlock()
		s.Expire(ctx, rally.RallyID, now)
		return nil, ErrState
	}
	if rally.MemberIndex(roleID) >= 0 {
		// 同一成员重复加入视为幂等成功，避免 game 因错误重发而误释放已锁部队。
		copy := rally.Clone()
		s.mu.Unlock()
		return copy, nil
	}
	if id := s.byRole[roleID]; id != 0 && id != rally.RallyID {
		s.mu.Unlock()
		return nil, ErrLimit
	}
	if int32(len(rally.Members)) >= s.opts.MaxMembers {
		s.mu.Unlock()
		return nil, fmt.Errorf("rally full")
	}
	if err := s.host.CheckMarchLimitLocked(roleID); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	rally.Normalize()
	rally.Members = append(rally.Members, model.RallyMember{
		RoleID: roleID, GuildID: guildID, OriginTileID: city.TileID, LockID: req.LockId,
		ClientSeq: req.ClientSeq, Units: model.CloneUnits(units), JoinedAtMS: now,
	})
	rally.Version++
	s.putLocked(rally)
	copy := rally.Clone()
	s.mu.Unlock()
	if err := s.repo.SaveRally(ctx, copy); err != nil {
		log.Warnf("save rally join=%d role=%d: %v", copy.RallyID, roleID, err)
	}
	s.pushRally(copy)
	return copy, nil
}

// Leave 成员离开招募中的集结；队长须取消集结而非离开。
func (s *Service) Leave(ctx context.Context, roleID, rallyID, clientSeq int64) (*model.Rally, error) {
	s.mu.Lock()
	rally := s.rallies[rallyID]
	if rally == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if rally.State != model.RallyRecruiting {
		s.mu.Unlock()
		return nil, ErrState
	}
	idx := rally.MemberIndex(roleID)
	if idx < 0 {
		s.mu.Unlock()
		return nil, fmt.Errorf("not a rally member")
	}
	if roleID == rally.LeaderRoleID {
		s.mu.Unlock()
		return nil, fmt.Errorf("leader must cancel rally")
	}
	member := rally.Members[idx]
	if clientSeq != 0 {
		member.ClientSeq = clientSeq
	}
	rally.Members = append(rally.Members[:idx], rally.Members[idx+1:]...)
	rally.Version++
	s.putLocked(rally)
	copy := rally.Clone()
	s.mu.Unlock()
	s.emitLeft(copy, member, "left")
	if err := s.repo.SaveRally(ctx, copy); err != nil {
		log.Warnf("save rally leave=%d role=%d: %v", copy.RallyID, roleID, err)
	}
	s.pushRally(copy)
	return copy, nil
}

// Launch 发起集结：生成队长 March（携带全部成员队伍），成员各自返程来源记录在成员中。
func (s *Service) Launch(ctx context.Context, roleID, rallyID, clientSeq int64) (*model.Rally, *model.March, error) {
	now := nowMS()
	s.mu.Lock()
	rally := s.rallies[rallyID]
	if rally == nil {
		s.mu.Unlock()
		return nil, nil, ErrNotFound
	}
	if rally.LeaderRoleID != roleID {
		s.mu.Unlock()
		return nil, nil, fmt.Errorf("only leader can launch rally")
	}
	if rally.State != model.RallyRecruiting {
		s.mu.Unlock()
		return nil, nil, ErrState
	}
	if rally.ExpireAtMS > 0 && rally.ExpireAtMS <= now {
		s.mu.Unlock()
		s.Expire(ctx, rallyID, now)
		return nil, nil, ErrState
	}
	rally.Normalize()
	if len(rally.Members) == 0 {
		s.mu.Unlock()
		return nil, nil, ErrInvalid
	}
	for _, member := range rally.Members {
		if err := s.host.CheckMarchLimitLocked(member.RoleID); err != nil {
			s.mu.Unlock()
			return nil, nil, err
		}
	}
	s.mu.Unlock()
	intent := rally.Intent
	if _, err := s.host.ValidateTarget(roleID, rally.LeaderGuildID, rally.TargetTileID, intent); err != nil {
		return nil, nil, err
	}
	city := s.host.City(roleID)
	if city == nil {
		return nil, nil, fmt.Errorf("role has no city")
	}
	target := s.host.Tile(rally.TargetTileID)
	if err := s.host.CheckTileIdle(target); err != nil {
		return nil, nil, err
	}
	tx, tz := model.TileCoords(rally.TargetTileID)
	steps, err := s.host.FindPath(ctx, city.X, city.Z, tx, tz)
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
		_, unitSpeed, err := s.host.NormalizeUnits(unitsPB(rmUnits))
		if err != nil {
			return nil, nil, err
		}
		if speed == 0 || unitSpeed < speed {
			speed = unitSpeed
		}
		origin := rm.OriginTileID
		if origin == 0 {
			if c := s.host.City(rm.RoleID); c != nil {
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
		return nil, nil, ErrInvalid
	}
	if speed == 0 {
		speed = 1
	}
	marchID, err := s.repo.NextID(ctx, s.opts.WorldID, "march")
	if err != nil {
		return nil, nil, fmt.Errorf("allocate march id: %w", err)
	}
	travel := s.host.TravelMS(steps, speed)
	march := &model.March{
		MarchID: marchID, WorldID: s.opts.WorldID, RoleID: rally.LeaderRoleID, GuildID: rally.LeaderGuildID,
		FromTileID: city.TileID, ToTileID: rally.TargetTileID, Path: steps, PathVersion: s.opts.MapVersion,
		Purpose: model.PurposeFromIntent(intent), Intent: intent, Members: members, Units: allUnits,
		Speed: speed, DepartAtMS: now, ArriveAtMS: now + travel, NextActionAtMS: now + travel,
		State: model.MarchMarching, ClientSeq: clientSeq, RallyID: rally.RallyID,
		Version: 1, CreatedAtMS: now, UpdatedAtMS: now,
	}
	if target != nil {
		march.Target = s.host.TargetSnapshot(march, target, now)
	} else {
		march.Target = model.TargetSnapshot{TileID: rally.TargetTileID, CapturedAtMS: now}
	}
	if err := s.repo.SaveMarch(ctx, march); err != nil {
		return nil, nil, fmt.Errorf("save march: %w", err)
	}
	s.mu.Lock()
	rally.State = model.RallyLaunched
	rally.MarchID = march.MarchID
	rally.Version++
	s.host.PutMarchLocked(march)
	s.putLocked(rally)
	copy := rally.Clone()
	s.mu.Unlock()
	if err := s.repo.SaveRally(ctx, copy); err != nil {
		log.Warnf("save launched rally=%d: %v", copy.RallyID, err)
	}
	s.pushRally(copy)
	s.host.PushMarch(march)
	return copy, march, nil
}

// Cancel 取消集结；已发起时同时取消队长 March，成员由 CancelMarch 逐人返程解锁。
func (s *Service) Cancel(ctx context.Context, roleID, rallyID, clientSeq int64) (*model.Rally, error) {
	s.mu.Lock()
	rally := s.rallies[rallyID]
	if rally == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if rally.LeaderRoleID != roleID {
		s.mu.Unlock()
		return nil, fmt.Errorf("only leader can cancel rally")
	}
	state := rally.State
	marchID := rally.MarchID
	s.mu.Unlock()
	if state != model.RallyRecruiting && state != model.RallyLaunched {
		return nil, ErrState
	}
	if state == model.RallyLaunched && marchID != 0 {
		// 战斗中的集结不能取消；返回错误让调用方保留集结状态并等待战斗结算。
		if _, err := s.host.CancelMarch(ctx, roleID, marchID); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	rally = s.rallies[rallyID]
	if rally == nil {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if rally.State == model.RallyCancelled || rally.State == model.RallyExpired {
		copy := rally.Clone()
		s.mu.Unlock()
		return copy, nil
	}
	members := append([]model.RallyMember(nil), rally.Members...)
	rally.State = model.RallyCancelled
	rally.Version++
	s.removeLocked(rally)
	copy := rally.Clone()
	s.mu.Unlock()
	if state == model.RallyRecruiting {
		for _, member := range members {
			s.emitLeft(copy, member, "cancelled")
		}
	}
	if err := s.repo.SaveRally(ctx, copy); err != nil {
		log.Warnf("save cancelled rally=%d: %v", copy.RallyID, err)
	}
	s.pushRally(copy)
	return copy, nil
}

// NotifyFailed 在创建/加入集结失败时发送 RALLY_LEFT 事件，让 game 释放已锁定的部队。
func (s *Service) NotifyFailed(roleID, clientSeq int64, lockID, reason string) {
	if roleID <= 0 {
		return
	}
	ev := s.host.NewEvent(roleID, pb.WorldEventType_WORLD_EVENT_RALLY_LEFT, 0, 0, 0, clientSeq, reason)
	if ev == nil {
		return
	}
	ev.LockId = lockID
	ev.ParticipantId = roleID
	ev.SettlementKey = fmt.Sprintf("rally:fail:role:%d:lock:%s", roleID, lockID)
	s.host.DispatchEvent(ev)
}

// RetireForMarch 在集结 March 结束（到达返程/失败）后移除活跃映射，
// 状态标记为 EXPIRED 表示本轮集结结束；重复调用幂等。
func (s *Service) RetireForMarch(ctx context.Context, rallyID int64) {
	if rallyID == 0 {
		return
	}
	s.mu.Lock()
	rally := s.rallies[rallyID]
	if rally == nil {
		s.mu.Unlock()
		return
	}
	if rally.State != model.RallyLaunched {
		s.mu.Unlock()
		return
	}
	rally.State = model.RallyExpired
	rally.Version++
	s.removeLocked(rally)
	copy := rally.Clone()
	s.mu.Unlock()
	if err := s.repo.SaveRally(ctx, copy); err != nil {
		log.Warnf("save retired rally=%d: %v", copy.RallyID, err)
	}
	s.pushRally(copy)
}

// Expire 由统一 timer 触发，招募超时自动过期并通知成员解锁。
func (s *Service) Expire(ctx context.Context, rallyID int64, now int64) {
	s.mu.Lock()
	rally := s.rallies[rallyID]
	if rally == nil || rally.State != model.RallyRecruiting || rally.ExpireAtMS > now {
		s.mu.Unlock()
		return
	}
	members := append([]model.RallyMember(nil), rally.Members...)
	rally.State = model.RallyExpired
	rally.Version++
	s.removeLocked(rally)
	copy := rally.Clone()
	s.mu.Unlock()
	for _, member := range members {
		s.emitLeft(copy, member, "expired")
	}
	if err := s.repo.SaveRally(ctx, copy); err != nil {
		log.Warnf("save expired rally=%d: %v", copy.RallyID, err)
	}
	s.pushRally(copy)
}
