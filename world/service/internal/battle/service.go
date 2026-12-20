package battle

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	logx "github.com/zhenhuasu/mgame/core/log"
	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
	svcmetrics "github.com/zhenhuasu/mgame/world/service/internal/metrics"
)

var log = logx.New("world.service")

func (s *Service) shardIndex(battleID int64) int {
	if len(s.battleShards) <= 1 {
		return 0
	}
	idx := battleID % int64(len(s.battleShards))
	if idx < 0 {
		idx = -idx
	}
	return int(idx)
}

func (s *Service) putLocked(b *model.Battle) {
	s.battles[b.BattleID] = b
	if len(s.battleShards) > 0 {
		s.battleShards[s.shardIndex(b.BattleID)][b.BattleID] = struct{}{}
	}
	s.battleByTile[b.TileID] = b.BattleID
	svcmetrics.BattlesRunning.Set(float64(len(s.battles)))
}

func (s *Service) removeLocked(b *model.Battle) {
	delete(s.battles, b.BattleID)
	if len(s.battleShards) > 0 {
		delete(s.battleShards[s.shardIndex(b.BattleID)], b.BattleID)
	}
	if s.battleByTile[b.TileID] == b.BattleID {
		delete(s.battleByTile, b.TileID)
	}
	delete(s.casts, b.BattleID)
	delete(s.views, b.BattleID)
	svcmetrics.BattlesRunning.Set(float64(len(s.battles)))
}

// PutLocked 在已持有共享世界锁时登记战斗，供测试与组合根恢复状态使用。
func (s *Service) PutLocked(b *model.Battle) { s.putLocked(b) }

// RemoveLocked 在已持有共享世界锁时移除战斗。
func (s *Service) RemoveLocked(b *model.Battle) { s.removeLocked(b) }

// ShardIndex 返回战斗所属分片索引。
func (s *Service) ShardIndex(battleID int64) int { return s.shardIndex(battleID) }

// GetLocked 返回内存中的战斗引用，调用方必须持有共享世界锁。
func (s *Service) GetLocked(battleID int64) *model.Battle { return s.battles[battleID] }

// HasLocked 判断战斗是否仍在内存中，调用方必须持有共享世界锁。
func (s *Service) HasLocked(battleID int64) bool { return s.battles[battleID] != nil }

// InShardLocked 判断战斗是否登记在指定分片，调用方必须持有共享世界锁。
func (s *Service) InShardLocked(shard int, battleID int64) bool {
	if shard < 0 || shard >= len(s.battleShards) {
		return false
	}
	_, ok := s.battleShards[shard][battleID]
	return ok
}

// PendingCastCount 返回指定战斗当前排队待执行的指令数。
func (s *Service) PendingCastCount(battleID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.casts[battleID])
}

// FinalizeLocked 在已持有共享世界锁时结束战斗并返回结算结果；调用方负责解锁后调用 FinishHandler。
func (s *Service) FinalizeLocked(ctx context.Context, b *model.Battle, winner int32, now int64) Outcome {
	return s.finalizeLocked(ctx, b, winner, now)
}

func (s *Service) addParticipantLocked(battle *model.Battle, p model.BattleParticipant) {
	if battle == nil || p.RoleID == 0 && !p.NPC {
		return
	}
	for i := range battle.Participants {
		cur := &battle.Participants[i]
		if cur.RoleID == p.RoleID && cur.Side == p.Side && cur.NPC == p.NPC {
			if cur.LockID == "" {
				cur.LockID = p.LockID
			}
			if cur.ClientSeq == 0 {
				cur.ClientSeq = p.ClientSeq
			}
			if cur.SourceMarchID == 0 {
				cur.SourceMarchID = p.SourceMarchID
			}
			if cur.OriginTileID == 0 {
				cur.OriginTileID = p.OriginTileID
			}
			if cur.GuildID == 0 {
				cur.GuildID = p.GuildID
			}
			return
		}
	}
	battle.Participants = append(battle.Participants, p)
}

// StartLocked 在已持有共享世界锁时构造并登记战斗；地块/March 字段由根包编排更新。
func (s *Service) StartLocked(march *model.March, tile *model.Tile, battleID, now int64) (*model.Battle, error) {
	if march == nil || tile == nil {
		return nil, fmt.Errorf("invalid battle args")
	}
	if len(tile.Garrisons) == 0 {
		return nil, fmt.Errorf("no defender")
	}
	battle := &model.Battle{
		BattleID: battleID, WorldID: s.opts.WorldID, TileID: tile.TileID,
		MapVersion: s.opts.MapVersion, ConfigVersion: s.opts.ConfigVersion,
		State: model.BattleRunning, Seed: now ^ battleID, ServerTick: 1,
		StartAtMS: now, NextTickAtMS: now + s.opts.TickMs,
		MaxEndAtMS:     now + s.opts.MaxDuration.Milliseconds(),
		AttackerRoleID: march.RoleID, AttackerGuildID: march.GuildID,
		AttackerMarchID: march.MarchID, Version: 1,
	}
	nextUnitID := int64(0)
	for _, member := range march.Members {
		if len(member.Units) == 0 {
			continue
		}
		participant := model.BattleParticipant{
			RoleID: member.RoleID, GuildID: member.GuildID, Side: model.SideAttacker,
			LockID: member.LockID, ClientSeq: member.ClientSeq, SourceMarchID: march.MarchID,
			OriginTileID: member.OriginTileID,
		}
		s.addParticipantLocked(battle, participant)
		battle.Attacker = append(battle.Attacker, s.battleUnits(member.RoleID, model.SideAttacker, member.Units, now, &nextUnitID)...)
	}
	for _, g := range tile.Garrisons {
		if len(g.Units) == 0 {
			continue
		}
		roleID := g.RoleID
		npc := g.NPC || roleID == 0
		participant := model.BattleParticipant{
			RoleID: roleID, GuildID: g.GuildID, Side: model.SideDefender,
			LockID: g.LockID, SourceMarchID: g.SourceMarchID, NPC: npc,
		}
		s.addParticipantLocked(battle, participant)
		battle.Defender = append(battle.Defender, s.battleUnits(roleID, model.SideDefender, g.Units, now, &nextUnitID)...)
	}
	if len(battle.Attacker) == 0 || len(battle.Defender) == 0 {
		return nil, fmt.Errorf("empty battle side")
	}
	for _, p := range battle.Participants {
		if p.Side != model.SideDefender {
			continue
		}
		if battle.DefenderRoleID == 0 {
			battle.DefenderRoleID = p.RoleID
			battle.DefenderGuildID = p.GuildID
		}
		if p.RoleID == tile.OwnerRoleID && tile.OwnerRoleID != 0 {
			battle.DefenderRoleID = tile.OwnerRoleID
			battle.DefenderGuildID = tile.OwnerGuildID
			break
		}
	}
	battle.NextUnitID = nextUnitID
	s.putLocked(battle)
	return battle, nil
}

// AddDefenderUnitsLocked 把增援成员并入进行中战斗防守方，调用方必须持有共享世界锁。
func (s *Service) AddDefenderUnitsLocked(battle *model.Battle, member model.MarchMember, sourceMarchID int64, units []model.UnitStack, now int64) {
	if battle == nil || len(units) == 0 {
		return
	}
	next := battle.NextUnitID
	def := model.BattleParticipant{
		RoleID: member.RoleID, GuildID: member.GuildID, Side: model.SideDefender,
		LockID: member.LockID, ClientSeq: member.ClientSeq, SourceMarchID: sourceMarchID,
		OriginTileID: member.OriginTileID,
	}
	s.addParticipantLocked(battle, def)
	battle.Defender = append(battle.Defender, s.battleUnits(member.RoleID, model.SideDefender, units, now, &next)...)
	battle.NextUnitID = next
	battle.Version++
}

func (s *Service) battleUnits(roleID int64, side model.BattleSide, stack []model.UnitStack, now int64, nextID *int64) []model.BattleUnit {
	out := make([]model.BattleUnit, 0, len(stack))
	for i, st := range stack {
		tpl := s.units[st.UnitID]
		if tpl == nil || st.Count <= 0 {
			continue
		}
		hp := st.HP
		if hp <= 0 {
			hp = st.Count * tpl.Hp
		}
		*nextID++
		out = append(out, model.BattleUnit{
			BattleUnitID:   *nextID,
			RoleID:         roleID,
			Side:           side,
			UnitID:         st.UnitID,
			Count:          st.Count,
			HP:             hp,
			MaxHP:          st.Count * tpl.Hp,
			Morale:         st.Morale,
			Row:            int32(i / 10),
			Col:            int32(i % 10),
			NextAttackTick: 1,
			Cooldowns:      map[int64]int32{},
		})
	}
	return out
}

// BuildUnits 暴露给根包与测试构造战斗单位，保持原生成规则。
func (s *Service) BuildUnits(roleID int64, side model.BattleSide, stack []model.UnitStack, now int64, nextID *int64) []model.BattleUnit {
	return s.battleUnits(roleID, side, stack, now, nextID)
}

// SaveNew 持久化刚启动的战斗并由根包触发快照推送。
func (s *Service) SaveNew(ctx context.Context, b *model.Battle) {
	s.saveBattleNow(ctx, b)
}

// Cast 把玩家技能指令加入下一 tick 队列；clientSeq 在同场战斗内幂等。
func (s *Service) Cast(roleID, battleID, casterID, skillID, targetID, clientSeq int64, clientTick int32) (int32, error) {
	now := time.Now().UnixMilli()
	cmd := &model.BattleCommand{
		BattleID: battleID, RoleID: roleID, CasterID: casterID, SkillID: skillID,
		TargetID: targetID, ClientSeq: clientSeq, ClientTick: clientTick,
		Action: 0, CreatedAtMS: now,
	}
	fail := func(code int32, reason string) (int32, error) {
		cmd.Code, cmd.Reason = code, reason
		s.saveBattleCommand(cmd)
		return 0, errors.New(reason)
	}

	s.mu.Lock()
	battle := s.battles[battleID]
	if battle == nil {
		s.mu.Unlock()
		return fail(1, ErrBattleNotFound.Error())
	}
	if battle.State != model.BattleRunning {
		s.mu.Unlock()
		return fail(1, ErrBattleClosed.Error())
	}
	sideKind, ok := battleSideForRole(battle, roleID)
	if !ok {
		s.mu.Unlock()
		return fail(1, ErrBattleNotYours.Error())
	}
	key := fmt.Sprintf("%d:%d", roleID, clientSeq)
	if _, ok := battle.CommandSeen[key]; ok {
		tick := battle.ServerTick
		s.mu.Unlock()
		return tick, nil
	}
	if len(s.casts[battleID]) >= int(s.opts.MaxCommandsPerTick) {
		s.mu.Unlock()
		return fail(1, "cast queue full")
	}
	roleCount := 0
	for _, cast := range s.casts[battleID] {
		if cast.roleID == roleID {
			roleCount++
		}
	}
	if roleCount >= int(s.opts.MaxCommandsPerRoleTick) {
		s.mu.Unlock()
		return fail(1, "role command limit")
	}
	side := battle.Attacker
	if sideKind == model.SideDefender {
		side = battle.Defender
	}
	caster := findSideUnit(side, casterID)
	if caster == nil || caster.Count <= 0 || caster.RoleID != roleID {
		s.mu.Unlock()
		return fail(1, "caster not alive")
	}
	tpl := s.units[caster.UnitID]
	skill := s.skills[skillID]
	if skill == nil || tpl == nil || !containsInt64(tpl.SkillIds, skillID) {
		s.mu.Unlock()
		return fail(1, "skill not available")
	}
	if caster.Cooldowns[skillID] > 0 || caster.Energy < skill.EnergyCost {
		s.mu.Unlock()
		return fail(1, "skill not ready")
	}
	if _, ok := battle.CommandSeen[key]; !ok {
		if battle.CommandSeen == nil {
			battle.CommandSeen = make(map[string]int32)
		}
		battle.CommandSeen[key] = battle.ServerTick
	}
	s.casts[battleID] = append(s.casts[battleID], pendingCast{
		roleID: roleID, casterID: casterID, skillID: skillID,
		targetID: targetID, clientSeq: clientSeq, clientTick: clientTick,
	})
	cmd.ServerTick = battle.ServerTick
	tick := battle.ServerTick
	s.mu.Unlock()
	cmd.Code = 0
	s.saveBattleCommand(cmd)
	return tick, nil
}

// Action 处理撤退等指令。
func (s *Service) Action(ctx context.Context, roleID, battleID int64, action pb.BattleAction) error {
	if action != pb.BattleAction_BATTLE_ACTION_RETREAT {
		return fmt.Errorf("unsupported action")
	}
	s.mu.Lock()
	battle := s.battles[battleID]
	if battle == nil {
		s.mu.Unlock()
		return ErrBattleNotFound
	}
	if battle.State != model.BattleRunning {
		s.mu.Unlock()
		return ErrBattleClosed
	}
	sideKind, ok := battleSideForRole(battle, roleID)
	if !ok {
		s.mu.Unlock()
		return ErrBattleNotYours
	}
	side := battle.Attacker
	if sideKind == model.SideDefender {
		side = battle.Defender
	}
	at := battle.ServerTick + 1
	marked := 0
	for i := range side {
		if side[i].RoleID == roleID {
			side[i].Retreating = true
			side[i].RetreatAtTick = at
			marked++
		}
	}
	if marked == 0 {
		s.mu.Unlock()
		return ErrBattleNotYours
	}
	battle.Version++
	s.mu.Unlock()
	return nil
}

func battleSideForRole(b *model.Battle, roleID int64) (model.BattleSide, bool) {
	if b == nil || roleID <= 0 {
		return 0, false
	}
	if len(b.Participants) > 0 {
		for _, p := range b.Participants {
			if p.RoleID == roleID && !p.NPC {
				return p.Side, true
			}
		}
		return 0, false
	}
	if roleID == b.AttackerRoleID {
		return model.SideAttacker, true
	}
	if roleID == b.DefenderRoleID {
		return model.SideDefender, true
	}
	return 0, false
}

func battleHasRole(b *model.Battle, roleID int64) bool {
	_, ok := battleSideForRole(b, roleID)
	return ok
}

// Roles 返回战斗涉及的非 NPC 角色 ID。
func Roles(b *model.Battle) []int64 {
	if b == nil {
		return nil
	}
	seen := map[int64]bool{}
	var out []int64
	add := func(id int64) {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(b.Participants) > 0 {
		for _, p := range b.Participants {
			if !p.NPC {
				add(p.RoleID)
			}
		}
	}
	add(b.AttackerRoleID)
	add(b.DefenderRoleID)
	return out
}

func findSideUnit(side []model.BattleUnit, id int64) *model.BattleUnit {
	for i := range side {
		if side[i].BattleUnitID == id {
			return &side[i]
		}
	}
	return nil
}

func (s *Service) saveBattleCommand(cmd *model.BattleCommand) {
	if cmd == nil || !s.opts.ReplayEnabled {
		return
	}
	if err := s.repo.SaveBattleCommand(context.Background(), cmd); err != nil {
		log.Warnf("save battle command battle=%d seq=%d: %v", cmd.BattleID, cmd.ClientSeq, err)
	}
}

// AdvanceShard 推进单个战斗分片；锁内完成模拟与移除，锁外通过 FinishHandler 执行跨域结算。
func (s *Service) AdvanceShard(ctx context.Context, now int64, shard int) {
	if s == nil {
		return
	}
	var outcomes []Outcome
	s.mu.Lock()
	if shard >= 0 && shard < len(s.battleShards) {
		ids := make([]int64, 0, len(s.battleShards[shard]))
		for id := range s.battleShards[shard] {
			ids = append(ids, id)
		}
		for _, id := range ids {
			b := s.battles[id]
			if b == nil || b.State != model.BattleRunning {
				continue
			}
			for b.NextTickAtMS <= now && b.State == model.BattleRunning {
				finished, winner := s.advanceBattleLocked(ctx, b, now)
				b.NextTickAtMS += s.opts.TickMs
				if now-b.NextTickAtMS > 5000 {
					b.NextTickAtMS = now + s.opts.TickMs
				}
				if finished {
					outcomes = append(outcomes, s.finalizeLocked(ctx, b, winner, now))
					break
				}
			}
			if b.State == model.BattleRunning && now >= b.MaxEndAtMS {
				outcomes = append(outcomes, s.finalizeLocked(ctx, b, battleWinner(b), now))
			}
		}
	}
	s.mu.Unlock()
	for _, out := range outcomes {
		if s.finish != nil {
			s.finish.OnBattleFinished(ctx, out)
		}
	}
}

// finalizeLocked 在持有共享锁时写入战斗终态并移除内存，返回给根包做跨域编排。
func (s *Service) finalizeLocked(ctx context.Context, b *model.Battle, winner int32, now int64) Outcome {
	if b == nil || b.State != model.BattleRunning {
		return Outcome{}
	}
	results := s.participantResultsLocked(b)
	rewardsAll := []*pb.TaskReward(nil)
	if s.rewards != nil {
		rewardsAll = s.rewards(b.TileID, winner)
	}
	b.State = model.BattleFinished
	b.Winner = winner
	b.Version++

	var attackerKills, defenderKills int64
	for _, r := range results {
		if r.Side == model.SideAttacker {
			attackerKills += r.Kills
		} else {
			defenderKills += r.Kills
		}
	}
	participants := ParticipantsFor(b)
	attackerRoles := make([]int64, 0)
	contrib := map[int64]int64{}
	for _, p := range participants {
		if p.Side == model.SideAttacker && !p.NPC && p.RoleID > 0 {
			attackerRoles = append(attackerRoles, p.RoleID)
			contrib[p.RoleID] = p.Contribution
		}
	}
	rewardsByRole := splitBattleRewards(rewardsAll, contrib, attackerRoles)
	survivorsByRole := map[int64][]model.UnitStack{}
	for _, r := range results {
		if r.Side == model.SideAttacker {
			if _, ok := survivorsByRole[r.RoleID]; !ok {
				survivorsByRole[r.RoleID] = model.CloneUnits(r.Survivors)
			} else {
				survivorsByRole[r.RoleID] = model.MergeUnitStacks(survivorsByRole[r.RoleID], r.Survivors)
			}
		}
	}
	as, al, _ := sideResultTotals(results, model.SideAttacker)
	ds, dl, _ := sideResultTotals(results, model.SideDefender)
	out := Outcome{
		Battle: b, Winner: winner, Now: now, Participants: participants, Results: results,
		RewardsAll: rewardsAll, RewardsByRole: rewardsByRole, SurvivorsByRole: survivorsByRole,
		AttackerKills: attackerKills, DefenderKills: defenderKills,
		AttackerSurvivors: as, AttackerLosses: al, DefenderSurvivors: ds, DefenderLosses: dl,
	}
	if s.finish != nil {
		s.finish.ApplyOutcomeLocked(ctx, out)
	}
	s.saveBattleNow(ctx, b)
	s.saveCheckpointLocked(ctx, b, now)
	s.removeLocked(b)
	return out
}

// Battles 返回角色参与中的战斗快照。
func (s *Service) Battles(roleID int64) []*pb.BattleInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*pb.BattleInfo, 0)
	for _, b := range s.battles {
		if battleHasRole(b, roleID) {
			out = append(out, s.battlePB(b))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].BattleId < out[j].BattleId })
	return out
}

// Snapshot 返回单场战斗的完整快照。
func (s *Service) Snapshot(roleID, battleID int64) (*pb.BattleSnapshotNotify, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.battles[battleID]
	if b == nil {
		return nil, ErrBattleNotFound
	}
	if !battleHasRole(b, roleID) {
		if _, ok := s.views[battleID][roleID]; !ok {
			return nil, ErrBattleNotYours
		}
	}
	return s.battleSnapshotPB(b), nil
}

// SnapshotByID 返回管理/观战用快照；进行中战斗从内存读取。
func (s *Service) SnapshotByID(roleID, battleID int64) (*pb.BattleSnapshotNotify, error) {
	return s.Snapshot(roleID, battleID)
}

// PushSnapshot 广播指定战斗的当前快照给参与者与观战者。
func (s *Service) PushSnapshot(b *model.Battle) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pushBattleSnapshotLocked(b)
}

func (s *Service) pushBattleSnapshotLocked(b *model.Battle) {
	roles := Roles(b)
	for roleID := range s.views[b.BattleID] {
		roles = append(roles, roleID)
	}
	if s.sink != nil {
		s.sink.PushWorld(roles, s.battleSnapshotPB(b))
	}
}

// Spectate 订阅/取消订阅进行中战斗的只读快照。
func (s *Service) Spectate(roleID, battleID int64, stop bool) error {
	if roleID <= 0 {
		return ErrBattleNotYours
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.battles[battleID]
	if b == nil || b.State != model.BattleRunning {
		return ErrBattleNotFound
	}
	if stop {
		if set := s.views[battleID]; set != nil {
			delete(set, roleID)
			if len(set) == 0 {
				delete(s.views, battleID)
			}
		}
		return nil
	}
	if s.views[battleID] == nil {
		s.views[battleID] = make(map[int64]struct{})
	}
	s.views[battleID][roleID] = struct{}{}
	return nil
}

// Replay 返回按 tick 排序的关键帧与指令日志。
func (s *Service) Replay(ctx context.Context, roleID, battleID int64, fromTick, limit int32) (*pb.BattleReplayAck, error) {
	var stored *model.Battle
	var info *pb.BattleInfo
	s.mu.Lock()
	if live := s.battles[battleID]; live != nil {
		// 在锁内同时复制角色校验与展示快照，避免 tick 修改单位时发生数据竞争。
		info = s.battlePB(live)
		copy := *live
		stored = &copy
	}
	s.mu.Unlock()
	if stored == nil {
		b, ok, err := s.repo.GetBattle(ctx, s.opts.WorldID, battleID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrBattleNotFound
		}
		stored = b
		info = s.battlePB(b)
	}
	if roleID != stored.AttackerRoleID && roleID != stored.DefenderRoleID {
		return nil, ErrBattleNotYours
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	frames, err := s.repo.LoadBattleReplayFrames(ctx, battleID, fromTick, limit)
	if err != nil {
		return nil, err
	}
	commands, err := s.repo.LoadBattleCommands(ctx, battleID)
	if err != nil {
		return nil, err
	}
	byTick := make(map[int32][]*pb.BattleCommandLog)
	for i := range commands {
		cmd := &commands[i]
		if fromTick > 0 && cmd.ServerTick < fromTick {
			continue
		}
		byTick[cmd.ServerTick] = append(byTick[cmd.ServerTick], &pb.BattleCommandLog{
			BattleId: cmd.BattleID, ServerTick: cmd.ServerTick, RoleId: cmd.RoleID,
			CasterId: cmd.CasterID, SkillId: cmd.SkillID, TargetId: cmd.TargetID,
			ClientSeq: cmd.ClientSeq, ClientTick: cmd.ClientTick, Action: cmd.Action,
			Code: cmd.Code, Reason: cmd.Reason,
		})
	}
	out := make([]*pb.BattleReplayFrame, 0, len(frames))
	for _, f := range frames {
		snapshot := &pb.BattleSnapshotNotify{}
		if err := snapshot.Unmarshal(f.Snapshot); err != nil {
			log.Warnf("decode replay frame battle=%d tick=%d: %v", battleID, f.Tick, err)
			continue
		}
		out = append(out, &pb.BattleReplayFrame{Tick: f.Tick, Snapshot: snapshot, Commands: byTick[f.Tick]})
	}
	return &pb.BattleReplayAck{Code: 0, Battle: info, Frames: out}, nil
}

// Load 恢复启动时的进行中战斗，并对关键帧做一致性校验。
func (s *Service) Load(ctx context.Context, battles []model.Battle) {
	for i := range battles {
		if err := s.validateCheckpoint(ctx, &battles[i]); err != nil {
			log.Warnf("world battle=%d checkpoint invalid, fallback mongo state: %v", battles[i].BattleID, err)
		}
	}
	s.mu.Lock()
	for i := range battles {
		s.putLocked(&battles[i])
	}
	s.mu.Unlock()
}

func (s *Service) validateCheckpoint(ctx context.Context, b *model.Battle) error {
	if b == nil || b.State != model.BattleRunning || b.LastCheckpointTick <= 0 {
		return nil
	}
	frames, err := s.repo.LoadBattleReplayFrames(ctx, b.BattleID, b.LastCheckpointTick, 1)
	if err != nil || len(frames) == 0 {
		return err
	}
	frame := frames[0]
	if frame.Tick != b.LastCheckpointTick {
		return nil
	}
	snapshot := &pb.BattleSnapshotNotify{}
	if err := snapshot.Unmarshal(frame.Snapshot); err != nil {
		return err
	}
	if snapshot.GetBattle() == nil || snapshot.GetBattle().GetBattleId() != b.BattleID ||
		snapshot.GetBattle().GetServerTick() != b.LastCheckpointTick {
		return fmt.Errorf("checkpoint snapshot mismatch battle=%d tick=%d", b.BattleID, frame.Tick)
	}
	return nil
}

// NeutralizeGuild 清理公会在运行中战斗上的归属引用，不改变战斗进程。
func (s *Service) NeutralizeGuild(ctx context.Context, guildID int64) {
	if guildID <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.NeutralizeGuildLocked(ctx, guildID)
}

// NeutralizeGuildLocked 在持有共享世界锁时清理战斗中的公会归属。
func (s *Service) NeutralizeGuildLocked(ctx context.Context, guildID int64) {
	if guildID <= 0 {
		return
	}
	for _, b := range s.battles {
		changed := false
		if b.AttackerGuildID == guildID {
			b.AttackerGuildID = 0
			changed = true
		}
		if b.DefenderGuildID == guildID {
			b.DefenderGuildID = 0
			changed = true
		}
		if changed {
			b.Version++
			s.saveBattleNow(ctx, b)
		}
	}
}

// SaveCheckpointLocked 在持有共享锁时保存关键帧，供可靠性测试与组合根使用。
func (s *Service) SaveCheckpointLocked(ctx context.Context, b *model.Battle, now int64) {
	s.saveCheckpointLocked(ctx, b, now)
}

// SaveNow 立即持久化战斗，使用批量 worker 或直写仓储。
func (s *Service) SaveNow(ctx context.Context, b *model.Battle) { s.saveBattleNow(ctx, b) }

func (s *Service) saveCheckpointLocked(ctx context.Context, b *model.Battle, now int64) {
	if !s.opts.ReplayEnabled || b == nil {
		return
	}
	if b.State == model.BattleRunning {
		if b.LastCheckpointTick == b.ServerTick {
			return
		}
		ticks := s.opts.CheckpointTicks
		if ticks <= 0 {
			ticks = s.opts.KeyframeTicks
		}
		if ticks <= 0 {
			ticks = 50
		}
		tickDue := b.ServerTick%ticks == 0
		intervalDue := s.opts.CheckpointInterval > 0 &&
			(b.LastCheckpointMS == 0 || now-b.LastCheckpointMS >= s.opts.CheckpointInterval.Milliseconds())
		if !tickDue && !intervalDue {
			return
		}
	}
	snapshot, err := s.battleSnapshotPB(b).Marshal()
	if err != nil {
		log.Warnf("marshal replay snapshot battle=%d tick=%d: %v", b.BattleID, b.ServerTick, err)
		return
	}
	frame := &model.BattleReplayFrame{
		BattleID: b.BattleID, Tick: b.ServerTick, Snapshot: snapshot, CreatedAtMS: now,
		ExpireAt: time.Now().Add(s.opts.ReplayRetention),
	}
	if s.persist != nil {
		s.persist.MarkFrame(frame)
	} else if err := s.repo.SaveBattleReplayFrame(ctx, frame); err != nil {
		log.Warnf("save replay frame battle=%d tick=%d: %v", b.BattleID, b.ServerTick, err)
		return
	}
	b.LastCheckpointTick = b.ServerTick
	b.LastCheckpointMS = now
}

func (s *Service) saveBattleNow(ctx context.Context, b *model.Battle) {
	if b == nil {
		return
	}
	if s.persist != nil {
		if err := s.persist.FlushBattle(ctx, b); err != nil {
			log.Warnf("save battle=%d: %v", b.BattleID, err)
		}
		return
	}
	if err := s.repo.SaveBattle(ctx, b); err != nil {
		log.Warnf("save battle=%d: %v", b.BattleID, err)
	}
}

// Report 返回胜负对应的可读战报。
func Report(winner int32) string {
	switch winner {
	case 1:
		return "attacker wins"
	case 2:
		return "defender wins"
	default:
		return "draw"
	}
}
