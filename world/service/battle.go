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

func (m *Manager) addBattleParticipantLocked(battle *model.Battle, p model.BattleParticipant) {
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

func (m *Manager) startBattle(ctx context.Context, march *model.March, tile *model.Tile, now int64) error {
	m.ensureTileGarrison(tile)
	if len(tile.Garrisons) == 0 {
		return fmt.Errorf("no defender")
	}
	normalizeMarch(march)
	battleID, err := m.repo.NextID(ctx, m.opts.WorldID, "battle")
	if err != nil {
		return fmt.Errorf("allocate battle id: %w", err)
	}
	battle := &model.Battle{
		BattleID: battleID, WorldID: m.opts.WorldID, TileID: tile.TileID,
		MapVersion: m.opts.MapVersion, ConfigVersion: m.opts.WorldConfigVersion,
		State: model.BattleRunning, Seed: now ^ battleID, ServerTick: 1,
		StartAtMS: now, NextTickAtMS: now + m.opts.Battle.TickMs,
		MaxEndAtMS:     now + m.opts.Battle.MaxDuration.Milliseconds(),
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
		m.addBattleParticipantLocked(battle, participant)
		battle.Attacker = append(battle.Attacker, m.battleUnits(member.RoleID, model.SideAttacker, member.Units, now, &nextUnitID)...)
	}
	// 守军按独立账本项生成参与者，保留 NPC 与多个玩家守军。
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
		m.addBattleParticipantLocked(battle, participant)
		battle.Defender = append(battle.Defender, m.battleUnits(roleID, model.SideDefender, g.Units, now, &nextUnitID)...)
	}
	if len(battle.Attacker) == 0 || len(battle.Defender) == 0 {
		return fmt.Errorf("empty battle side")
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
	m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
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
	sideKind, ok := battleSideForRole(battle, roleID)
	if !ok {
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
	if sideKind == model.SideDefender {
		side = battle.Defender
	}
	caster := findSideUnit(side, casterID)
	if caster == nil || caster.Count <= 0 || caster.RoleID != roleID {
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

// battleSideForRole 返回角色可指挥的阵营；旧战斗无 Participants 时回退首领字段。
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

func battleRoles(b *model.Battle) []int64 {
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
	sideKind, ok := battleSideForRole(battle, roleID)
	if !ok {
		m.mu.Unlock()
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
		m.mu.Unlock()
		return ErrBattleNotYours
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
	beforeCount := target.Count
	beforeHP := target.HP
	target.HP -= damage
	if target.HP < 0 {
		target.HP = 0
	}
	m.recount(target)
	applied := beforeHP - target.HP
	if applied > 0 {
		battleAddContribution(battle, caster.Side, caster.RoleID, applied, 0)
	}
	killed := beforeCount - target.Count
	if killed > 0 {
		battleAddContribution(battle, caster.Side, caster.RoleID, 0, killed)
	}
	battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 1, CasterID: caster.BattleUnitID, TargetID: target.BattleUnitID, SkillID: skillID, Value: damage})
	if beforeCount > 0 && target.Count == 0 {
		battle.Events = append(battle.Events, model.BattleEvent{ServerTick: battle.ServerTick, Kind: 3, CasterID: caster.BattleUnitID, TargetID: target.BattleUnitID, Value: beforeCount})
	}
}

func battleAddContribution(battle *model.Battle, side model.BattleSide, roleID, damage, kills int64) {
	if battle == nil {
		return
	}
	for i := range battle.Participants {
		p := &battle.Participants[i]
		if p.Side == side && p.RoleID == roleID {
			p.Contribution += damage
			p.Kills += kills
			return
		}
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

// battleParticipantsFor 补齐旧战斗参与者，按阵营+RoleID 归组，保证多角色权限和结算一致。
func battleParticipantsFor(b *model.Battle) []model.BattleParticipant {
	if b == nil {
		return nil
	}
	if len(b.Participants) > 0 {
		return b.Participants
	}
	seen := map[string]bool{}
	var out []model.BattleParticipant
	add := func(side model.BattleSide, roleID int64, units []model.BattleUnit) {
		if roleID == 0 {
			for _, u := range units {
				if u.Side == side && u.RoleID == 0 && !seen[fmt.Sprintf("%d:0", side)] {
					seen[fmt.Sprintf("%d:0", side)] = true
					out = append(out, model.BattleParticipant{RoleID: 0, Side: side, NPC: true})
				}
			}
			return
		}
		key := fmt.Sprintf("%d:%d", side, roleID)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, model.BattleParticipant{RoleID: roleID, Side: side})
	}
	add(model.SideAttacker, b.AttackerRoleID, b.Attacker)
	add(model.SideDefender, b.DefenderRoleID, b.Defender)
	for _, u := range b.Attacker {
		add(model.SideAttacker, u.RoleID, b.Attacker)
	}
	for _, u := range b.Defender {
		add(model.SideDefender, u.RoleID, b.Defender)
	}
	return out
}

func battleParticipantResult(m *Manager, b *model.Battle, p model.BattleParticipant) model.BattleParticipantResult {
	side := b.Attacker
	if p.Side == model.SideDefender {
		side = b.Defender
	}
	var units []model.BattleUnit
	for _, u := range side {
		if u.RoleID == p.RoleID {
			units = append(units, u)
		}
	}
	survivors, losses := battleSideResult(m, units)
	return model.BattleParticipantResult{
		RoleID: p.RoleID, Side: p.Side, NPC: p.NPC, Survivors: survivors, Losses: losses,
		Kills: p.Kills, Contribution: p.Contribution, OriginTileID: p.OriginTileID,
		SourceMarchID: p.SourceMarchID, LockID: p.LockID,
	}
}

func battleParticipantResults(m *Manager, b *model.Battle) []model.BattleParticipantResult {
	participants := battleParticipantsFor(b)
	out := make([]model.BattleParticipantResult, 0, len(participants))
	for _, p := range participants {
		res := battleParticipantResult(m, b, p)
		for i := range b.Participants {
			if b.Participants[i].RoleID == p.RoleID && b.Participants[i].Side == p.Side {
				res.Kills = b.Participants[i].Kills
				res.Contribution = b.Participants[i].Contribution
				break
			}
		}
		out = append(out, res)
	}
	return out
}

func participantResult(results []model.BattleParticipantResult, side model.BattleSide, roleID int64) (model.BattleParticipantResult, bool) {
	for _, r := range results {
		if r.Side == side && r.RoleID == roleID {
			return r, true
		}
	}
	return model.BattleParticipantResult{}, false
}

func sideResultTotals(results []model.BattleParticipantResult, side model.BattleSide) (survivors, losses []model.UnitStack, kills int64) {
	for _, r := range results {
		if r.Side != side {
			continue
		}
		survivors = model.MergeUnitStacks(survivors, r.Survivors)
		losses = model.MergeUnitStacks(losses, r.Losses)
		kills += r.Kills
	}
	return
}

// rebuildDefenderGarrison 用防守方各参与者的存活部队重建驻军账本；NPC 保留 NPC 标记。
func rebuildDefenderGarrison(battle *model.Battle, results []model.BattleParticipantResult, now int64) []model.GarrisonEntry {
	var out []model.GarrisonEntry
	for _, r := range results {
		if r.Side != model.SideDefender || len(r.Survivors) == 0 {
			continue
		}
		out = append(out, model.GarrisonEntry{
			RoleID: r.RoleID, GuildID: participantGuild(battle, model.SideDefender, r.RoleID),
			SourceMarchID: r.SourceMarchID, LockID: r.LockID, NPC: r.NPC,
			Units: model.CloneUnits(r.Survivors), JoinedAtMS: now, Contribution: r.Contribution,
		})
	}
	return out
}

func participantGuild(b *model.Battle, side model.BattleSide, roleID int64) int64 {
	for _, p := range b.Participants {
		if p.Side == side && p.RoleID == roleID {
			return p.GuildID
		}
	}
	if side == model.SideAttacker {
		return b.AttackerGuildID
	}
	return b.DefenderGuildID
}

// splitBattleRewards 按贡献比例拆分奖励；单人时直接返回完整奖励，保证物品总数不丢失。
func splitBattleRewards(rewards []*pb.TaskReward, contributions map[int64]int64, roles []int64) map[int64][]*pb.TaskReward {
	out := map[int64][]*pb.TaskReward{}
	if len(rewards) == 0 || len(roles) == 0 {
		return out
	}
	if len(roles) == 1 {
		out[roles[0]] = rewards
		return out
	}
	var total int64
	for _, roleID := range roles {
		total += contributions[roleID]
	}
	if total <= 0 {
		total = int64(len(roles))
		for _, roleID := range roles {
			contributions[roleID] = 1
		}
	}
	for _, r := range rewards {
		if r == nil || r.Count <= 0 {
			continue
		}
		left := r.Count
		for i, roleID := range roles {
			share := r.Count * contributions[roleID] / total
			if i == len(roles)-1 {
				share = left
			}
			if share > left {
				share = left
			}
			left -= share
			if share > 0 {
				out[roleID] = append(out[roleID], &pb.TaskReward{Type: r.Type, Id: r.Id, Count: share})
			}
		}
	}
	return out
}

func (m *Manager) finishBattleLocked(ctx context.Context, battle *model.Battle, _ []model.BattleUnit, winner int32, now int64) {
	if battle.State != model.BattleRunning {
		return
	}
	results := battleParticipantResults(m, battle)
	rewardsAll := m.battleRewards(battle.TileID, winner)
	battle.State = model.BattleFinished
	battle.Winner = winner
	battle.Version++
	// 战斗结算后需进入 Intent/Rally 处理器（可能再次获取 Manager 锁），
	// 因此先完成受锁保护的战斗与地块状态变更，再解锁执行事件与副作用。
	tile := m.store.Tile(battle.TileID)
	if tile != nil {
		m.ensureTileGarrison(tile)
		tile.BattleID = 0
		tile.Version++
		tile.UpdatedAtMS = now
		switch winner {
		case 2:
			tile.Garrisons = rebuildDefenderGarrison(battle, results, now)
			if len(tile.Garrisons) > 0 {
				tile.StateFlags |= 1
			}
			tile.NormalizeGarrison()
		case 1:
			tile.Garrisons = rebuildDefenderGarrison(battle, results, now)
			if len(tile.Garrisons) > 0 {
				tile.StateFlags |= 1
			}
			if tile.ResourceStockMax > 0 {
				tile.ResourceStock = m.resourceStockAt(tile, now)
				tile.ResourceStockAtMS = now
			}
			tile.NormalizeGarrison()
		default:
			// 平局保留原驻军，不按战损清空或改写。
		}
		m.saveTile(ctx, tile)
		m.markChunkDirty(tile.ChunkID)
	}
	m.saveBattleNow(ctx, battle)
	m.saveCheckpointLocked(ctx, battle, now)

	attackerKills, defenderKills := int64(0), int64(0)
	for _, r := range results {
		if r.Side == model.SideAttacker {
			attackerKills += r.Kills
		} else {
			defenderKills += r.Kills
		}
	}
	march := m.lookupFightingMarchLocked(battle.BattleID)
	rallyID := int64(0)
	if march != nil {
		rallyID = march.RallyID
	}
	// 计算完结算所需数据后释放锁，随后通过 Intent/事件接口继续执行（这些接口自行加锁）。
	m.removeBattleLocked(battle)
	m.pushBattleSnapshotLocked(battle)
	m.mu.Unlock()
	attackerRoles := make([]int64, 0)
	contrib := map[int64]int64{}
	for _, p := range battleParticipantsFor(battle) {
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
	// 1) 逐角色 BATTLE 事件：每个参战角色独立结算击杀与贡献奖励。
	for _, p := range battleParticipantsFor(battle) {
		if p.NPC || p.RoleID <= 0 {
			continue
		}
		res, _ := participantResult(results, p.Side, p.RoleID)
		seq := p.ClientSeq
		if march != nil && p.Side == model.SideAttacker {
			if idx := marchMemberIndex(march, p.RoleID); idx >= 0 {
				seq = march.Members[idx].ClientSeq
			}
		}
		ev := m.newEvent(p.RoleID, pb.WorldEventType_WORLD_EVENT_BATTLE, battle.AttackerMarchID, battle.BattleID, battle.TileID, seq, "")
		if ev == nil {
			continue
		}
		ev.LockId = p.LockID
		if p.LockID == "" && p.Side == model.SideAttacker && march != nil {
			if idx := marchMemberIndex(march, p.RoleID); idx >= 0 {
				ev.LockId = march.Members[idx].LockID
			}
		}
		ev.RallyId = rallyID
		ev.ParticipantId = p.RoleID
		ev.SettlementKey = fmt.Sprintf("battle:%d:role:%d", battle.BattleID, p.RoleID)
		evFields := &pb.WorldBattleResult{
			Winner: winner, Survivors: m.pbUnits(res.Survivors), Losses: m.pbUnits(res.Losses),
			AttackerKills: attackerKills, DefenderKills: defenderKills,
			Report: battleReport(winner), RoleKills: res.Kills,
		}
		if p.Side == model.SideAttacker {
			evFields.Rewards = rewardsByRole[p.RoleID]
		}
		ev.Battle = evFields
		m.dispatchEvent(ev)
	}

	// 2) 防守方增援 March（仍持锁）在战后转成驻军或返程，避免锁悬空。
	for _, r := range results {
		if r.Side != model.SideDefender || r.NPC || r.RoleID <= 0 || r.SourceMarchID == 0 || r.LockID == "" {
			continue
		}
		dm := m.lookupMarchByID(r.SourceMarchID)
		if dm == nil || dm.State != model.MarchReinforcing || dm.BattleID != battle.BattleID {
			continue
		}
		normalizeMarch(dm)
		if winner == 2 {
			m.finishReinforce(ctx, dm, map[int64][]model.UnitStack{r.RoleID: r.Survivors}, now)
		} else {
			for _, member := range dm.Members {
				units := member.Units
				if member.RoleID == r.RoleID {
					units = r.Survivors
				}
				m.emitMemberReturn(dm, member, units, nil, battleReport(winner))
			}
			dm.State = model.MarchDone
			dm.UpdatedAtMS = now
			dm.Version++
			if err := m.repo.SaveMarch(ctx, dm); err != nil {
				log.Warnf("save defeated reinforce march=%d: %v", dm.MarchID, err)
			}
			m.mu.Lock()
			m.removeMarchLocked(dm)
			m.mu.Unlock()
			m.push(marchRoles(dm), &pb.MarchUpdateNotify{March: m.marchPB(dm)})
		}
	}

	// 3) 进攻 March 交给 Intent 处理器决定占领/采集/返程。
	if march != nil {
		march.BattleID = 0
		march.UpdatedAtMS = now
		march.Version++
		handler := m.intentHandler(marchIntentOf(march))
		handler.OnBattleEnd(ctx, m, march, tile, winner, survivorsByRole, now)
	}

	as, al, _ := sideResultTotals(results, model.SideAttacker)
	ds, dl, _ := sideResultTotals(results, model.SideDefender)
	winnerRoleID := int64(0)
	if winner == 1 {
		winnerRoleID = battle.AttackerRoleID
	} else if winner == 2 {
		winnerRoleID = battle.DefenderRoleID
	}
	end := &pb.BattleEndNotify{
		BattleId: battle.BattleID, Winner: winner, Survivors: m.pbUnits(as), Losses: m.pbUnits(al),
		Report: battleReport(winner), TileId: battle.TileID, WinnerRoleId: winnerRoleID,
		DefenderSurvivors: m.pbUnits(ds), DefenderLosses: m.pbUnits(dl),
		AttackerKills: attackerKills, DefenderKills: defenderKills,
		Rewards: rewardsAll,
	}
	m.push(battleRoles(battle), end)
	m.mu.Lock()
}

func (m *Manager) lookupMarchByID(marchID int64) *model.March {
	if marchID == 0 {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.marches[marchID]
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
		if battleHasRole(b, roleID) {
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
	if !battleHasRole(b, roleID) {
		if _, ok := m.views[battleID][roleID]; !ok {
			return nil, ErrBattleNotYours
		}
	}
	return m.battleSnapshotPB(b), nil
}

func (m *Manager) battlePB(b *model.Battle) *pb.BattleInfo {
	// 参与者快照按阵营/角色拆出存活与损失，供多成员战斗前端分别展示。
	participants := make([]*pb.BattleParticipantInfo, 0, len(b.Participants))
	for _, p := range battleParticipantsFor(b) {
		res := battleParticipantResult(m, b, p)
		participants = append(participants, &pb.BattleParticipantInfo{
			RoleId: p.RoleID, GuildId: p.GuildID, Side: int32(p.Side),
			Survivors: m.pbUnits(res.Survivors), Losses: m.pbUnits(res.Losses),
			Kills: p.Kills, Contribution: p.Contribution, Npc: p.NPC,
		})
	}
	return &pb.BattleInfo{
		BattleId: b.BattleID, WorldId: b.WorldID, TileId: b.TileID, State: pb.BattleState(b.State),
		ServerTick: b.ServerTick, StartAtMs: b.StartAtMS, MaxEndAtMs: b.MaxEndAtMS,
		AttackerRoleId: b.AttackerRoleID, DefenderRoleId: b.DefenderRoleID, DefenderGuildId: b.DefenderGuildID,
		Version: b.Version, Participants: participants,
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
	roles := battleRoles(b)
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
