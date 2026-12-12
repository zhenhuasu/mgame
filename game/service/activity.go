package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/repo"
	pb "github.com/zhenhuasu/mgame/proto"
)

var (
	ErrActivityUnknown    = errors.New("activity not found")
	ErrActivityNotRunning = errors.New("activity not running")
	ErrActivityNotReached = errors.New("activity target not reached")
	ErrActivityClaimed    = errors.New("activity already claimed")
	ErrActivityDisabled   = errors.New("activity system disabled")
)

const (
	ActivityStateNotStarted int32 = 0
	ActivityStateRunning    int32 = 1
	ActivityStateEnded      int32 = 2
)

type ActivityView struct {
	Def      *pb.ActivityDefinition
	Progress int64
	Claimed  bool
}

type ActivityEngine struct {
	defs []*pb.ActivityDefinition
	byID map[int64]*pb.ActivityDefinition
}

func NewActivityEngine() *ActivityEngine {
	return &ActivityEngine{byID: make(map[int64]*pb.ActivityDefinition)}
}

func (e *ActivityEngine) Replace(defs []*pb.ActivityDefinition) error {
	byID := make(map[int64]*pb.ActivityDefinition, len(defs))
	for _, def := range defs {
		if def.ActivityId <= 0 {
			return fmt.Errorf("activity id required")
		}
		if _, dup := byID[def.ActivityId]; dup {
			return fmt.Errorf("duplicate activity id %d", def.ActivityId)
		}
		if def.StartAt >= def.EndAt {
			return fmt.Errorf("activity %d startAt must be before endAt", def.ActivityId)
		}
		switch def.ConditionType {
		case pb.ActivityConditionType_ACTIVITY_CONDITION_LEVEL, pb.ActivityConditionType_ACTIVITY_CONDITION_LOGIN:
		default:
			return fmt.Errorf("activity %d unsupported condition type %v", def.ActivityId, def.ConditionType)
		}
		if def.Target <= 0 {
			return fmt.Errorf("activity %d target must be > 0", def.ActivityId)
		}
		if len(def.Rewards) == 0 {
			return fmt.Errorf("activity %d rewards required", def.ActivityId)
		}
		for _, r := range def.Rewards {
			switch r.Type {
			case pb.TaskRewardType_TASK_REWARD_TYPE_ITEM, pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY:
			default:
				return fmt.Errorf("activity %d reward type required", def.ActivityId)
			}
			if r.Id < 0 {
				return fmt.Errorf("activity %d reward id must be >= 0", def.ActivityId)
			}
			if r.Count <= 0 {
				return fmt.Errorf("activity %d reward count must be > 0", def.ActivityId)
			}
		}
		byID[def.ActivityId] = def
	}
	e.defs = cloneActivityDefs(defs)
	e.byID = byID
	return nil
}

func (e *ActivityEngine) Defs() []*pb.ActivityDefinition {
	out := cloneActivityDefs(e.defs)
	now := time.Now()
	for _, def := range out {
		def.State = pb.ActivityState(activityState(def, now))
	}
	return out
}

func (e *ActivityEngine) Def(id int64) (*pb.ActivityDefinition, bool) {
	def, ok := e.byID[id]
	if !ok {
		return nil, false
	}
	out := cloneActivityDef(def)
	out.State = pb.ActivityState(activityState(def, time.Now()))
	return out, true
}

func (e *ActivityEngine) Sync(role *model.Role, now time.Time, countLogin bool) bool {
	if e == nil {
		return false
	}
	index := activityIndex(role)
	today := now.Format("2006-01-02")
	changed := false
	for _, def := range e.defs {
		if activityState(def, now) != ActivityStateRunning {
			continue
		}
		i, ok := index[def.ActivityId]
		if !ok {
			role.Activities = append(role.Activities, model.RoleActivity{ActivityID: def.ActivityId, RoundStart: def.StartAt})
			i = len(role.Activities) - 1
			index[def.ActivityId] = i
			changed = true
		}
		a := &role.Activities[i]
		if a.RoundStart != def.StartAt {
			a.RoundStart = def.StartAt
			a.Progress = 0
			a.Claimed = false
			a.LastLoginDate = ""
			changed = true
		}
		progress := a.Progress
		switch def.ConditionType {
		case pb.ActivityConditionType_ACTIVITY_CONDITION_LEVEL:
			if int64(role.Level) > progress {
				progress = int64(role.Level)
				changed = true
			}
		case pb.ActivityConditionType_ACTIVITY_CONDITION_LOGIN:
			if countLogin && a.LastLoginDate != today {
				progress++
				a.LastLoginDate = today
				changed = true
			}
		}
		if progress > def.Target {
			progress = def.Target
		}
		if progress != a.Progress {
			a.Progress = progress
			changed = true
		}
	}
	return changed
}

func (e *ActivityEngine) Views(role *model.Role, now time.Time) []ActivityView {
	index := activityIndex(role)
	out := make([]ActivityView, 0, len(e.defs))
	for _, def := range e.defs {
		viewDef := cloneActivityDef(def)
		viewDef.State = pb.ActivityState(activityState(def, now))
		view := ActivityView{Def: viewDef}
		if i, ok := index[def.ActivityId]; ok {
			view.Progress = role.Activities[i].Progress
			view.Claimed = role.Activities[i].Claimed
		}
		out = append(out, view)
	}
	return out
}

func activityState(def *pb.ActivityDefinition, now time.Time) int32 {
	nowUnix := now.Unix()
	if nowUnix < def.StartAt {
		return ActivityStateNotStarted
	}
	if nowUnix >= def.EndAt {
		return ActivityStateEnded
	}
	return ActivityStateRunning
}

func activityIndex(role *model.Role) map[int64]int {
	out := make(map[int64]int, len(role.Activities))
	for i := range role.Activities {
		if _, ok := out[role.Activities[i].ActivityID]; !ok {
			out[role.Activities[i].ActivityID] = i
		}
	}
	return out
}

func cloneActivityDef(def *pb.ActivityDefinition) *pb.ActivityDefinition {
	out := *def
	out.Rewards = append([]*pb.TaskReward(nil), def.Rewards...)
	return &out
}

func cloneActivityDefs(defs []*pb.ActivityDefinition) []*pb.ActivityDefinition {
	out := make([]*pb.ActivityDefinition, len(defs))
	for i, def := range defs {
		out[i] = cloneActivityDef(def)
	}
	return out
}

func cloneActivities(activities []model.RoleActivity) []model.RoleActivity {
	if activities == nil {
		return nil
	}
	out := make([]model.RoleActivity, len(activities))
	copy(out, activities)
	return out
}

func (m *UserManager) SetActivityEngine(e *ActivityEngine) { m.activityEngine = e }

func (m *UserManager) ReplaceActivities(defs []*pb.ActivityDefinition) error {
	if m.activityEngine == nil {
		return ErrActivityDisabled
	}
	return m.activityEngine.Replace(defs)
}

func (m *UserManager) ActivityDefinitions() []*pb.ActivityDefinition {
	if m.activityEngine == nil {
		return nil
	}
	return m.activityEngine.Defs()
}

func (m *UserManager) syncActivities(ctx context.Context, uid int64, role *model.Role, countLogin bool) error {
	if m.activityEngine == nil {
		return nil
	}
	prev := cloneActivities(role.Activities)
	if !m.activityEngine.Sync(role, time.Now(), countLogin) {
		return nil
	}
	if err := m.repos.Activities.UpdateRoleActivities(ctx, role); err != nil {
		role.Activities = prev
		return err
	}
	return nil
}

func (m *UserManager) ListActivities(ctx context.Context, uid int64) ([]ActivityView, error) {
	ou, ok := m.online.Get(uid)
	if !ok || ou.User.OnlineRole == nil {
		return nil, repo.ErrNotOnline
	}
	if m.activityEngine == nil {
		return nil, nil
	}
	role := ou.User.OnlineRole
	if err := m.syncActivities(ctx, uid, role, false); err != nil {
		return nil, err
	}
	return m.activityEngine.Views(role, time.Now()), nil
}

func (m *UserManager) ClaimActivityReward(ctx context.Context, uid int64, activityID int64) (*ActivityView, []model.TaskReward, error) {
	ou, ok := m.online.Get(uid)
	if !ok || ou.User.OnlineRole == nil {
		return nil, nil, repo.ErrNotOnline
	}
	if m.activityEngine == nil {
		return nil, nil, ErrActivityDisabled
	}
	role := ou.User.OnlineRole
	if err := m.syncActivities(ctx, uid, role, false); err != nil {
		return nil, nil, err
	}
	def, ok := m.activityEngine.Def(activityID)
	if !ok {
		return nil, nil, ErrActivityUnknown
	}
	if def.State != pb.ActivityState_ACTIVITY_STATE_RUNNING {
		return nil, nil, ErrActivityNotRunning
	}
	index := activityIndex(role)
	i, ok := index[activityID]
	if !ok || role.Activities[i].Progress < def.Target {
		return nil, nil, ErrActivityNotReached
	}
	if role.Activities[i].Claimed {
		return nil, nil, ErrActivityClaimed
	}

	prev := cloneActivities(role.Activities)
	role.Activities[i].Claimed = true
	if err := m.repos.Activities.UpdateRoleActivities(ctx, role); err != nil {
		role.Activities = prev
		return nil, nil, err
	}
	rewards := ActivityRewards(def)
	if err := m.GrantGoods(ctx, uid, rewards); err != nil {
		role.Activities = prev
		if rerr := m.repos.Activities.UpdateRoleActivities(ctx, role); rerr != nil {
			log.Errorf("rollback activity reward uid=%d activity=%d: %v", uid, activityID, rerr)
		}
		return nil, nil, err
	}
	view := m.activityView(role, activityID)
	return view, rewards, nil
}

func (m *UserManager) activityView(role *model.Role, activityID int64) *ActivityView {
	views := m.activityEngine.Views(role, time.Now())
	for i := range views {
		if views[i].Def.ActivityId == activityID {
			return &views[i]
		}
	}
	return nil
}

func ActivityRewards(def *pb.ActivityDefinition) []model.TaskReward {
	out := make([]model.TaskReward, 0, len(def.Rewards))
	for _, r := range def.Rewards {
		switch r.Type {
		case pb.TaskRewardType_TASK_REWARD_TYPE_ITEM:
			out = append(out, model.TaskReward{Type: model.RewardTypeItem, ID: r.Id, Count: r.Count})
		case pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY:
			out = append(out, model.TaskReward{Type: model.RewardTypeCurrency, ID: r.Id, Count: r.Count})
		}
	}
	return out
}
