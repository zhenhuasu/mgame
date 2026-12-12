package service

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
)

// TaskEventKind 任务进度事件类型（后续可扩展击杀/收集等）
type TaskEventKind int32

const (
	TaskEventLevel TaskEventKind = iota + 1 // 角色等级变化（绝对进度）
	TaskEventKill                           // 击杀计数（增量，预留）
	TaskEventItem                           // 收集计数（增量，预留）
)

// TaskEvent 任务进度事件
type TaskEvent struct {
	Kind  TaskEventKind
	Value int64
}

// TaskTrigger 任务条件：不同条件类型实现该接口即可扩展
type TaskTrigger interface {
	Kind() TaskEventKind
	Init(role *model.Role) (progress int64, ok bool)
	Apply(progress int64, ev TaskEvent) int64
}

type levelTrigger struct{}

func (levelTrigger) Kind() TaskEventKind { return TaskEventLevel }

func (levelTrigger) Init(role *model.Role) (int64, bool) { return int64(role.Level), true }

func (levelTrigger) Apply(progress int64, ev TaskEvent) int64 {
	if ev.Value > progress {
		return ev.Value
	}
	return progress
}

// TaskRewardGranter 任务奖励发放接口（道具系统预留；未注入时仅记录日志）
type TaskRewardGranter interface {
	GrantTaskReward(ctx context.Context, uid int64, role *model.Role,
		def *datapb.Task, rewards []model.TaskReward) error
}

// TaskChange 任务变化类型（与 proto TaskChange 对应）
type TaskChange int32

const (
	TaskChangeNone      TaskChange = 0
	TaskChangeUnlocked  TaskChange = 1
	TaskChangeProgress  TaskChange = 2
	TaskChangeCompleted TaskChange = 3
	TaskChangeRewarded  TaskChange = 4
)

// TaskChangeEvent 单次任务变化（持久化后用于推送）
type TaskChangeEvent struct {
	Def    *datapb.Task
	Task   model.RoleTask
	Change TaskChange
}

// TaskView 任务定义 + 当前进度（回包用）
type TaskView struct {
	Def  *datapb.Task
	Task model.RoleTask
}

// TaskEngine 任务规则引擎（纯计算，不碰 IO）
type TaskEngine struct {
	defs     []*datapb.Task
	byID     map[int64]*datapb.Task
	triggers map[gamedata.TaskConditionType]TaskTrigger
}

// NewTaskEngine 校验定义并注册条件类型；数据非法时返回 error（启动 fail-fast）
func NewTaskEngine(defs []*datapb.Task) (*TaskEngine, error) {
	e := &TaskEngine{
		defs: defs,
		byID: make(map[int64]*datapb.Task, len(defs)),
		triggers: map[gamedata.TaskConditionType]TaskTrigger{
			gamedata.TaskConditionTypeLevel: levelTrigger{},
		},
	}
	for _, def := range defs {
		if def.Id <= 0 {
			return nil, fmt.Errorf("task id required")
		}
		if _, dup := e.byID[def.Id]; dup {
			return nil, fmt.Errorf("duplicate task id %d", def.Id)
		}
		if def.Target <= 0 {
			return nil, fmt.Errorf("task %d target must be > 0", def.Id)
		}
		if len(def.Rewards) == 0 {
			return nil, fmt.Errorf("task %d rewards required", def.Id)
		}
		for _, r := range def.Rewards {
			if !gamedata.RewardType(r.Type).Valid() {
				return nil, fmt.Errorf("task %d reward type required", def.Id)
			}
			if r.Id < 0 {
				return nil, fmt.Errorf("task %d reward id must be >= 0", def.Id)
			}
			if r.Count <= 0 {
				return nil, fmt.Errorf("task %d reward count must be > 0", def.Id)
			}
		}
		cond := gamedata.TaskConditionType(def.ConditionType)
		if _, ok := e.triggers[cond]; !ok {
			return nil, fmt.Errorf("task %d unsupported condition type %q", def.Id, def.ConditionType)
		}
		e.byID[def.Id] = def
	}
	for _, def := range defs {
		if def.PrevTaskId == 0 {
			continue
		}
		if _, ok := e.byID[def.PrevTaskId]; !ok {
			return nil, fmt.Errorf("task %d prevTaskId %d not found", def.Id, def.PrevTaskId)
		}
	}
	if err := e.checkCycles(); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *TaskEngine) checkCycles() error {
	const (
		unvisited = 0
		visiting  = 1
		done      = 2
	)
	state := make(map[int64]int, len(e.defs))
	var visit func(id int64) error
	visit = func(id int64) error {
		switch state[id] {
		case visiting:
			return fmt.Errorf("task dependency cycle at %d", id)
		case done:
			return nil
		}
		state[id] = visiting
		if prev := e.byID[id].PrevTaskId; prev != 0 {
			if err := visit(prev); err != nil {
				return err
			}
		}
		state[id] = done
		return nil
	}
	for _, def := range e.defs {
		if err := visit(def.Id); err != nil {
			return err
		}
	}
	return nil
}

// Def 按 ID 取任务定义
func (e *TaskEngine) Def(id int64) (*datapb.Task, bool) {
	def, ok := e.byID[id]
	return def, ok
}

// Views 按配置顺序返回任务定义与角色进度（未同步的任务视为进行中 0 进度）
func (e *TaskEngine) Views(role *model.Role) []TaskView {
	index := taskIndex(role.Tasks)
	out := make([]TaskView, 0, len(e.defs))
	for _, def := range e.defs {
		t, ok := index[def.Id]
		if !ok {
			t = model.RoleTask{TaskID: def.Id, Status: model.TaskInProgress}
		}
		out = append(out, TaskView{Def: def, Task: t})
	}
	return out
}

// Sync 补齐已解锁任务、初始化绝对进度并判定完成；返回变化列表。
// 会在任务完成后继续解锁其后续任务，直到稳定。
func (e *TaskEngine) Sync(role *model.Role) []TaskChangeEvent {
	work := taskIndex(role.Tasks)
	var events []TaskChangeEvent
	for changed := true; changed; {
		changed = false
		for _, def := range e.defs {
			t, exists := work[def.Id]
			isNew := false
			if !exists {
				if !prevSatisfied(def, work) {
					continue
				}
				t = model.RoleTask{TaskID: def.Id, Status: model.TaskInProgress}
				work[def.Id] = t
				isNew = true
				changed = true
			}
			if t.Status != model.TaskInProgress {
				continue
			}

			cond := gamedata.TaskConditionType(def.ConditionType)
			if trig := e.triggers[cond]; trig != nil {
				if p, ok := trig.Init(role); ok && p > t.Progress {
					t.Progress = p
				}
			}
			if t.Progress > def.Target {
				t.Progress = def.Target
			}
			prev := work[def.Id]
			if t.Progress >= def.Target {
				t.Status = model.TaskCompleted
				work[def.Id] = t
				events = append(events, TaskChangeEvent{Def: def, Task: t, Change: TaskChangeCompleted})
				changed = true
				continue
			}
			if isNew {
				events = append(events, TaskChangeEvent{Def: def, Task: t, Change: TaskChangeUnlocked})
			}
			if t.Progress != prev.Progress {
				work[def.Id] = t
				if !isNew {
					events = append(events, TaskChangeEvent{Def: def, Task: t, Change: TaskChangeProgress})
				}
			}
		}
	}
	writeBackTasks(role, work, e.defs)
	return events
}

// Apply 按事件推进进度（先 Sync 补齐/初始化，完成后解锁后续任务）
func (e *TaskEngine) Apply(role *model.Role, ev TaskEvent) []TaskChangeEvent {
	events := e.Sync(role)
	work := taskIndex(role.Tasks)
	completed := false
	for _, def := range e.defs {
		t, ok := work[def.Id]
		if !ok || t.Status != model.TaskInProgress {
			continue
		}
		trig := e.triggers[gamedata.TaskConditionType(def.ConditionType)]
		if trig == nil || trig.Kind() != ev.Kind {
			continue
		}
		p := trig.Apply(t.Progress, ev)
		if p < 0 {
			p = 0
		}
		if p > def.Target {
			p = def.Target
		}
		if p == t.Progress {
			continue
		}
		t.Progress = p
		if p >= def.Target {
			t.Status = model.TaskCompleted
			work[def.Id] = t
			events = append(events, TaskChangeEvent{Def: def, Task: t, Change: TaskChangeCompleted})
			completed = true
			continue
		}
		work[def.Id] = t
		events = append(events, TaskChangeEvent{Def: def, Task: t, Change: TaskChangeProgress})
	}
	writeBackTasks(role, work, e.defs)
	if completed {
		events = append(events, e.Sync(role)...)
	}
	return events
}

// Reward 标记任务已领取；仅已完成状态可领取
func (e *TaskEngine) Reward(role *model.Role, taskID int64) (TaskChangeEvent, error) {
	def, ok := e.byID[taskID]
	if !ok {
		return TaskChangeEvent{}, fmt.Errorf("task %d not found", taskID)
	}
	for i := range role.Tasks {
		t := &role.Tasks[i]
		if t.TaskID != taskID {
			continue
		}
		switch t.Status {
		case model.TaskRewarded:
			return TaskChangeEvent{}, fmt.Errorf("task %d already rewarded", taskID)
		case model.TaskCompleted:
			t.Status = model.TaskRewarded
			return TaskChangeEvent{Def: def, Task: *t, Change: TaskChangeRewarded}, nil
		default:
			return TaskChangeEvent{}, fmt.Errorf("task %d not completed", taskID)
		}
	}
	return TaskChangeEvent{}, fmt.Errorf("task %d not found", taskID)
}

func taskIndex(tasks []model.RoleTask) map[int64]model.RoleTask {
	out := make(map[int64]model.RoleTask, len(tasks))
	for _, t := range tasks {
		out[t.TaskID] = t
	}
	return out
}

func prevSatisfied(def *datapb.Task, work map[int64]model.RoleTask) bool {
	if def.PrevTaskId == 0 {
		return true
	}
	prev, ok := work[def.PrevTaskId]
	return ok && prev.Status >= model.TaskCompleted
}

// writeBackTasks 按配置顺序回写（丢弃已下线任务定义）
func writeBackTasks(role *model.Role, work map[int64]model.RoleTask, defs []*datapb.Task) {
	tasks := make([]model.RoleTask, 0, len(defs))
	for _, def := range defs {
		if t, ok := work[def.Id]; ok {
			tasks = append(tasks, t)
		}
	}
	role.Tasks = tasks
}

func TaskRewards(def *datapb.Task) []model.TaskReward {
	out := make([]model.TaskReward, 0, len(def.Rewards))
	for _, r := range def.Rewards {
		out = append(out, model.TaskReward{
			Type:  gamedata.RewardType(r.Type),
			ID:    r.Id,
			Count: r.Count,
		})
	}
	return out
}
