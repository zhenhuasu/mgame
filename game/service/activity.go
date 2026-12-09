package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/repo"
	"github.com/zhenhuasu/mgame/gamedata"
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

type ActivityDef struct {
	ID            string
	Name          string
	Desc          string
	State         int32
	StartAt       time.Time
	EndAt         time.Time
	ConditionType gamedata.ActivityConditionType
	Target        int64
	Rewards       []model.TaskReward
}

type ActivityView struct {
	Def      ActivityDef
	Progress int64
	Claimed  bool
}

type ActivityEngine struct {
	defs []ActivityDef
	byID map[string]ActivityDef
}

func NewActivityEngine() *ActivityEngine {
	return &ActivityEngine{byID: make(map[string]ActivityDef)}
}

func (e *ActivityEngine) Replace(defs []ActivityDef) error {
	byID := make(map[string]ActivityDef, len(defs))
	for _, def := range defs {
		if def.ID == "" {
			return fmt.Errorf("activity id required")
		}
		if _, dup := byID[def.ID]; dup {
			return fmt.Errorf("duplicate activity id %q", def.ID)
		}
		if !def.StartAt.Before(def.EndAt) {
			return fmt.Errorf("activity %q startAt must be before endAt", def.ID)
		}
		switch def.ConditionType {
		case gamedata.ActivityConditionTypeLevel, gamedata.ActivityConditionTypeLogin:
		default:
			return fmt.Errorf("activity %q unsupported condition type %q", def.ID, def.ConditionType)
		}
		if def.Target <= 0 {
			return fmt.Errorf("activity %q target must be > 0", def.ID)
		}
		if len(def.Rewards) == 0 {
			return fmt.Errorf("activity %q rewards required", def.ID)
		}
		for _, r := range def.Rewards {
			if !r.Type.Valid() {
				return fmt.Errorf("activity %q reward type required", def.ID)
			}
			if r.ID < 0 {
				return fmt.Errorf("activity %q reward id must be >= 0", def.ID)
			}
			if r.Count <= 0 {
				return fmt.Errorf("activity %q reward count must be > 0", def.ID)
			}
		}
		byID[def.ID] = def
	}
	e.defs = append([]ActivityDef(nil), defs...)
	e.byID = byID
	return nil
}

func (e *ActivityEngine) Defs() []ActivityDef {
	out := make([]ActivityDef, len(e.defs))
	for i := range e.defs {
		out[i] = cloneActivityDef(e.defs[i])
	}
	return out
}

func (e *ActivityEngine) Def(id string) (ActivityDef, bool) {
	def, ok := e.byID[id]
	if !ok {
		return ActivityDef{}, false
	}
	def = cloneActivityDef(def)
	def.State = activityState(def, time.Now())
	return def, true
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
		i, ok := index[def.ID]
		if !ok {
			role.Activities = append(role.Activities, model.RoleActivity{ActivityID: def.ID, RoundStart: def.StartAt.Unix()})
			i = len(role.Activities) - 1
			index[def.ID] = i
			changed = true
		}
		a := &role.Activities[i]
		if a.RoundStart != def.StartAt.Unix() {
			a.RoundStart = def.StartAt.Unix()
			a.Progress = 0
			a.Claimed = false
			a.LastLoginDate = ""
			changed = true
		}
		progress := a.Progress
		switch def.ConditionType {
		case gamedata.ActivityConditionTypeLevel:
			if int64(role.Level) > progress {
				progress = int64(role.Level)
				changed = true
			}
		case gamedata.ActivityConditionTypeLogin:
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
		def = cloneActivityDef(def)
		def.State = activityState(def, now)
		view := ActivityView{Def: def}
		if i, ok := index[def.ID]; ok {
			view.Progress = role.Activities[i].Progress
			view.Claimed = role.Activities[i].Claimed
		}
		out = append(out, view)
	}
	return out
}

func activityState(def ActivityDef, now time.Time) int32 {
	if now.Before(def.StartAt) {
		return ActivityStateNotStarted
	}
	if !now.Before(def.EndAt) {
		return ActivityStateEnded
	}
	return ActivityStateRunning
}

func activityIndex(role *model.Role) map[string]int {
	out := make(map[string]int, len(role.Activities))
	for i := range role.Activities {
		if _, ok := out[role.Activities[i].ActivityID]; !ok {
			out[role.Activities[i].ActivityID] = i
		}
	}
	return out
}

func cloneActivityDef(def ActivityDef) ActivityDef {
	def.Rewards = append([]model.TaskReward(nil), def.Rewards...)
	return def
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

func (m *UserManager) ReplaceActivities(defs []ActivityDef) error {
	if m.activityEngine == nil {
		return ErrActivityDisabled
	}
	return m.activityEngine.Replace(defs)
}

func (m *UserManager) ActivityDefinitions() []ActivityDef {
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
	if err := m.repo.UpdateRoleActivities(ctx, role); err != nil {
		role.Activities = prev
		return err
	}
	return nil
}

func (m *UserManager) ListActivities(ctx context.Context, uid int64) ([]ActivityView, error) {
	ou, ok := m.users[uid]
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

func (m *UserManager) ClaimActivityReward(ctx context.Context, uid int64, activityID string) (*ActivityView, []model.TaskReward, error) {
	ou, ok := m.users[uid]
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
	if def.State != ActivityStateRunning {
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
	if err := m.repo.UpdateRoleActivities(ctx, role); err != nil {
		role.Activities = prev
		return nil, nil, err
	}
	if err := m.GrantGoods(ctx, uid, def.Rewards); err != nil {
		role.Activities = prev
		if rerr := m.repo.UpdateRoleActivities(ctx, role); rerr != nil {
			log.Errorf("rollback activity reward uid=%d activity=%s: %v", uid, activityID, rerr)
		}
		return nil, nil, err
	}
	view := m.activityView(role, activityID)
	return view, def.Rewards, nil
}

func (m *UserManager) activityView(role *model.Role, activityID string) *ActivityView {
	views := m.activityEngine.Views(role, time.Now())
	for i := range views {
		if views[i].Def.ID == activityID {
			return &views[i]
		}
	}
	return nil
}
