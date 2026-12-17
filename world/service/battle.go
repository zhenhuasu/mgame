package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/zhenhuasu/mgame/world/model"

	pb "github.com/zhenhuasu/mgame/proto"
	worldpb "github.com/zhenhuasu/mgame/worlddata/pb"
)

var (
	ErrBattleNotFound = errors.New("battle not found")
	ErrBattleClosed   = errors.New("battle closed")
	ErrBattleNotYours = errors.New("battle not yours")
)

func (m *Manager) startBattle(ctx context.Context, march *model.March, tile *model.Tile, now int64) error {
	if len(tile.Garrison) == 0 {
		return fmt.Errorf("no defender")
	}
	battleID, err := m.repo.NextID(ctx, m.opts.WorldID, "battle")
	if err != nil {
		return fmt.Errorf("allocate battle id: %w", err)
	}
	nextUnitID := int64(0)
	attacker := m.battleUnits(march.RoleID, model.SideAttacker, march.Units, now, &nextUnitID)
	defenderRoleID := tile.OwnerRoleID
	if defenderRoleID == 0 {
		defenderRoleID = tile.GarrisonRoleID
	}
	defenderGuildID := tile.OwnerGuildID
	if defenderGuildID == 0 {
		defenderGuildID = tile.GarrisonGuildID
	}
	defender := m.battleUnits(defenderRoleID, model.SideDefender, tile.Garrison, now, &nextUnitID)
	if len(attacker) == 0 || len(defender) == 0 {
		return fmt.Errorf("empty battle side")
	}
	battle := &model.Battle{
		BattleID:        battleID,
		WorldID:         m.opts.WorldID,
		TileID:          tile.TileID,
		MapVersion:      m.opts.MapVersion,
		ConfigVersion:   m.opts.WorldConfigVersion,
		State:           model.BattleRunning,
		Seed:            now ^ battleID,
		ServerTick:      1,
		StartAtMS:       now,
		NextTickAtMS:    now + m.opts.Battle.TickMs,
		MaxEndAtMS:      now + m.opts.Battle.MaxDuration.Milliseconds(),
		AttackerRoleID:  march.RoleID,
		AttackerGuildID: march.GuildID,
		DefenderRoleID:  defenderRoleID,
		DefenderGuildID: defenderGuildID,
		NextUnitID:      nextUnitID,
		Attacker:        attacker,
		Defender:        defender,
		Version:         1,
	}
	tile.BattleID = battleID
	tile.Version++
	tile.UpdatedAtMS = now
	m.saveTile(ctx, tile)
	m.mu.Lock()
	m.putBattleLocked(battle)
	march.State = model.MarchFighting
	march.BattleID = battleID
	march.UpdatedAtMS = now
	march.Version++
	m.mu.Unlock()
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save fighting march=%d: %v", march.MarchID, err)
	}
	m.saveBattleNow(ctx, battle)
	m.push([]int64{battle.AttackerRoleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
	m.pushBattleSnapshot(battle)
	return nil
}

func (m *Manager) battleUnits(roleID int64, side model.BattleSide, stack []model.UnitStack, now int64, nextID *int64) []model.BattleUnit {
	out := make([]model.BattleUnit, 0, len(stack))
	for i, s := range stack {
		tpl := m.units[s.UnitID]
		if tpl == nil || s.Count <= 0 {
			continue
		}
		hp := s.HP
		if hp <= 0 {
			hp = s.Count * tpl.Hp
		}
		*nextID++
		out = append(out, model.BattleUnit{
			BattleUnitID:   *nextID,
			RoleID:         roleID,
			Side:           side,
			UnitID:         s.UnitID,
			Count:          s.Count,
			HP:             hp,
			MaxHP:          s.Count * tpl.Hp,
			Morale:         s.Morale,
			Row:            int32(i / 10),
			Col:            int32(i % 10),
			NextAttackTick: 1,
			Cooldowns:      map[int64]int32{},
		})
	}
	return out
}

// CastBattle 把玩家技能指令加入下一 tick 队列；clientSeq 在同场战斗内幂等。
func (m *Manager) CastBattle(roleID, battleID, casterID, skillID, targetID, clientSeq int64, clientTick int32) (int32, error) {
	now := time.Now().UnixMilli()
	cmd := &model.BattleCommand{
		BattleID: battleID, RoleID: roleID, CasterID: casterID, SkillID: skillID,
		TargetID: targetID, ClientSeq: clientSeq, ClientTick: clientTick,
		Action: 0, CreatedAtMS: now,
	}
	fail := func(code int32, reason string) (int32, error) {
		cmd.Code, cmd.Reason = code, reason
		m.saveBattleCommand(cmd)
		return 0, errors.New(reason)
	}

	m.mu.Lock()
	battle := m.battles[battleID]
	if battle == nil {
		m.mu.Unlock()
		return fail(1, ErrBattleNotFound.Error())
	}
	if battle.State != model.BattleRunning {
		m.mu.Unlock()
		return fail(1, ErrBattleClosed.Error())
	}
	if roleID != battle.AttackerRoleID && roleID != battle.DefenderRoleID {
		m.mu.Unlock()
		return fail(1, ErrBattleNotYours.Error())
	}
	key := fmt.Sprintf("%d:%d", roleID, clientSeq)
	if _, ok := battle.CommandSeen[key]; ok {
		tick := battle.ServerTick
		m.mu.Unlock()
		return tick, nil
	}
	if len(m.casts[battleID]) >= int(m.opts.Battle.MaxCommandsPerTick) {
		m.mu.Unlock()
		return fail(1, "cast queue full")
	}
	roleCount := 0
	for _, cast := range m.casts[battleID] {
		if cast.roleID == roleID {
			roleCount++
		}
	}
	if roleCount >= int(m.opts.Battle.MaxCommandsPerRoleTick) {
		m.mu.Unlock()
		return fail(1, "role command limit")
	}
	side := battle.Attacker
	if roleID == battle.DefenderRoleID {
		side = battle.Defender
	}
	caster := findSideUnit(side, casterID)
	if caster == nil || caster.Count <= 0 {
		m.mu.Unlock()
		return fail(1, "caster not alive")
	}
	tpl := m.units[caster.UnitID]
	skill := m.skills[skillID]
	if skill == nil || tpl == nil || !containsInt64(tpl.SkillIds, skillID) {
		m.mu.Unlock()
		return fail(1, "skill not available")
	}
	if caster.Cooldowns[skillID] > 0 || caster.Energy < skill.EnergyCost {
		m.mu.Unlock()
		return fail(1, "skill not ready")
	}
	if _, ok := battle.CommandSeen[key]; !ok {
		if battle.CommandSeen == nil {
			battle.CommandSeen = make(map[string]int32)
		}
		battle.CommandSeen[key] = battle.ServerTick
	}
	m.casts[battleID] = append(m.casts[battleID], pendingCast{
		roleID: roleID, casterID: casterID, skillID: skillID,
		targetID: targetID, clientSeq: clientSeq, clientTick: clientTick,
	})
	cmd.ServerTick = battle.ServerTick
	tick := battle.ServerTick
	m.mu.Unlock()
	cmd.Code = 0
	m.saveBattleCommand(cmd)
	return tick, nil
}

func findSideUnit(side []model.BattleUnit, id int64) *model.BattleUnit {
	for i := range side {
		if side[i].BattleUnitID == id {
			return &side[i]
		}
	}
	return nil
}

// saveBattleCommand 写入回放/客服核查所需的指令日志；失败仅告警。
func (m *Manager) saveBattleCommand(cmd *model.BattleCommand) {
	if cmd == nil || !m.opts.Battle.ReplayEnabled {
		return
	}
	if err := m.repo.SaveBattleCommand(context.Background(), cmd); err != nil {
		log.Warnf("save battle command battle=%d seq=%d: %v", cmd.BattleID, cmd.ClientSeq, err)
	}
}

// BattleAction 处理撤退等指令。
func (m *Manager) BattleAction(ctx context.Context, roleID, battleID int64, action pb.BattleAction) error {
	if action != pb.BattleAction_BATTLE_ACTION_RETREAT {
		return fmt.Errorf("unsupported action")
	}
	m.mu.Lock()
	battle := m.battles[battleID]
	if battle == nil {
		m.mu.Unlock()
		return ErrBattleNotFound
	}
	if battle.State != model.BattleRunning {
		m.mu.Unlock()
		return ErrBattleClosed
	}
	if roleID != battle.AttackerRoleID && roleID != battle.DefenderRoleID {
		m.mu.Unlock()
		return ErrBattleNotYours
	}
	side := battle.Attacker
	if roleID == battle.DefenderRoleID {
		side = battle.Defender
	}
	at := battle.ServerTick + 1
	for i := range side {
		side[i].Retreating = true
		side[i].RetreatAtTick = at
	}
	battle.Version++
	m.mu.Unlock()
	return nil
}

func (m *Manager) tickBattles(ctx context.Context, now int64) {
	for shard := range m.battleShards {
		m.tickBattlesShard(ctx, now, shard)
	}
}

func (m *Manager) tickBattlesShard(ctx context.Context, now int64, shard int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if shard >= len(m.battleShards) {
		return
	}
	for id := range m.battleShards[shard] {
		battle := m.battles[id]
		if battle == nil || battle.State != model.BattleRunning {
			continue
		}
		for battle.NextTickAtMS <= now && battle.State == model.BattleRunning {
			m.advanceBattleLocked(ctx, battle, now)
			battle.NextTickAtMS += m.opts.Battle.TickMs
			if now-battle.NextTickAtMS > 5000 {
				battle.NextTickAtMS = now + m.opts.Battle.TickMs
			}
		}
		if battle.State == model.BattleRunning && now >= battle.MaxEndAtMS {
			winner := battleWinner(battle)
			m.finishBattleLocked(ctx, battle, nil, winner, now)
		}
	}
}

func (m *Manager) advanceBattleLocked(ctx context.Context, battle *model.Battle, now int64) {
	battle.Events = nil
	battle.CastResults = nil
	battle.ServerTick++
	battleTicksTotal.Inc()
	for i := range battle.Attacker {
		m.regenEnergy(&battle.Attacker[i])
		m.tickCooldowns(&battle.Attacker[i])
	}
	for i := range battle.Defender {
		m.regenEnergy(&battle.Defender[i])
		m.tickCooldowns(&battle.Defender[i])
	}
	for _, cast := range m.casts[battle.BattleID] {
		m.applyCastLocked(battle, cast)
	}
	delete(m.casts, battle.BattleID)

	for i := range battle.Attacker {
		m.autoAttack(battle, &battle.Attacker[i])
	}
	for i := range battle.Defender {
		m.autoAttack(battle, &battle.Defender[i])
	}
	m.cleanupSide(&battle.Attacker)
	m.cleanupSide(&battle.Defender)
	battle.Version++
	if sideRetreated(battle.Attacker, battle.ServerTick) || sideRetreated(battle.Defender, battle.ServerTick) {
		winner := int32(0)
		switch {
		case sideRetreated(battle.Attacker, battle.ServerTick) && !sideRetreated(battle.Defender, battle.ServerTick):
			winner = 2
		case sideRetreated(battle.Defender, battle.ServerTick) && !sideRetreated(battle.Attacker, battle.ServerTick):
			winner = 1
		}
		m.finishBattleLocked(ctx, battle, nil, winner, now)
		return
	}
	if sideAlive(battle.Attacker) == 0 || sideAlive(battle.Defender) == 0 {
		m.finishBattleLocked(ctx, battle, nil, battleWinner(battle), now)
		return
	}
	m.persist.markBattle(battle)
	m.saveCheckpointLocked(ctx, battle, now)
	m.pushBattleSnapshotLocked(battle)
}

func (m *Manager) regenEnergy(u *model.BattleUnit) {
	tpl := m.units[u.UnitID]
	if tpl == nil || u.Count <= 0 {
		return
	}
	u.Energy += tpl.EnergyPerTick
	max := tpl.MaxEnergy * u.Count
	if max > 0 && u.Energy > max {
		u.Energy = max
	}
}

func (m *Manager) tickCooldowns(u *model.BattleUnit) {
	for id, cd := range u.Cooldowns {
		if cd <= 1 {
			delete(u.Cooldowns, id)
		} else {
			u.Cooldowns[id] = cd - 1
		}
	}
}

func (m *Manager) applyCastLocked(battle *model.Battle, cast pendingCast) {
	caster := findUnit(battle, cast.casterID)
	if caster == nil || caster.Count <= 0 {
		failPendingCast(battle, cast, "caster dead")
		return
	}
	skill := m.skills[cast.skillID]
	if skill == nil {
		failPendingCast(battle, cast, "unknown skill")
		return
	}
	tpl := m.units[caster.UnitID]
	if tpl == nil || !containsInt64(tpl.SkillIds, skill.Id) {
		failPendingCast(battle, cast, "skill not available")
		return
	}
	if caster.Cooldowns[skill.Id] > 0 || caster.Energy < skill.EnergyCost {
		failPendingCast(battle, cast, "not ready")
		return
	}
	target := findUnit(battle, cast.targetID)
	if target == nil || target.Count <= 0 {
		failPendingCast(battle, cast, "target missing")
		return
	}
	skillRange := skill.Range
	if skillRange <= 0 {
		skillRange = 1
	}
	if unitDistance(caster, target) > skillRange {
		failPendingCast(battle, cast, "target out of range")
		return
	}
	value := skill.EffectValue * max64(1, caster.Count)
	switch skill.EffectType {
	case "damage":
		if target.Side == caster.Side {
			failPendingCast(battle, cast, "invalid target")
			return
		}
		m.damageUnit(battle, caster, target, value, skill.Id)
	case "heal":
		if target.Side != caster.Side {
			failPendingCast(battle, cast, "invalid target")
			return
		}
		target.HP += value
		if target.HP > target.MaxHP {
			target.HP = target.MaxHP
		}
		m.recount(target)
		battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 2, CasterID: cast.casterID, TargetID: cast.targetID, SkillID: skill.Id, Value: value})
	default:
		failPendingCast(battle, cast, "unsupported effect")
		return
	}
	caster.Energy -= skill.EnergyCost
	if caster.Cooldowns == nil {
		caster.Cooldowns = map[int64]int32{}
	}
	caster.Cooldowns[skill.Id] = skill.CooldownTicks
	battle.CastResults = append(battle.CastResults, model.BattleCastResult{
		ServerTick: battle.ServerTick, RoleID: cast.roleID, CasterID: cast.casterID,
		SkillID: cast.skillID, TargetID: cast.targetID, ClientSeq: cast.clientSeq,
	})
}

func failPendingCast(battle *model.Battle, cast pendingCast, reason string) {
	battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 4, CasterID: cast.casterID, SkillID: cast.skillID, Reason: reason})
	battle.CastResults = append(battle.CastResults, model.BattleCastResult{
		ServerTick: battle.ServerTick, RoleID: cast.roleID, CasterID: cast.casterID,
		SkillID: cast.skillID, TargetID: cast.targetID, ClientSeq: cast.clientSeq,
		Code: 1, Reason: reason,
	})
}

func (m *Manager) autoAttack(battle *model.Battle, u *model.BattleUnit) {
	if u.Count <= 0 || u.Retreating {
		return
	}
	tpl := m.units[u.UnitID]
	if tpl == nil {
		return
	}
	if u.NextAttackTick > battle.ServerTick {
		return
	}
	interval := tpl.AttackIntervalTicks
	if interval <= 0 {
		interval = 10
	}
	u.NextAttackTick = battle.ServerTick + interval
	var enemies []model.BattleUnit
	if u.Side == model.SideAttacker {
		enemies = battle.Defender
	} else {
		enemies = battle.Attacker
	}
	target := selectTarget(enemies)
	if target == nil {
		return
	}
	damage := u.Count * tpl.Attack * 100 / (100 + targetDefense(m, target))
	m.damageUnit(battle, u, target, damage, 0)
}

func (m *Manager) damageUnit(battle *model.Battle, caster, target *model.BattleUnit, damage, skillID int64) {
	if damage <= 0 {
		damage = 1
	}
	before := target.Count
	target.HP -= damage
	if target.HP < 0 {
		target.HP = 0
	}
	m.recount(target)
	battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 1, CasterID: caster.BattleUnitID, TargetID: target.BattleUnitID, SkillID: skillID, Value: damage})
	if before > 0 && target.Count == 0 {
		battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 3, CasterID: caster.BattleUnitID, TargetID: target.BattleUnitID, Value: before})
	}
}

func (m *Manager) recount(u *model.BattleUnit) {
	tpl := m.units[u.UnitID]
	if tpl == nil || tpl.Hp <= 0 {
		u.Count = 0
		return
	}
	if u.HP <= 0 {
		u.Count = 0
		return
	}
	u.Count = (u.HP + tpl.Hp - 1) / tpl.Hp
	if u.HP > u.MaxHP {
		u.HP = u.MaxHP
	}
}

func targetDefense(m *Manager, u *model.BattleUnit) int64 {
	if tpl := m.units[u.UnitID]; tpl != nil {
		return tpl.Defense
	}
	return 0
}

func (m *Manager) cleanupSide(side *[]model.BattleUnit) {
	out := (*side)[:0]
	for _, u := range *side {
		if u.Count > 0 {
			out = append(out, u)
		}
	}
	*side = out
}

func (m *Manager) finishBattleLocked(ctx context.Context, battle *model.Battle, _ []model.BattleUnit, winner int32, now int64) {
	if battle.State != model.BattleRunning {
		return
	}
	rewards := m.battleRewards(battle.TileID, winner)
	battle.State = model.BattleFinished
	battle.Winner = winner
	battle.Version++
	tile := m.store.Tile(battle.TileID)
	if tile != nil {
		tile.BattleID = 0
		tile.Version++
		tile.UpdatedAtMS = now
		if winner == 1 && tile.ResourceStockMax > 0 {
			tile.ResourceStock = m.resourceStockAt(tile, now)
			tile.ResourceStockAtMS = now
		}
		m.saveTile(ctx, tile)
	}
	march := m.lookupFightingMarchLocked(battle.BattleID)
	var survivors, losses []model.UnitStack
	if march != nil {
		survivors, losses = battleSideResult(m, battle.Attacker)
		march.BattleID = 0
		march.UpdatedAtMS = now
		march.Version++
	}
	defenderSurvivors, defenderLosses := battleSideResult(m, battle.Defender)
	if winner == 2 && tile != nil {
		tile.Garrison = defenderSurvivors
		tile.GarrisonRoleID = battle.DefenderRoleID
		tile.GarrisonGuildID = battle.DefenderGuildID
		tile.StateFlags |= 1
		m.saveTile(ctx, tile)
	}
	m.saveBattleNow(ctx, battle)
	seq := int64(0)
	if march != nil {
		seq = march.ClientSeq
	}
	ev := m.newEvent(battle.AttackerRoleID, pb.WorldEventType_WORLD_EVENT_BATTLE, marchIDOf(march), battle.BattleID, battle.TileID, seq, "")
	if ev != nil {
		ev.Battle = &pb.WorldBattleResult{
			Winner: winner, Survivors: m.pbUnits(survivors), Losses: m.pbUnits(losses),
			Rewards: rewards, Report: battleReport(winner), AttackerKills: sumStacks(defenderLosses),
			DefenderKills: sumStacks(losses), RoleKills: sumStacks(defenderLosses),
		}
		m.dispatchEvent(ev)
	}
	if battle.DefenderRoleID > 0 && battle.DefenderRoleID != battle.AttackerRoleID {
		defEv := m.newEvent(battle.DefenderRoleID, pb.WorldEventType_WORLD_EVENT_BATTLE, 0, battle.BattleID, battle.TileID, 0, "")
		if defEv != nil {
			defEv.Battle = &pb.WorldBattleResult{
				Winner: winner, Survivors: m.pbUnits(defenderSurvivors), Losses: m.pbUnits(defenderLosses),
				Report: battleReport(winner), AttackerKills: sumStacks(defenderLosses),
				DefenderKills: sumStacks(losses), RoleKills: sumStacks(losses),
			}
			m.dispatchEvent(defEv)
		}
	}
	if march != nil {
		occupied := winner == 1 && tile != nil &&
			(march.Purpose == model.MarchPurposeOccupy || march.Purpose == model.MarchPurposeCollect)
		if occupied {
			march.Units = survivors
			m.occupyTile(ctx, march, tile, now)
			if march.Purpose == model.MarchPurposeCollect && tile.Structure == uint8(model.StructureResource) {
				m.startCollect(ctx, march, tile, now)
			} else {
				m.startReturn(ctx, march, survivors, now)
			}
		} else {
			m.startReturn(ctx, march, survivors, now)
		}
	}
	m.saveCheckpointLocked(ctx, battle, now)
	winnerRoleID := battle.AttackerRoleID
	switch winner {
	case 0:
		winnerRoleID = 0
	case 2:
		winnerRoleID = battle.DefenderRoleID
	}
	end := func() *pb.BattleEndNotify {
		return &pb.BattleEndNotify{
			BattleId: battle.BattleID, Winner: winner, Survivors: m.pbUnits(survivors), Losses: m.pbUnits(losses),
			Report: battleReport(winner), TileId: battle.TileID, WinnerRoleId: winnerRoleID,
			DefenderSurvivors: m.pbUnits(defenderSurvivors), DefenderLosses: m.pbUnits(defenderLosses),
			AttackerKills: sumStacks(defenderLosses), DefenderKills: sumStacks(losses),
		}
	}
	attackerEnd := end()
	attackerEnd.Rewards = rewards
	m.push([]int64{battle.AttackerRoleID}, attackerEnd)
	if battle.DefenderRoleID > 0 && battle.DefenderRoleID != battle.AttackerRoleID {
		m.push([]int64{battle.DefenderRoleID}, end())
	}
	m.pushBattleSnapshotLocked(battle)
	m.removeBattleLocked(battle)
}

func (m *Manager) battleRewards(tileID int64, winner int32) []*pb.TaskReward {
	if winner != 1 {
		return nil
	}
	obj, ok := genObjectAt(m.gen, tileID)
	if !ok || len(obj.BattleRewards) == 0 {
		return nil
	}
	out := make([]*pb.TaskReward, 0, len(obj.BattleRewards))
	for _, r := range obj.BattleRewards {
		var typ pb.TaskRewardType
		switch r.Type {
		case "item":
			typ = pb.TaskRewardType_TASK_REWARD_TYPE_ITEM
		case "currency":
			typ = pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY
		default:
			continue
		}
		if r.ID <= 0 || r.Count <= 0 {
			continue
		}
		out = append(out, &pb.TaskReward{Type: typ, Id: r.ID, Count: r.Count})
	}
	return out
}

func (m *Manager) lookupFightingMarchLocked(battleID int64) *model.March {
	for _, march := range m.marches {
		if march.BattleID == battleID && march.State == model.MarchFighting {
			return march
		}
	}
	return nil
}

func battleSideResult(m *Manager, side []model.BattleUnit) ([]model.UnitStack, []model.UnitStack) {
	var survivors, losses []model.UnitStack
	for _, u := range side {
		tpl := m.units[u.UnitID]
		if tpl == nil || tpl.Hp <= 0 {
			continue
		}
		initial := u.MaxHP / tpl.Hp
		if u.Count > 0 {
			survivors = append(survivors, model.UnitStack{UnitID: u.UnitID, Count: u.Count, HP: u.HP, Morale: u.Morale})
		}
		if initial > u.Count {
			losses = append(losses, model.UnitStack{UnitID: u.UnitID, Count: initial - u.Count})
		}
	}
	sort.Slice(survivors, func(i, j int) bool { return survivors[i].UnitID < survivors[j].UnitID })
	sort.Slice(losses, func(i, j int) bool { return losses[i].UnitID < losses[j].UnitID })
	return survivors, losses
}

func battleWinner(b *model.Battle) int32 {
	a := sideAlive(b.Attacker)
	d := sideAlive(b.Defender)
	switch {
	case a == 0 && d == 0:
		return 0
	case a == 0:
		return 2
	case d == 0:
		return 1
	}
	var ah, dh int64
	for _, u := range b.Attacker {
		ah += u.HP
	}
	for _, u := range b.Defender {
		dh += u.HP
	}
	if ah > dh {
		return 1
	}
	if dh > ah {
		return 2
	}
	return 0
}

// sideRetreated 判断整侧是否已到撤退生效 tick。
func sideRetreated(side []model.BattleUnit, tick int32) bool {
	if len(side) == 0 {
		return false
	}
	for _, u := range side {
		if u.Count > 0 && (!u.Retreating || u.RetreatAtTick > tick) {
			return false
		}
	}
	return true
}

func sideAlive(side []model.BattleUnit) int64 {
	var n int64
	for _, u := range side {
		n += u.Count
	}
	return n
}

func findUnit(b *model.Battle, id int64) *model.BattleUnit {
	for i := range b.Attacker {
		if b.Attacker[i].BattleUnitID == id {
			return &b.Attacker[i]
		}
	}
	for i := range b.Defender {
		if b.Defender[i].BattleUnitID == id {
			return &b.Defender[i]
		}
	}
	return nil
}

func firstAlive(side []model.BattleUnit) *model.BattleUnit {
	return selectTarget(side)
}

// selectTarget 优先前排、再按列坐标选择目标，保证战斗结算可复现。
func selectTarget(side []model.BattleUnit) *model.BattleUnit {
	var best *model.BattleUnit
	for i := range side {
		u := &side[i]
		if u.Count <= 0 || u.Retreating {
			continue
		}
		if best == nil || u.Row < best.Row || (u.Row == best.Row && u.Col < best.Col) {
			best = u
		}
	}
	return best
}

// unitDistance 以排数差计算服务端距离；1 表示同排/贴身。
func unitDistance(a, b *model.BattleUnit) int32 {
	d := a.Row - b.Row
	if d < 0 {
		d = -d
	}
	return d + 1
}

func containsInt64(list []int64, v int64) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func battleReport(winner int32) string {
	switch winner {
	case 1:
		return "attacker wins"
	case 2:
		return "defender wins"
	default:
		return "draw"
	}
}

func marchIDOf(march *model.March) int64 {
	if march == nil {
		return 0
	}
	return march.MarchID
}

// Battles 返回参与中的战斗快照。
func (m *Manager) Battles(roleID int64) []*pb.BattleInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*pb.BattleInfo, 0)
	for _, b := range m.battles {
		if roleID == b.AttackerRoleID || roleID == b.DefenderRoleID {
			out = append(out, m.battlePB(b))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].BattleId < out[j].BattleId })
	return out
}

// BattleSnapshot 返回单场战斗的完整快照。
func (m *Manager) BattleSnapshot(roleID, battleID int64) (*pb.BattleSnapshotNotify, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.battles[battleID]
	if b == nil {
		return nil, ErrBattleNotFound
	}
	if roleID != b.AttackerRoleID && roleID != b.DefenderRoleID {
		if _, ok := m.views[battleID][roleID]; !ok {
			return nil, ErrBattleNotYours
		}
	}
	return m.battleSnapshotPB(b), nil
}

func (m *Manager) battlePB(b *model.Battle) *pb.BattleInfo {
	return &pb.BattleInfo{
		BattleId: b.BattleID, WorldId: b.WorldID, TileId: b.TileID, State: pb.BattleState(b.State),
		ServerTick: b.ServerTick, StartAtMs: b.StartAtMS, MaxEndAtMs: b.MaxEndAtMS,
		AttackerRoleId: b.AttackerRoleID, DefenderRoleId: b.DefenderRoleID, DefenderGuildId: b.DefenderGuildID,
		Version: b.Version,
	}
}

func (m *Manager) battleSnapshotPB(b *model.Battle) *pb.BattleSnapshotNotify {
	units := make([]*pb.BattleUnitInfo, 0, len(b.Attacker)+len(b.Defender))
	appendUnits := func(side []model.BattleUnit) {
		for _, u := range side {
			cooldowns := make([]*pb.BattleCooldown, 0, len(u.Cooldowns))
			for skillID, cd := range u.Cooldowns {
				cooldowns = append(cooldowns, &pb.BattleCooldown{SkillId: skillID, RemainingTicks: cd})
			}
			statuses := make([]*pb.BattleStatus, 0, len(u.Statuses))
			for _, s := range u.Statuses {
				statuses = append(statuses, &pb.BattleStatus{Kind: s.Kind, Value: s.Value, UntilTick: s.UntilTick, SourceId: s.SourceID})
			}
			units = append(units, &pb.BattleUnitInfo{
				BattleUnitId: u.BattleUnitID, RoleId: u.RoleID, Side: int32(u.Side), UnitId: u.UnitID,
				Count: u.Count, Hp: u.HP, MaxHp: u.MaxHP, Morale: u.Morale, Energy: u.Energy,
				Row: u.Row, Col: u.Col, Retreating: u.Retreating, NextAttackTick: u.NextAttackTick,
				Cooldowns: cooldowns, Statuses: statuses,
			})
		}
	}
	appendUnits(b.Attacker)
	appendUnits(b.Defender)
	events := make([]*pb.BattleEvent, 0, len(b.Events))
	for _, e := range b.Events {
		events = append(events, &pb.BattleEvent{ServerTick: e.ServerTick, Kind: e.Kind, CasterId: e.CasterID, TargetId: e.TargetID, SkillId: e.SkillID, Value: e.Value, Reason: e.Reason})
	}
	castResults := make([]*pb.BattleCastResult, 0, len(b.CastResults))
	for _, r := range b.CastResults {
		castResults = append(castResults, &pb.BattleCastResult{
			BattleId: b.BattleID, ServerTick: r.ServerTick, RoleId: r.RoleID,
			CasterId: r.CasterID, SkillId: r.SkillID, TargetId: r.TargetID,
			ClientSeq: r.ClientSeq, Code: r.Code, Reason: r.Reason,
		})
	}
	return &pb.BattleSnapshotNotify{
		Battle: m.battlePB(b), ServerTimeMs: time.Now().UnixMilli(),
		Units: units, Events: events, CastResults: castResults, Version: b.Version,
	}
}

func (m *Manager) pushBattleSnapshot(b *model.Battle) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pushBattleSnapshotLocked(b)
}

func (m *Manager) pushBattleSnapshotLocked(b *model.Battle) {
	roles := []int64{b.AttackerRoleID}
	if b.DefenderRoleID > 0 && b.DefenderRoleID != b.AttackerRoleID {
		roles = append(roles, b.DefenderRoleID)
	}
	for roleID := range m.views[b.BattleID] {
		roles = append(roles, roleID)
	}
	m.push(roles, m.battleSnapshotPB(b))
}

// saveCheckpointLocked 按配置间隔持久化关键帧，供回放与崩溃恢复。
func (m *Manager) saveCheckpointLocked(ctx context.Context, b *model.Battle, now int64) {
	if !m.opts.Battle.ReplayEnabled || b == nil {
		return
	}
	if b.State == model.BattleRunning {
		if b.LastCheckpointTick == b.ServerTick {
			return
		}
		ticks := m.opts.CheckpointTicks
		if ticks <= 0 {
			ticks = m.opts.Battle.KeyframeTicks
		}
		if ticks <= 0 {
			ticks = 50
		}
		tickDue := b.ServerTick%ticks == 0
		intervalDue := m.opts.CheckpointInterval > 0 &&
			(b.LastCheckpointMS == 0 || now-b.LastCheckpointMS >= m.opts.CheckpointInterval.Milliseconds())
		if !tickDue && !intervalDue {
			return
		}
	}
	snapshot, err := m.battleSnapshotPB(b).Marshal()
	if err != nil {
		log.Warnf("marshal replay snapshot battle=%d tick=%d: %v", b.BattleID, b.ServerTick, err)
		return
	}
	frame := &model.BattleReplayFrame{
		BattleID: b.BattleID, Tick: b.ServerTick, Snapshot: snapshot, CreatedAtMS: now,
		ExpireAt: time.Now().Add(m.opts.ReplayRetention),
	}
	if m.persist != nil {
		m.persist.markFrame(frame)
	} else if err := m.repo.SaveBattleReplayFrame(ctx, frame); err != nil {
		log.Warnf("save replay frame battle=%d tick=%d: %v", b.BattleID, b.ServerTick, err)
		return
	}
	b.LastCheckpointTick = b.ServerTick
	b.LastCheckpointMS = now
}

func (m *Manager) saveBattleNow(ctx context.Context, battle *model.Battle) {
	if battle == nil {
		return
	}
	if m.persist != nil {
		if err := m.persist.flushBattle(ctx, battle); err != nil {
			log.Warnf("save battle=%d: %v", battle.BattleID, err)
		}
		return
	}
	if err := m.repo.SaveBattle(ctx, battle); err != nil {
		log.Warnf("save battle=%d: %v", battle.BattleID, err)
	}
}

// BattleReplay 返回按 tick 排序的关键帧与指令日志；允许任意已登录角色只读查看。
func (m *Manager) BattleReplay(ctx context.Context, roleID, battleID int64, fromTick, limit int32) (*pb.BattleReplayAck, error) {
	b := m.battleByID(battleID)
	if b == nil {
		stored, ok, err := m.repo.GetBattle(ctx, m.opts.WorldID, battleID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrBattleNotFound
		}
		b = stored
	}
	if roleID != b.AttackerRoleID && roleID != b.DefenderRoleID {
		return nil, ErrBattleNotYours
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	frames, err := m.repo.LoadBattleReplayFrames(ctx, battleID, fromTick, limit)
	if err != nil {
		return nil, err
	}
	commands, err := m.repo.LoadBattleCommands(ctx, battleID)
	if err != nil {
		return nil, err
	}
	byTick := make(map[int32][]*pb.BattleCommandLog)
	for _, cmd := range commands {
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
	return &pb.BattleReplayAck{Code: 0, Battle: m.battlePB(b), Frames: out}, nil
}

// BattleSnapshotByID 返回管理/观战用快照；进行中战斗从内存读取。
func (m *Manager) BattleSnapshotByID(roleID, battleID int64) (*pb.BattleSnapshotNotify, error) {
	return m.BattleSnapshot(roleID, battleID)
}

// SpectateBattle 订阅/取消订阅进行中战斗的只读快照。
func (m *Manager) SpectateBattle(roleID, battleID int64, stop bool) error {
	if roleID <= 0 {
		return ErrBattleNotYours
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.battles[battleID]
	if b == nil || b.State != model.BattleRunning {
		return ErrBattleNotFound
	}
	if stop {
		if set := m.views[battleID]; set != nil {
			delete(set, roleID)
			if len(set) == 0 {
				delete(m.views, battleID)
			}
		}
		return nil
	}
	if m.views[battleID] == nil {
		m.views[battleID] = make(map[int64]struct{})
	}
	m.views[battleID][roleID] = struct{}{}
	return nil
}

func (m *Manager) battleByID(battleID int64) *model.Battle {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.battles[battleID]
}

// sumStacks 汇总部队数量，用于战报击杀数。
func sumStacks(stacks []model.UnitStack) int64 {
	var total int64
	for _, s := range stacks {
		total += s.Count
	}
	return total
}

func unitName(u *worldpb.Unit) string {
	if u == nil {
		return ""
	}
	return u.Name
}
