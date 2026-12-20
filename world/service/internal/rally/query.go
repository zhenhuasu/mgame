package rally

import (
	"fmt"
	"sort"
	"time"

	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
)

func unitsPB(units []model.UnitStack) []*pb.UnitStack {
	out := make([]*pb.UnitStack, 0, len(units))
	for _, u := range units {
		out = append(out, &pb.UnitStack{UnitId: u.UnitID, Count: u.Count, Hp: u.HP, Morale: u.Morale})
	}
	return out
}

// PB 把集结领域模型转换为协议结构。
func PB(r *model.Rally) *pb.RallyInfo {
	if r == nil {
		return nil
	}
	members := make([]*pb.RallyMemberInfo, 0, len(r.Members))
	for _, member := range r.Members {
		members = append(members, &pb.RallyMemberInfo{
			RoleId: member.RoleID, GuildId: member.GuildID, Units: unitsPB(member.Units),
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

func (s *Service) pushRally(r *model.Rally) {
	if r == nil {
		return
	}
	s.host.Push(rallyRoles(r), &pb.RallyNotify{Rally: PB(r)})
}

func (s *Service) emitLeft(r *model.Rally, member model.RallyMember, reason string) {
	ev := s.host.NewEvent(member.RoleID, pb.WorldEventType_WORLD_EVENT_RALLY_LEFT, 0, 0, r.TargetTileID, member.ClientSeq, reason)
	if ev == nil {
		return
	}
	ev.LockId = member.LockID
	ev.RallyId = r.RallyID
	ev.ParticipantId = member.RoleID
	ev.SettlementKey = fmt.Sprintf("rally:%d:role:%d:left", r.RallyID, member.RoleID)
	s.host.DispatchEvent(ev)
}

// Info 返回指定集结当前快照。
func (s *Service) Info(rallyID int64) *pb.RallyInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return PB(s.rallies[rallyID])
}

// List 返回当前活跃集结快照；服务层保持简单可见性，由 game/客户端按公会过滤。
func (s *Service) List(_ int64) []*pb.RallyInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*pb.RallyInfo, 0, len(s.rallies))
	for _, rally := range s.rallies {
		if rally == nil || (rally.State != model.RallyRecruiting && rally.State != model.RallyLaunched) {
			continue
		}
		out = append(out, PB(rally))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RallyId < out[j].RallyId })
	return out
}

// Load 载入已持久化的活跃集结并登记过期 timer。
func (s *Service) Load(rallies []model.Rally) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range rallies {
		r := rallies[i].Clone()
		s.normalizeLocked(r)
		s.putLocked(r)
	}
}

func nowMS() int64 { return time.Now().UnixMilli() }
