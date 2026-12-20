package battle

import (
	"time"

	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
)

func (s *Service) battlePB(b *model.Battle) *pb.BattleInfo {
	participants := make([]*pb.BattleParticipantInfo, 0, len(b.Participants))
	for _, p := range ParticipantsFor(b) {
		res := s.participantResultLocked(b, p)
		participants = append(participants, &pb.BattleParticipantInfo{
			RoleId: p.RoleID, GuildId: p.GuildID, Side: int32(p.Side),
			Survivors: pbUnits(res.Survivors), Losses: pbUnits(res.Losses),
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

func (s *Service) battleSnapshotPB(b *model.Battle) *pb.BattleSnapshotNotify {
	units := make([]*pb.BattleUnitInfo, 0, len(b.Attacker)+len(b.Defender))
	appendUnits := func(side []model.BattleUnit) {
		for _, u := range side {
			cooldowns := make([]*pb.BattleCooldown, 0, len(u.Cooldowns))
			for skillID, cd := range u.Cooldowns {
				cooldowns = append(cooldowns, &pb.BattleCooldown{SkillId: skillID, RemainingTicks: cd})
			}
			statuses := make([]*pb.BattleStatus, 0, len(u.Statuses))
			for _, st := range u.Statuses {
				statuses = append(statuses, &pb.BattleStatus{Kind: st.Kind, Value: st.Value, UntilTick: st.UntilTick, SourceId: st.SourceID})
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
		Battle: s.battlePB(b), ServerTimeMs: time.Now().UnixMilli(),
		Units: units, Events: events, CastResults: castResults, Version: b.Version,
	}
}
