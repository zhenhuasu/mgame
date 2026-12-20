// Package rally 负责集结招募、成员管理、发起与过期状态机。
// 跨域动作（March、寻路、地块、推送与可靠事件）通过 Host 交回根包编排。
package rally

import (
	"context"
	"errors"
	"sync"

	logx "github.com/zhenhuasu/mgame/core/log"
	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
)

var log = logx.New("world.service")

var (
	// ErrNotFound 表示集结不存在。
	ErrNotFound = errors.New("rally not found")
	// ErrInvalid 表示集结请求参数非法。
	ErrInvalid = errors.New("invalid rally")
	// ErrState 表示集结当前状态不允许该操作。
	ErrState = errors.New("rally state unavailable")
	// ErrLimit 表示角色已有进行中的集结或达到限制。
	ErrLimit = errors.New("rally limit reached")
)

// Options 是集结域不可变配置，由根包从 service.Options 转换后传入。
type Options struct {
	WorldID           int64
	MapVersion        int32
	MaxMembers        int32
	RecruitTTLSeconds int64
}

// Repo 是集结包所需的最小持久化接口。
type Repo interface {
	NextID(ctx context.Context, worldID int64, kind string) (int64, error)
	SaveRally(ctx context.Context, rally *model.Rally) error
	SaveMarch(ctx context.Context, march *model.March) error
}

// DueScheduler 安排集结招募过期回调，由根包 timer.Index 适配。
type DueScheduler interface {
	ScheduleRally(rally *model.Rally)
}

// Host 提供跨域动作，避免 rally 包反向依赖根 service。
type Host interface {
	HasData() bool
	NormalizeUnits(in []*pb.UnitStack) ([]model.UnitStack, int32, error)
	ValidateTarget(roleID, guildID, targetTileID int64, intent model.MarchIntent) (*model.Tile, error)
	City(roleID int64) *model.City
	Tile(tileID int64) *model.Tile
	FindPath(ctx context.Context, x1, z1, x2, z2 int32) ([]int32, error)
	TravelMS(path []int32, speed int32) int64
	TargetSnapshot(march *model.March, tile *model.Tile, now int64) model.TargetSnapshot
	CheckTileIdle(tile *model.Tile) error
	CheckMarchLimitLocked(roleID int64) error
	PutMarchLocked(march *model.March)
	CancelMarch(ctx context.Context, roleID, marchID int64) (*model.March, error)
	PushMarch(march *model.March)
	NewEvent(roleID int64, typ pb.WorldEventType, marchID, battleID, tileID, clientSeq int64, reason string) *pb.WorldEvent
	DispatchEvent(ev *pb.WorldEvent)
	Push(roleIDs []int64, msg interface{})
}

// Service 持有全部集结状态，并复用根包传入的共享世界锁。
type Service struct {
	mu      *sync.Mutex
	opts    Options
	repo    Repo
	due     DueScheduler
	host    Host
	rallies map[int64]*model.Rally
	byRole  map[int64]int64
}

// New 构造集结服务；mu 必须由根包传入以保持与 March/地块状态串行。
func New(mu *sync.Mutex, opts Options, repo Repo, due DueScheduler, host Host) *Service {
	if mu == nil {
		mu = &sync.Mutex{}
	}
	if opts.MaxMembers <= 0 {
		opts.MaxMembers = 5
	}
	if opts.RecruitTTLSeconds <= 0 {
		opts.RecruitTTLSeconds = 600
	}
	return &Service{
		mu: mu, opts: opts, repo: repo, due: due, host: host,
		rallies: make(map[int64]*model.Rally),
		byRole:  make(map[int64]int64),
	}
}

func rallyRoles(r *model.Rally) []int64 {
	if r == nil {
		return nil
	}
	seen := make(map[int64]bool, len(r.Members)+1)
	out := make([]int64, 0, len(r.Members)+1)
	add := func(id int64) {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	add(r.LeaderRoleID)
	for _, member := range r.Members {
		add(member.RoleID)
	}
	return out
}

func (s *Service) putLocked(r *model.Rally) {
	if r == nil || r.RallyID == 0 {
		return
	}
	s.rallies[r.RallyID] = r
	for _, roleID := range rallyRoles(r) {
		if old := s.byRole[roleID]; old != 0 && old != r.RallyID {
			if prev := s.rallies[old]; prev != nil && prev.State == model.RallyRecruiting {
				delete(s.byRole, roleID)
			}
		}
		if s.byRole[roleID] == 0 {
			s.byRole[roleID] = r.RallyID
		}
	}
	s.scheduleDue(r)
}

func (s *Service) removeLocked(r *model.Rally) {
	if r == nil {
		return
	}
	if s.rallies[r.RallyID] == r {
		delete(s.rallies, r.RallyID)
	}
	for _, roleID := range rallyRoles(r) {
		if s.byRole[roleID] == r.RallyID {
			delete(s.byRole, roleID)
		}
	}
}

func (s *Service) scheduleDue(r *model.Rally) {
	if s.due != nil {
		s.due.ScheduleRally(r)
	}
}

func (s *Service) normalizeLocked(r *model.Rally) {
	if r != nil {
		r.Normalize()
	}
}
