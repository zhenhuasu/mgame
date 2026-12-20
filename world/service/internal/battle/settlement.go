package battle

import (
	"fmt"
	"sort"

	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
)

func (s *Service) participantResultLocked(b *model.Battle, p model.BattleParticipant) model.BattleParticipantResult {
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
	survivors, losses := s.sideResult(units)
	return model.BattleParticipantResult{
		RoleID: p.RoleID, Side: p.Side, NPC: p.NPC, Survivors: survivors, Losses: losses,
		Kills: p.Kills, Contribution: p.Contribution, OriginTileID: p.OriginTileID,
		SourceMarchID: p.SourceMarchID, LockID: p.LockID,
	}
}

func (s *Service) participantResultsLocked(b *model.Battle) []model.BattleParticipantResult {
	participants := ParticipantsFor(b)
	out := make([]model.BattleParticipantResult, 0, len(participants))
	for _, p := range participants {
		res := s.participantResultLocked(b, p)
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

// ParticipantsFor 补齐旧战斗参与者，按阵营+RoleID 归组，保证多角色权限和结算一致。
func ParticipantsFor(b *model.Battle) []model.BattleParticipant {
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

// ParticipantResult 从结算结果中按阵营和角色取出单个参与者结果。
func ParticipantResult(results []model.BattleParticipantResult, side model.BattleSide, roleID int64) (model.BattleParticipantResult, bool) {
	for _, r := range results {
		if r.Side == side && r.RoleID == roleID {
			return r, true
		}
	}
	return model.BattleParticipantResult{}, false
}

// SideResultTotals 汇总某阵营的存活、损失与击杀。
func SideResultTotals(results []model.BattleParticipantResult, side model.BattleSide) (survivors, losses []model.UnitStack, kills int64) {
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

func sideResultTotals(results []model.BattleParticipantResult, side model.BattleSide) (survivors, losses []model.UnitStack, kills int64) {
	return SideResultTotals(results, side)
}

// RebuildDefenderGarrison 用防守方各参与者的存活部队重建驻军账本；NPC 保留 NPC 标记。
func RebuildDefenderGarrison(battle *model.Battle, results []model.BattleParticipantResult, now int64) []model.GarrisonEntry {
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

// SplitRewards 导出奖励拆分，供组合根或单测复用。
func SplitRewards(rewards []*pb.TaskReward, contributions map[int64]int64, roles []int64) map[int64][]*pb.TaskReward {
	return splitBattleRewards(rewards, contributions, roles)
}

func (s *Service) sideResult(side []model.BattleUnit) ([]model.UnitStack, []model.UnitStack) {
	var survivors, losses []model.UnitStack
	for _, u := range side {
		tpl := s.units[u.UnitID]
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

func pbUnits(in []model.UnitStack) []*pb.UnitStack {
	out := make([]*pb.UnitStack, 0, len(in))
	for _, u := range in {
		out = append(out, &pb.UnitStack{UnitId: u.UnitID, Count: u.Count, Hp: u.HP, Morale: u.Morale})
	}
	return out
}

// PBUnits 导出单位栈转换，根包战报复用同一结构。
func PBUnits(in []model.UnitStack) []*pb.UnitStack { return pbUnits(in) }
