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
	battle := &model.Battle{
		BattleID:        battleID,
		WorldID:         m.opts.WorldID,
		TileID:          tile.TileID,
		State:           model.BattleRunning,
		Seed:            now ^ battleID,
		ServerTick:      1,
		StartAtMS:       now,
		NextTickAtMS:    now + m.opts.Battle.TickMs,
		MaxEndAtMS:      now + m.opts.Battle.MaxDuration.Milliseconds(),
		AttackerRoleID:  march.RoleID,
		DefenderRoleID:  tile.GarrisonRoleID,
		DefenderGuildID: tile.GarrisonGuildID,
		Attacker:        m.battleUnits(march.RoleID, model.SideAttacker, march.Units, now),
		Defender:        m.battleUnits(tile.GarrisonRoleID, model.SideDefender, tile.Garrison, now),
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
	if err := m.repo.SaveBattle(ctx, battle); err != nil {
		log.Warnf("save battle=%d: %v", battle.BattleID, err)
	}
	m.push([]int64{battle.AttackerRoleID}, &pb.MarchUpdateNotify{March: m.marchPB(march)})
	m.pushBattleSnapshot(battle)
	return nil
}

func (m *Manager) battleUnits(roleID int64, side model.BattleSide, stack []model.UnitStack, now int64) []model.BattleUnit {
	out := make([]model.BattleUnit, 0, len(stack))
	var id int64
	for _, s := range stack {
		id++
		tpl := m.units[s.UnitID]
		if tpl == nil || s.Count <= 0 {
			continue
		}
		hp := s.HP
		if hp <= 0 {
			hp = s.Count * tpl.Hp
		}
		out = append(out, model.BattleUnit{
			BattleUnitID:   id,
			RoleID:         roleID,
			Side:           side,
			UnitID:         s.UnitID,
			Count:          s.Count,
			HP:             hp,
			MaxHP:          s.Count * tpl.Hp,
			Morale:         s.Morale,
			NextAttackTick: 1,
			Cooldowns:      map[int64]int32{},
		})
	}
	return out
}

// CastBattle 把玩家技能指令加入下一 tick 队列。
func (m *Manager) CastBattle(roleID, battleID, casterID, skillID, targetID, clientSeq int64) (int32, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	battle := m.battles[battleID]
	if battle == nil {
		return 0, ErrBattleNotFound
	}
	if battle.State != model.BattleRunning {
		return 0, ErrBattleClosed
	}
	if roleID != battle.AttackerRoleID && roleID != battle.DefenderRoleID {
		return 0, ErrBattleNotYours
	}
	side := battle.Attacker
	if roleID == battle.DefenderRoleID {
		side = battle.Defender
	}
	found := false
	for i := range side {
		if side[i].BattleUnitID == casterID && side[i].Count > 0 {
			found = true
			break
		}
	}
	if !found {
		return 0, fmt.Errorf("caster not alive")
	}
	if len(m.casts[battleID]) >= 32 {
		return 0, fmt.Errorf("cast queue full")
	}
	m.casts[battleID] = append(m.casts[battleID], pendingCast{casterID: casterID, skillID: skillID, targetID: targetID, clientSeq: clientSeq})
	return battle.ServerTick, nil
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
	for i := range side {
		side[i].Retreating = true
	}
	winner := int32(2)
	if roleID == battle.DefenderRoleID {
		winner = 1
	}
	m.finishBattleLocked(ctx, battle, side, winner, time.Now().UnixMilli())
	m.mu.Unlock()
	return nil
}

func (m *Manager) tickBattles(ctx context.Context, now int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, battle := range m.battles {
		if battle.State != model.BattleRunning {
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
	battle.ServerTick++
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
	if sideAlive(battle.Attacker) == 0 || sideAlive(battle.Defender) == 0 {
		m.finishBattleLocked(ctx, battle, nil, battleWinner(battle), now)
		return
	}
	if err := m.repo.SaveBattle(ctx, battle); err != nil {
		log.Warnf("save battle=%d tick=%d: %v", battle.BattleID, battle.ServerTick, err)
	}
	m.pushBattleSnapshot(battle)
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
		battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 4, CasterID: cast.casterID, SkillID: cast.skillID, Reason: "caster dead"})
		return
	}
	skill := m.skills[cast.skillID]
	if skill == nil {
		battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 4, CasterID: cast.casterID, SkillID: cast.skillID, Reason: "unknown skill"})
		return
	}
	tpl := m.units[caster.UnitID]
	if tpl == nil || !containsInt64(tpl.SkillIds, skill.Id) {
		battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 4, CasterID: cast.casterID, SkillID: cast.skillID, Reason: "skill not available"})
		return
	}
	if caster.Cooldowns[skill.Id] > 0 || caster.Energy < skill.EnergyCost {
		battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 4, CasterID: cast.casterID, SkillID: cast.skillID, Reason: "not ready"})
		return
	}
	target := findUnit(battle, cast.targetID)
	if target == nil {
		battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 4, CasterID: cast.casterID, SkillID: cast.skillID, Reason: "target missing"})
		return
	}
	value := skill.EffectValue * max64(1, caster.Count)
	switch skill.EffectType {
	case "damage":
		if target.Side == caster.Side {
			battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 4, CasterID: cast.casterID, SkillID: cast.skillID, Reason: "invalid target"})
			return
		}
		m.damageUnit(battle, caster, target, value, skill.Id)
	case "heal":
		if target.Side != caster.Side {
			battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 4, CasterID: cast.casterID, SkillID: cast.skillID, Reason: "invalid target"})
			return
		}
		target.HP += value
		if target.HP > target.MaxHP {
			target.HP = target.MaxHP
		}
		m.recount(target)
		battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 2, CasterID: cast.casterID, TargetID: cast.targetID, SkillID: skill.Id, Value: value})
	default:
		battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 4, CasterID: cast.casterID, SkillID: cast.skillID, Reason: "unsupported effect"})
		return
	}
	caster.Energy -= skill.EnergyCost
	if caster.Cooldowns == nil {
		caster.Cooldowns = map[int64]int32{}
	}
	caster.Cooldowns[skill.Id] = skill.CooldownTicks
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
	target := firstAlive(enemies)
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
	battle.State = model.BattleFinished
	battle.Winner = winner
	battle.Version++
	m.removeBattleLocked(battle)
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
	if err := m.repo.SaveBattle(ctx, battle); err != nil {
		log.Warnf("save finished battle=%d: %v", battle.BattleID, err)
	}
	seq := int64(0)
	if march != nil {
		seq = march.ClientSeq
	}
	ev := m.newEvent(battle.AttackerRoleID, pb.WorldEventType_WORLD_EVENT_BATTLE, marchIDOf(march), battle.BattleID, battle.TileID, seq, "")
	if ev != nil {
		ev.Battle = &pb.WorldBattleResult{Winner: winner, Survivors: m.pbUnits(survivors), Losses: m.pbUnits(losses), Report: battleReport(winner)}
		m.dispatchEvent(ev)
	}
	if march != nil {
		if winner == 1 && tile != nil && march.Purpose == model.MarchPurposeCollect && tile.Structure == uint8(model.StructureResource) {
			march.Units = survivors
			m.occupyTile(ctx, march, tile, now)
			m.startCollect(ctx, march, tile, now)
		} else {
			m.startReturn(ctx, march, survivors, now)
		}
	}
	m.push([]int64{battle.AttackerRoleID}, &pb.BattleEndNotify{BattleId: battle.BattleID, Winner: winner, Survivors: m.pbUnits(survivors), Losses: m.pbUnits(losses), Report: battleReport(winner)})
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
	for i := range side {
		if side[i].Count > 0 {
			return &side[i]
		}
	}
	return nil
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
		return nil, ErrBattleNotYours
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
			units = append(units, &pb.BattleUnitInfo{
				BattleUnitId: u.BattleUnitID, RoleId: u.RoleID, Side: int32(u.Side), UnitId: u.UnitID,
				Count: u.Count, Hp: u.HP, MaxHp: u.MaxHP, Morale: u.Morale, Energy: u.Energy,
			})
		}
	}
	appendUnits(b.Attacker)
	appendUnits(b.Defender)
	events := make([]*pb.BattleEvent, 0, len(b.Events))
	for _, e := range b.Events {
		events = append(events, &pb.BattleEvent{ServerTick: e.ServerTick, Kind: e.Kind, CasterId: e.CasterID, TargetId: e.TargetID, SkillId: e.SkillID, Value: e.Value, Reason: e.Reason})
	}
	return &pb.BattleSnapshotNotify{Battle: m.battlePB(b), ServerTimeMs: time.Now().UnixMilli(), Units: units, Events: events, Version: b.Version}
}

func (m *Manager) pushBattleSnapshot(b *model.Battle) {
	roles := []int64{b.AttackerRoleID}
	if b.DefenderRoleID > 0 && b.DefenderRoleID != b.AttackerRoleID {
		roles = append(roles, b.DefenderRoleID)
	}
	m.push(roles, m.battleSnapshotPB(b))
}

func unitName(u *worldpb.Unit) string {
	if u == nil {
		return ""
	}
	return u.Name
}
