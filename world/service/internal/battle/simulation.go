package battle

import (
	"context"

	"github.com/zhenhuasu/mgame/world/model"
	svcmetrics "github.com/zhenhuasu/mgame/world/service/internal/metrics"
)

// advanceBattleLocked 模拟一个 tick；返回是否结束及胜者，不在此处执行跨域结算。
func (s *Service) advanceBattleLocked(ctx context.Context, battle *model.Battle, now int64) (bool, int32) {
	battle.Events = nil
	battle.CastResults = nil
	battle.ServerTick++
	svcmetrics.BattleTicksTotal.Inc()
	for i := range battle.Attacker {
		s.regenEnergy(&battle.Attacker[i])
		s.tickCooldowns(&battle.Attacker[i])
	}
	for i := range battle.Defender {
		s.regenEnergy(&battle.Defender[i])
		s.tickCooldowns(&battle.Defender[i])
	}
	for _, cast := range s.casts[battle.BattleID] {
		s.applyCastLocked(battle, cast)
	}
	delete(s.casts, battle.BattleID)

	for i := range battle.Attacker {
		s.autoAttack(battle, &battle.Attacker[i])
	}
	for i := range battle.Defender {
		s.autoAttack(battle, &battle.Defender[i])
	}
	s.cleanupSide(&battle.Attacker)
	s.cleanupSide(&battle.Defender)
	battle.Version++
	if sideRetreated(battle.Attacker, battle.ServerTick) || sideRetreated(battle.Defender, battle.ServerTick) {
		winner := int32(0)
		switch {
		case sideRetreated(battle.Attacker, battle.ServerTick) && !sideRetreated(battle.Defender, battle.ServerTick):
			winner = 2
		case sideRetreated(battle.Defender, battle.ServerTick) && !sideRetreated(battle.Attacker, battle.ServerTick):
			winner = 1
		}
		return true, winner
	}
	if sideAlive(battle.Attacker) == 0 || sideAlive(battle.Defender) == 0 {
		return true, battleWinner(battle)
	}
	if s.persist != nil {
		s.persist.MarkBattle(battle)
	}
	s.saveCheckpointLocked(ctx, battle, now)
	s.pushBattleSnapshotLocked(battle)
	return false, 0
}

func (s *Service) regenEnergy(u *model.BattleUnit) {
	tpl := s.units[u.UnitID]
	if tpl == nil || u.Count <= 0 {
		return
	}
	u.Energy += tpl.EnergyPerTick
	max := tpl.MaxEnergy * u.Count
	if max > 0 && u.Energy > max {
		u.Energy = max
	}
}

func (s *Service) tickCooldowns(u *model.BattleUnit) {
	for id, cd := range u.Cooldowns {
		if cd <= 1 {
			delete(u.Cooldowns, id)
		} else {
			u.Cooldowns[id] = cd - 1
		}
	}
}

func (s *Service) applyCastLocked(battle *model.Battle, cast pendingCast) {
	caster := findUnit(battle, cast.casterID)
	if caster == nil || caster.Count <= 0 {
		failPendingCast(battle, cast, "caster dead")
		return
	}
	skill := s.skills[cast.skillID]
	if skill == nil {
		failPendingCast(battle, cast, "unknown skill")
		return
	}
	tpl := s.units[caster.UnitID]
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
		s.damageUnit(battle, caster, target, value, skill.Id)
	case "heal":
		if target.Side != caster.Side {
			failPendingCast(battle, cast, "invalid target")
			return
		}
		target.HP += value
		if target.HP > target.MaxHP {
			target.HP = target.MaxHP
		}
		s.recount(target)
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

func (s *Service) autoAttack(battle *model.Battle, u *model.BattleUnit) {
	if u.Count <= 0 || u.Retreating {
		return
	}
	tpl := s.units[u.UnitID]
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
	damage := u.Count * tpl.Attack * 100 / (100 + targetDefense(s, target))
	s.damageUnit(battle, u, target, damage, 0)
}

func (s *Service) damageUnit(battle *model.Battle, caster, target *model.BattleUnit, damage, skillID int64) {
	if damage <= 0 {
		damage = 1
	}
	beforeCount := target.Count
	beforeHP := target.HP
	target.HP -= damage
	if target.HP < 0 {
		target.HP = 0
	}
	s.recount(target)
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

func (s *Service) recount(u *model.BattleUnit) {
	tpl := s.units[u.UnitID]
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

func targetDefense(s *Service, u *model.BattleUnit) int64 {
	if tpl := s.units[u.UnitID]; tpl != nil {
		return tpl.Defense
	}
	return 0
}

func (s *Service) cleanupSide(side *[]model.BattleUnit) {
	out := (*side)[:0]
	for _, u := range *side {
		if u.Count > 0 {
			out = append(out, u)
		}
	}
	*side = out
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
