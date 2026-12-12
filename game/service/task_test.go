package service

import (
	"context"
	"testing"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
)

func testRewards() []*datapb.Reward {
	return []*datapb.Reward{
		{Type: int32(gamedata.RewardTypeItem), Id: 1001, Count: 5},
		{Type: int32(gamedata.RewardTypeCurrency), Id: 1, Count: 100},
	}
}

func testTaskDefs() []*datapb.Task {
	return []*datapb.Task{
		{Id: 1, Name: "踏上旅途", ConditionType: string(gamedata.TaskConditionTypeLevel), Target: 1, Rewards: testRewards()},
		{Id: 5, Name: "初出茅庐", ConditionType: string(gamedata.TaskConditionTypeLevel), Target: 5, Rewards: testRewards(), PrevTaskId: 1},
	}
}

func TestTaskEngineSyncAndApply(t *testing.T) {
	e, err := NewTaskEngine(testTaskDefs())
	if err != nil {
		t.Fatal(err)
	}

	role := &model.Role{ID: 7, Level: 1}
	events := e.Sync(role)
	if len(events) != 2 {
		t.Fatalf("sync events=%d want 2: %+v", len(events), events)
	}
	if role.Tasks[0].TaskID != 1 || role.Tasks[0].Status != model.TaskCompleted {
		t.Fatalf("level_1 state=%+v", role.Tasks[0])
	}
	if role.Tasks[1].TaskID != 5 || role.Tasks[1].Status != model.TaskInProgress || role.Tasks[1].Progress != 1 {
		t.Fatalf("level_5 state=%+v", role.Tasks[1])
	}

	events = e.Apply(role, TaskEvent{Kind: TaskEventLevel, Value: 5})
	if len(events) != 1 || events[0].Change != TaskChangeCompleted || events[0].Def.Id != 5 {
		t.Fatalf("apply events=%+v", events)
	}
	if role.Tasks[1].Status != model.TaskCompleted || role.Tasks[1].Progress != 5 {
		t.Fatalf("level_5 after apply=%+v", role.Tasks[1])
	}

	views := e.Views(role)
	if len(views) != 2 || views[0].Def.Id != 1 || views[1].Def.Id != 5 {
		t.Fatalf("views=%+v", views)
	}
}

func TestListTasksPersistsRemovedDefinitions(t *testing.T) {
	role := &model.Role{
		ID:      7,
		Account: "a",
		Name:    "r",
		Level:   1,
		Tasks:   []model.RoleTask{{TaskID: 99, Status: model.TaskCompleted}},
	}
	r := &fakeUserRepo{role: role}
	m := NewUserManager(NewRepos(r), nil, false, RoleRules{ExpBase: 100, PowerPerLevel: 100, MaxLevel: 100})
	m.online.Put(&OnlineUser{UID: 1, Account: "a", User: &model.User{Account: "a", OnlineRole: role}})
	e, err := NewTaskEngine(nil)
	if err != nil {
		t.Fatal(err)
	}
	m.SetTaskEngine(e)

	views, err := m.ListTasks(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 0 {
		t.Fatalf("views=%+v, want empty", views)
	}
	if len(r.role.Tasks) != 0 {
		t.Fatalf("persisted tasks=%+v, want empty", r.role.Tasks)
	}
}

func TestTaskEngineRejectsBadConfig(t *testing.T) {
	if _, err := NewTaskEngine([]*datapb.Task{
		{Id: 1, ConditionType: "unknown", Target: 1, Rewards: testRewards()},
	}); err == nil {
		t.Fatal("want unsupported condition error")
	}
	if _, err := NewTaskEngine([]*datapb.Task{
		{Id: 1, ConditionType: string(gamedata.TaskConditionTypeLevel), Target: 1, Rewards: testRewards()},
		{Id: 2, ConditionType: string(gamedata.TaskConditionTypeLevel), Target: 2, Rewards: testRewards(), PrevTaskId: 1},
		{Id: 1, ConditionType: string(gamedata.TaskConditionTypeLevel), Target: 3, Rewards: testRewards()},
	}); err == nil {
		t.Fatal("want duplicate id error")
	}
	if _, err := NewTaskEngine([]*datapb.Task{
		{Id: 1, ConditionType: string(gamedata.TaskConditionTypeLevel), Target: 1, Rewards: []*datapb.Reward{{Type: int32(gamedata.RewardTypeItem), Id: 1, Count: 0}}},
	}); err == nil {
		t.Fatal("want invalid reward count error")
	}
}

type fakeTaskNotifier struct {
	events []TaskChangeEvent
}

func (f *fakeTaskNotifier) TaskChanged(_ int64, ev TaskChangeEvent) {
	f.events = append(f.events, ev)
}

type fakeTaskHook struct {
	completed []int64
}

func (f *fakeTaskHook) TaskCompleted(_ int64, _ *model.Role, ev TaskChangeEvent) {
	f.completed = append(f.completed, ev.Def.Id)
}

type fakeRewardGranter struct {
	calls   int
	uid     int64
	taskID  int64
	rewards []model.TaskReward
}

func (f *fakeRewardGranter) GrantTaskReward(_ context.Context, uid int64, _ *model.Role,
	def *datapb.Task, rewards []model.TaskReward) error {
	f.calls++
	f.uid = uid
	f.taskID = def.Id
	f.rewards = rewards
	return nil
}

func TestClaimTaskRewardCallsGranter(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", Level: 1}
	r := &fakeUserRepo{role: role}
	m := NewUserManager(NewRepos(r), nil, false, RoleRules{ExpBase: 100, PowerPerLevel: 100, MaxLevel: 100})
	e, err := NewTaskEngine(testTaskDefs())
	if err != nil {
		t.Fatal(err)
	}
	m.SetTaskEngine(e)
	n := &fakeTaskNotifier{}
	m.SetTaskNotifier(n)
	hook := &fakeTaskHook{}
	m.AddTaskCompletionHook(hook)
	granter := &fakeRewardGranter{}
	m.SetTaskRewardGranter(granter)

	ctx := context.Background()
	if _, _, err := m.Login(ctx, nil, 1, "a", "", ""); err != nil {
		t.Fatal(err)
	}
	got, err := m.EnterGame(ctx, 1, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tasks) != 2 || got.Tasks[0].Status != model.TaskCompleted {
		t.Fatalf("enter tasks=%+v", got.Tasks)
	}

	view, rewards, err := m.ClaimTaskReward(ctx, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rewards) != 2 || rewards[0].Type != model.RewardTypeItem || rewards[0].ID != 1001 || rewards[0].Count != 5 {
		t.Fatalf("claim rewards=%+v", rewards)
	}
	if view == nil || view.Task.Status != model.TaskRewarded {
		t.Fatalf("claim view=%+v", view)
	}
	if got.Level != 1 {
		t.Fatalf("claim should not grant exp, level=%d", got.Level)
	}
	if got.Tasks[1].Status != model.TaskInProgress {
		t.Fatalf("level_5 should stay locked without exp, got %+v", got.Tasks[1])
	}
	if len(hook.completed) != 1 || hook.completed[0] != 1 {
		t.Fatalf("hook completed=%+v", hook.completed)
	}
	if granter.calls != 1 || granter.uid != 1 || granter.taskID != 1 || len(granter.rewards) != 2 {
		t.Fatalf("granter calls=%d uid=%d task=%d rewards=%+v",
			granter.calls, granter.uid, granter.taskID, granter.rewards)
	}
	if len(n.events) == 0 {
		t.Fatal("want task change notifications")
	}

	if _, _, err := m.ClaimTaskReward(ctx, 1, 1); err == nil {
		t.Fatal("want duplicate claim error")
	}
}
