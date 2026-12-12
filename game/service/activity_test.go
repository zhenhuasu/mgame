package service

import (
	"context"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/game/model"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
	pb "github.com/zhenhuasu/mgame/proto"
)

func activityRewards(rewards []model.TaskReward) []*pb.TaskReward {
	out := make([]*pb.TaskReward, 0, len(rewards))
	for _, r := range rewards {
		switch r.Type {
		case model.RewardTypeItem:
			out = append(out, &pb.TaskReward{Type: pb.TaskRewardType_TASK_REWARD_TYPE_ITEM, Id: r.ID, Count: r.Count})
		case model.RewardTypeCurrency:
			out = append(out, &pb.TaskReward{Type: pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY, Id: r.ID, Count: r.Count})
		}
	}
	return out
}

func activeDef(id int64, condition pb.ActivityConditionType, target int64, rewards []model.TaskReward) *pb.ActivityDefinition {
	now := time.Now()
	return &pb.ActivityDefinition{
		ActivityId: id, Name: string(rune('A' + id)), StartAt: now.Add(-time.Hour).Unix(), EndAt: now.Add(time.Hour).Unix(),
		ConditionType: condition, Target: target, Rewards: activityRewards(rewards),
	}
}

func newActivityManager(t *testing.T, role *model.Role, defs []*pb.ActivityDefinition) (*UserManager, *fakeUserRepo) {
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
	def := activeDef(1, pb.ActivityConditionType_ACTIVITY_CONDITION_LEVEL, 1, []model.TaskReward{{Type: model.RewardTypeCurrency, ID: 1, Count: 1}})
	def.State = pb.ActivityState_ACTIVITY_STATE_NOT_STARTED
	e := NewActivityEngine()
	if err := e.Replace([]*pb.ActivityDefinition{def}); err != nil {
		t.Fatal(err)
	}
	if got := e.Defs(); len(got) != 1 || got[0].State != pb.ActivityState_ACTIVITY_STATE_RUNNING {
		t.Fatalf("synced state = %+v, want running", got)
	}
	if got, ok := e.Def(1); !ok || got.State != pb.ActivityState_ACTIVITY_STATE_RUNNING {
		t.Fatalf("current state = %+v ok=%v, want running", got, ok)
	}
}

func TestActivityLevelProgressAndClaim(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", Level: 10}
	m, _ := newActivityManager(t, role, []*pb.ActivityDefinition{
		activeDef(1, pb.ActivityConditionType_ACTIVITY_CONDITION_LEVEL, 10, []model.TaskReward{{Type: model.RewardTypeCurrency, ID: 1, Count: 100}}),
	})

	views, err := m.ListActivities(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].Progress != 10 || views[0].Def.State != pb.ActivityState_ACTIVITY_STATE_RUNNING {
		t.Fatalf("unexpected views: %+v", views)
	}

	view, rewards, err := m.ClaimActivityReward(context.Background(), 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if view == nil || !view.Claimed || len(rewards) != 1 {
		t.Fatalf("unexpected claim: view=%+v rewards=%+v", view, rewards)
	}
	if len(role.Currencies) != 1 || role.Currencies[0].Count != 100 {
		t.Fatalf("rewards not granted: %+v", role.Currencies)
	}
	if _, _, err := m.ClaimActivityReward(context.Background(), 1, 1); err != ErrActivityClaimed {
		t.Fatalf("duplicate claim err = %v", err)
	}
}

func TestActivityLoginDays(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", Level: 1}
	m, _ := newActivityManager(t, role, []*pb.ActivityDefinition{
		activeDef(2, pb.ActivityConditionType_ACTIVITY_CONDITION_LOGIN, 2, []model.TaskReward{{Type: model.RewardTypeCurrency, ID: 1, Count: 1}}),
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
	m, _ := newActivityManager(t, role, []*pb.ActivityDefinition{{
		ActivityId: 3, Name: "E", StartAt: time.Now().Add(-2 * time.Hour).Unix(), EndAt: time.Now().Add(-time.Hour).Unix(),
		ConditionType: pb.ActivityConditionType_ACTIVITY_CONDITION_LEVEL, Target: 1,
		Rewards: []*pb.TaskReward{{Type: pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY, Id: 1, Count: 1}},
	}})
	views, err := m.ListActivities(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if views[0].Def.State != pb.ActivityState_ACTIVITY_STATE_ENDED {
		t.Fatalf("state = %d, want ended", views[0].Def.State)
	}
	if _, _, err := m.ClaimActivityReward(context.Background(), 1, 3); err != ErrActivityNotRunning {
		t.Fatalf("claim err = %v", err)
	}
}

func TestActivityClaimRewardFailureRollsBack(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", Level: 1}
	m, _ := newActivityManager(t, role, []*pb.ActivityDefinition{
		activeDef(4, pb.ActivityConditionType_ACTIVITY_CONDITION_LEVEL, 1, []model.TaskReward{{Type: model.RewardTypeItem, ID: 9999, Count: 1}}),
	})
	items, err := NewItemEngine([]*datapb.Item{{Id: 1001, Name: "ok"}})
	if err != nil {
		t.Fatal(err)
	}
	m.SetItemEngine(items)

	if _, _, err := m.ClaimActivityReward(context.Background(), 1, 4); err == nil {
		t.Fatal("expected reward failure")
	}
	if len(role.Activities) != 1 || role.Activities[0].Claimed {
		t.Fatalf("claimed not rolled back: %+v", role.Activities)
	}
}

func TestActivityRoundReset(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", Level: 1}
	def := activeDef(5, pb.ActivityConditionType_ACTIVITY_CONDITION_LOGIN, 2, []model.TaskReward{{Type: model.RewardTypeCurrency, ID: 1, Count: 1}})
	def.StartAt = time.Now().Add(-2 * time.Hour).Unix()
	m, _ := newActivityManager(t, role, []*pb.ActivityDefinition{def})
	if err := m.syncActivities(context.Background(), 1, role, true); err != nil {
		t.Fatal(err)
	}
	role.Activities[0].Claimed = true
	next := *def
	next.StartAt = time.Now().Add(-time.Hour).Unix()
	if err := m.ReplaceActivities([]*pb.ActivityDefinition{&next}); err != nil {
		t.Fatal(err)
	}
	if err := m.syncActivities(context.Background(), 1, role, true); err != nil {
		t.Fatal(err)
	}
	a := role.Activities[0]
	if a.RoundStart != next.StartAt || a.Progress != 1 || a.Claimed || a.LastLoginDate == "" {
		t.Fatalf("round not reset: %+v", a)
	}
}
