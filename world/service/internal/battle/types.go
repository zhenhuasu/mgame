// Package battle 负责单场战斗的指令、tick 模拟、结果计算与快照查询。
// 战斗包不直接依赖根 service 包，跨域结算通过 FinishHandler 交给组合根编排。
package battle

import (
	"context"
	"errors"
	"sync"
	"time"

	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
	worldpb "github.com/zhenhuasu/mgame/worlddata/pb"
)

var (
	ErrBattleNotFound = errors.New("battle not found")
	ErrBattleClosed   = errors.New("battle closed")
	ErrBattleNotYours = errors.New("battle not yours")
)

// Options 是战斗域不可变配置，由根包从 service.Options 转换后传入。
type Options struct {
	WorldID                int64
	MapVersion             int32
	ConfigVersion          int32
	Shards                 int
	TickMs                 int64
	MaxDuration            time.Duration
	MaxCommandsPerTick     int32
	MaxCommandsPerRoleTick int32
	ReplayEnabled          bool
	KeyframeTicks          int32
	CheckpointTicks        int32
	CheckpointInterval     time.Duration
	ReplayRetention        time.Duration
}

// Data 持有战斗模拟只读的数据表引用；根包在启动加载后填充同一 map。
type Data struct {
	Units  map[int64]*worldpb.Unit
	Skills map[int64]*worldpb.Skill
}

// Repo 是战斗包所需的最小持久化接口。
type Repo interface {
	NextID(ctx context.Context, worldID int64, kind string) (int64, error)
	SaveBattle(ctx context.Context, battle *model.Battle) error
	SaveBattleCommand(ctx context.Context, cmd *model.BattleCommand) error
	LoadBattleReplayFrames(ctx context.Context, battleID int64, fromTick, limit int32) ([]model.BattleReplayFrame, error)
	SaveBattleReplayFrame(ctx context.Context, frame *model.BattleReplayFrame) error
	GetBattle(ctx context.Context, worldID, battleID int64) (*model.Battle, bool, error)
	LoadBattleCommands(ctx context.Context, battleID int64) ([]model.BattleCommand, error)
}

// Persist 是可选批量持久化接口；为 nil 时直接写仓储。
type Persist interface {
	MarkBattle(battle *model.Battle)
	MarkFrame(frame *model.BattleReplayFrame)
	FlushBattle(ctx context.Context, battle *model.Battle) error
}

// RewardsFunc 按目标地块和胜负返回可分配奖励。
type RewardsFunc func(tileID int64, winner int32) []*pb.TaskReward

// FinishHandler 提供两个结算阶段：
// ApplyOutcomeLocked 在共享世界锁内先更新地块/驻军，保持与战斗终态同临界区；
// OnBattleFinished 在解锁后执行事件、March、Intent 等可能再次加锁的跨域动作。
type FinishHandler interface {
	ApplyOutcomeLocked(ctx context.Context, outcome Outcome)
	OnBattleFinished(ctx context.Context, outcome Outcome)
}

// PushSink 是战斗快照下行边界。
type PushSink interface {
	PushWorld(roleIDs []int64, msg interface{})
}

// Outcome 是一次战斗结束的结构化结果，不包含跨域副作用。
type Outcome struct {
	Battle            *model.Battle
	Winner            int32
	Now               int64
	Participants      []model.BattleParticipant
	Results           []model.BattleParticipantResult
	RewardsAll        []*pb.TaskReward
	RewardsByRole     map[int64][]*pb.TaskReward
	SurvivorsByRole   map[int64][]model.UnitStack
	AttackerKills     int64
	DefenderKills     int64
	AttackerSurvivors []model.UnitStack
	AttackerLosses    []model.UnitStack
	DefenderSurvivors []model.UnitStack
	DefenderLosses    []model.UnitStack
}

type pendingCast struct {
	roleID     int64
	casterID   int64
	skillID    int64
	targetID   int64
	clientSeq  int64
	clientTick int32
}

// Service 持有全部运行中战斗状态；所有状态访问都复用根包传入的共享世界锁。
type Service struct {
	mu      *sync.Mutex
	opts    Options
	repo    Repo
	persist Persist
	units   map[int64]*worldpb.Unit
	skills  map[int64]*worldpb.Skill
	sink    PushSink
	finish  FinishHandler
	rewards RewardsFunc

	battles      map[int64]*model.Battle
	battleByTile map[int64]int64
	battleShards []map[int64]struct{}
	casts        map[int64][]pendingCast
	views        map[int64]map[int64]struct{}
}

// New 构造战斗服务。mu 必须由根包传入以保持与 March/地块状态共享同一把世界锁。
func New(mu *sync.Mutex, opts Options, repo Repo, persist Persist, data Data, sink PushSink, finish FinishHandler, rewards RewardsFunc) *Service {
	if mu == nil {
		mu = &sync.Mutex{}
	}
	if opts.TickMs <= 0 {
		opts.TickMs = 200
	}
	if opts.MaxDuration <= 0 {
		opts.MaxDuration = 30 * time.Minute
	}
	if opts.MaxCommandsPerTick <= 0 {
		opts.MaxCommandsPerTick = 8
	}
	if opts.MaxCommandsPerRoleTick <= 0 {
		opts.MaxCommandsPerRoleTick = 4
	}
	if opts.KeyframeTicks <= 0 {
		opts.KeyframeTicks = 50
	}
	if opts.CheckpointTicks <= 0 {
		opts.CheckpointTicks = 10
	}
	if opts.CheckpointInterval <= 0 {
		opts.CheckpointInterval = 2 * time.Second
	}
	if opts.ReplayRetention <= 0 {
		opts.ReplayRetention = 7 * 24 * time.Hour
	}
	if opts.Shards <= 0 {
		opts.Shards = 8
	}
	s := &Service{
		mu: mu, opts: opts, repo: repo, persist: persist,
		units: data.Units, skills: data.Skills,
		sink: sink, finish: finish, rewards: rewards,
		battles:      make(map[int64]*model.Battle),
		battleByTile: make(map[int64]int64),
		battleShards: make([]map[int64]struct{}, opts.Shards),
		casts:        make(map[int64][]pendingCast),
		views:        make(map[int64]map[int64]struct{}),
	}
	if s.units == nil {
		s.units = make(map[int64]*worldpb.Unit)
	}
	if s.skills == nil {
		s.skills = make(map[int64]*worldpb.Skill)
	}
	for i := range s.battleShards {
		s.battleShards[i] = make(map[int64]struct{})
	}
	return s
}
