package service

import (
	"context"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/gamedata"
)

func activeDef(id string, condition gamedata.ActivityConditionType, target int64, rewards []model.TaskReward) ActivityDef {
	now := time.Now()
	return ActivityDef{
		ID: id, Name: id, StartAt: now.Add(-time.Hour), EndAt: now.Add(time.Hour),
		ConditionType: condition, Target: target, Rewards: rewards,
	}
}

func newActivityManager(t *testing.T, role *model.Role, defs []ActivityDef) (*UserManager, *fakeUserRepo) {
	t.Helper()
	r := &fakeUserRepo{role: role}
	m := NewUserManager(NewRepos(r), nil, false, RoleRules{ExpBase: 100, PowerPerLevel: 100, MaxLevel: 100})
	e := NewActivityEngine()
	if err := e.Replace(defs); err != nil {
		t.Fatal(err)
	}
	m.SetActivityEngine(e)
	m.online.Put(&OnlineUser{UID: 1, Account: "a", User: &model.User{Account: "a", OnlineRole: role}})
	return m, r
}

func TestActivityDefinitionsKeepSyncedState(t *testing.T) {
	def := activeDef("sync", gamedata.ActivityConditionTypeLevel, 1, []model.TaskReward{{Type: model.RewardTypeCurrency, ID: 1, Count: 1}})
	def.State = ActivityStateNotStarted
	e := NewActivityEngine()
	if err := e.Replace([]ActivityDef{def}); err != nil {
		t.Fatal(err)
	}
	if got := e.Defs(); len(got) != 1 || got[0].State != ActivityStateNotStarted {
		t.Fatalf("synced state = %+v, want not started", got)
	}
	if got, ok := e.Def("sync"); !ok || got.State != ActivityStateRunning {
		t.Fatalf("current state = %+v ok=%v, want running", got, ok)
	}
}

func TestActivityLevelProgressAndClaim(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", Level: 10}
	m, _ := newActivityManager(t, role, []ActivityDef{
		activeDef("lv10", gamedata.ActivityConditionTypeLevel, 10, []model.TaskReward{{Type: model.RewardTypeCurrency, ID: 1, Count: 100}}),
	})

	views, err := m.ListActivities(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].Progress != 10 || views[0].Def.State != ActivityStateRunning {
		t.Fatalf("unexpected views: %+v", views)
	}

	view, rewards, err := m.ClaimActivityReward(context.Background(), 1, "lv10")
	if err != nil {
		t.Fatal(err)
	}
	if view == nil || !view.Claimed || len(rewards) != 1 {
		t.Fatalf("unexpected claim: view=%+v rewards=%+v", view, rewards)
	}
	if len(role.Currencies) != 1 || role.Currencies[0].Count != 100 {
		t.Fatalf("rewards not granted: %+v", role.Currencies)
	}
	if _, _, err := m.ClaimActivityReward(context.Background(), 1, "lv10"); err != ErrActivityClaimed {
		t.Fatalf("duplicate claim err = %v", err)
	}
}

func TestActivityLoginDays(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", Level: 1}
	m, _ := newActivityManager(t, role, []ActivityDef{
		activeDef("login2", gamedata.ActivityConditionTypeLogin, 2, []model.TaskReward{{Type: model.RewardTypeCurrency, ID: 1, Count: 1}}),
	})

	if err := m.syncActivities(context.Background(), 1, role, true); err != nil {
		t.Fatal(err)
	}
	if len(role.Activities) != 1 || role.Activities[0].Progress != 1 {
		t.Fatalf("first login progress = %+v", role.Activities)
	}
	if err := m.syncActivities(context.Background(), 1, role, true); err != nil {
		t.Fatal(err)
	}
	if role.Activities[0].Progress != 1 {
		t.Fatalf("same-day login counted twice: %+v", role.Activities)
	}
	role.Activities[0].LastLoginDate = time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	if err := m.syncActivities(context.Background(), 1, role, true); err != nil {
		t.Fatal(err)
	}
	if role.Activities[0].Progress != 2 {
		t.Fatalf("second-day login progress = %+v", role.Activities)
	}
}

func TestActivityEndedCannotClaim(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", Level: 10}
	m, _ := newActivityManager(t, role, []ActivityDef{{
		ID: "ended", Name: "E", StartAt: time.Now().Add(-2 * time.Hour), EndAt: time.Now().Add(-time.Hour),
		ConditionType: gamedata.ActivityConditionTypeLevel, Target: 1,
		Rewards: []model.TaskReward{{Type: model.RewardTypeCurrency, ID: 1, Count: 1}},
	}})
	views, err := m.ListActivities(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if views[0].Def.State != ActivityStateEnded {
		t.Fatalf("state = %d, want ended", views[0].Def.State)
	}
	if _, _, err := m.ClaimActivityReward(context.Background(), 1, "ended"); err != ErrActivityNotRunning {
		t.Fatalf("claim err = %v", err)
	}
}

func TestActivityClaimRewardFailureRollsBack(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", Level: 1}
	m, _ := newActivityManager(t, role, []ActivityDef{
		activeDef("bad", gamedata.ActivityConditionTypeLevel, 1, []model.TaskReward{{Type: model.RewardTypeItem, ID: 9999, Count: 1}}),
	})
	items, err := NewItemEngine([]ItemDef{{ID: 1001, Name: "ok"}})
	if err != nil {
		t.Fatal(err)
	}
	m.SetItemEngine(items)

	if _, _, err := m.ClaimActivityReward(context.Background(), 1, "bad"); err == nil {
		t.Fatal("expected reward failure")
	}
	if len(role.Activities) != 1 || role.Activities[0].Claimed {
		t.Fatalf("claimed not rolled back: %+v", role.Activities)
	}
}

func TestActivityRoundReset(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", Level: 1}
	def := activeDef("login2", gamedata.ActivityConditionTypeLogin, 2, []model.TaskReward{{Type: model.RewardTypeCurrency, ID: 1, Count: 1}})
	def.StartAt = time.Now().Add(-2 * time.Hour)
	m, _ := newActivityManager(t, role, []ActivityDef{def})
	if err := m.syncActivities(context.Background(), 1, role, true); err != nil {
		t.Fatal(err)
	}
	role.Activities[0].Claimed = true
	next := def
	next.StartAt = time.Now().Add(-time.Hour)
	if err := m.ReplaceActivities([]ActivityDef{next}); err != nil {
		t.Fatal(err)
	}
	if err := m.syncActivities(context.Background(), 1, role, true); err != nil {
		t.Fatal(err)
	}
	a := role.Activities[0]
	if a.RoundStart != next.StartAt.Unix() || a.Progress != 1 || a.Claimed || a.LastLoginDate == "" {
		t.Fatalf("round not reset: %+v", a)
	}
}
