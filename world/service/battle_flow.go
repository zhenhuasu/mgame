package service

import (
	"context"
	"fmt"

	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/world/service/internal/battle"
)

// startBattle 在组合根编排战斗启动：分配 ID、登记战斗、同步地块与 March 状态并推送。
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
	m.mu.Lock()
	b, err := m.battleSvc.StartLocked(march, tile, battleID, now)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	tile.BattleID = battleID
	tile.Version++
	tile.UpdatedAtMS = now
	march.State = model.MarchFighting
	march.BattleID = battleID
	march.UpdatedAtMS = now
	march.Version++
	m.mu.Unlock()

	m.saveTile(ctx, tile)
	if err := m.repo.SaveMarch(ctx, march); err != nil {
		log.Warnf("save fighting march=%d: %v", march.MarchID, err)
	}
	m.battleSvc.SaveNew(ctx, b)
	m.push(marchRoles(march), &pb.MarchUpdateNotify{March: m.marchPB(march)})
	m.battleSvc.PushSnapshot(b)
	return nil
}

// ApplyOutcomeLocked 在战斗包仍持有共享世界锁时更新地块与驻军，保证与战斗终态同临界区。
func (m *Manager) ApplyOutcomeLocked(ctx context.Context, out battle.Outcome) {
	if out.Battle == nil {
		return
	}
	b := out.Battle
	winner := out.Winner
	results := out.Results
	now := out.Now
	tile := m.store.Tile(b.TileID)
	if tile == nil {
		return
	}
	m.ensureTileGarrison(tile)
	tile.BattleID = 0
	tile.Version++
	tile.UpdatedAtMS = now
	switch winner {
	case 2:
		tile.Garrisons = battle.RebuildDefenderGarrison(b, results, now)
		if len(tile.Garrisons) > 0 {
			tile.StateFlags |= 1
		}
		tile.NormalizeGarrison()
	case 1:
		tile.Garrisons = battle.RebuildDefenderGarrison(b, results, now)
		if len(tile.Garrisons) > 0 {
			tile.StateFlags |= 1
		}
		if tile.ResourceStockMax > 0 {
			tile.ResourceStock = m.resourceStockAt(tile, now)
			tile.ResourceStockAtMS = now
		}
		tile.NormalizeGarrison()
	default:
	}
	m.saveTile(ctx, tile)
	m.markChunkDirty(tile.ChunkID)
}

// OnBattleFinished 在战斗包释放共享锁后执行增援、Intent 与可靠事件等跨域编排。
func (m *Manager) OnBattleFinished(ctx context.Context, out battle.Outcome) {
	if out.Battle == nil {
		return
	}
	b := out.Battle
	winner := out.Winner
	results := out.Results
	now := out.Now
	m.battleSvc.PushSnapshot(b)

	march := m.lookupFightingMarch(b.BattleID)
	rallyID := int64(0)
	if march != nil {
		rallyID = march.RallyID
	}

	tile := m.store.Tile(b.TileID)
	for _, p := range out.Participants {
		if p.NPC || p.RoleID <= 0 {
			continue
		}
		res, _ := battle.ParticipantResult(results, p.Side, p.RoleID)
		seq := p.ClientSeq
		if march != nil && p.Side == model.SideAttacker {
			if idx := marchMemberIndex(march, p.RoleID); idx >= 0 {
				seq = march.Members[idx].ClientSeq
			}
		}
		ev := m.newEvent(p.RoleID, pb.WorldEventType_WORLD_EVENT_BATTLE, b.AttackerMarchID, b.BattleID, b.TileID, seq, "")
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
		ev.SettlementKey = fmt.Sprintf("battle:%d:role:%d", b.BattleID, p.RoleID)
		evFields := &pb.WorldBattleResult{
			Winner: winner, Survivors: battle.PBUnits(res.Survivors), Losses: battle.PBUnits(res.Losses),
			AttackerKills: out.AttackerKills, DefenderKills: out.DefenderKills,
			Report: battle.Report(winner), RoleKills: res.Kills,
		}
		if p.Side == model.SideAttacker {
			evFields.Rewards = out.RewardsByRole[p.RoleID]
		}
		ev.Battle = evFields
		m.dispatchEvent(ev)
	}

	for _, r := range results {
		if r.Side != model.SideDefender || r.NPC || r.RoleID <= 0 || r.SourceMarchID == 0 || r.LockID == "" {
			continue
		}
		dm := m.lookupMarchByID(r.SourceMarchID)
		if dm == nil || dm.State != model.MarchReinforcing || dm.BattleID != b.BattleID {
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
				m.emitMemberReturn(dm, member, units, nil, battle.Report(winner))
			}
			dm.State = model.MarchDone
			dm.UpdatedAtMS = now
			dm.Version++
			if err := m.repo.SaveMarch(ctx, dm); err != nil {
				log.Warnf("save defeated reinforce march=%d: %v", dm.MarchID, err)
			}
			m.mu.Lock()
			m.marchSvc.RemoveLocked(dm)
			m.mu.Unlock()
			m.push(marchRoles(dm), &pb.MarchUpdateNotify{March: m.marchPB(dm)})
		}
	}

	if march != nil {
		march.BattleID = 0
		march.UpdatedAtMS = now
		march.Version++
		handler := m.intentHandler(marchIntentOf(march))
		handler.OnBattleEnd(ctx, marchHost{m: m}, march, tile, winner, out.SurvivorsByRole, now)
	}

	winnerRoleID := int64(0)
	if winner == 1 {
		winnerRoleID = b.AttackerRoleID
	} else if winner == 2 {
		winnerRoleID = b.DefenderRoleID
	}
	end := &pb.BattleEndNotify{
		BattleId: b.BattleID, Winner: winner,
		Survivors: battle.PBUnits(out.AttackerSurvivors), Losses: battle.PBUnits(out.AttackerLosses),
		Report: battle.Report(winner), TileId: b.TileID, WinnerRoleId: winnerRoleID,
		DefenderSurvivors: battle.PBUnits(out.DefenderSurvivors), DefenderLosses: battle.PBUnits(out.DefenderLosses),
		AttackerKills: out.AttackerKills, DefenderKills: out.DefenderKills,
		Rewards: out.RewardsAll,
	}
	m.push(battle.Roles(b), end)
}

func (m *Manager) lookupMarchByID(marchID int64) *model.March {
	return m.marchSvc.Get(marchID)
}

func (m *Manager) lookupFightingMarch(battleID int64) *model.March {
	if battleID == 0 {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lookupFightingMarchLocked(battleID)
}

func (m *Manager) lookupFightingMarchLocked(battleID int64) *model.March {
	return m.marchSvc.LookupFightingLocked(battleID)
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

func marchIDOf(march *model.March) int64 {
	if march == nil {
		return 0
	}
	return march.MarchID
}
