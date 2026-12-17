package service

import (
	"context"
	"testing"

	"github.com/zhenhuasu/mgame/game/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

func newWorldTestManager(role *model.Role) (*UserManager, *fakeUserRepo) {
	r := &fakeUserRepo{role: role}
	m := NewUserManager(NewRepos(r), nil, false, RoleRules{})
	ou := &OnlineUser{UID: 1, Account: role.Account, User: &model.User{Account: role.Account}}
	m.online.Put(ou)
	m.online.SetRole(ou, role)
	return m, r
}

func TestWorldUnitsLockAndReturn(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", WorldUnits: []model.RoleWorldUnit{
		{UnitID: 1001, Count: 100},
	}}
	m, _ := newWorldTestManager(role)

	if err := m.LockWorldUnits(context.Background(), 1, role.ID, 11, []*pb.UnitStack{{UnitId: 1001, Count: 40}}); err != nil {
		t.Fatalf("lock: %v", err)
	}
	if role.WorldUnits[0].Locked != 40 {
		t.Fatalf("locked=%d want 40", role.WorldUnits[0].Locked)
	}
	if len(role.WorldLocks) != 1 || role.WorldLocks[0].ClientSeq != 11 {
		t.Fatalf("locks=%+v", role.WorldLocks)
	}
	if err := m.LockWorldUnits(context.Background(), 1, role.ID, 12, []*pb.UnitStack{{UnitId: 1001, Count: 70}}); err == nil {
		t.Fatal("expected not enough units")
	}

	ev := &pb.WorldEvent{EventId: 1001,
		Type: pb.WorldEventType_WORLD_EVENT_RETURN, ClientSeq: 11,
		Return: &pb.WorldReturnResult{Survivors: []*pb.UnitStack{{UnitId: 1001, Count: 30}}},
	}
	if err := m.ApplyWorldEvent(context.Background(), role.ID, ev); err != nil {
		t.Fatalf("apply return: %v", err)
	}
	if err := m.ApplyWorldEvent(context.Background(), role.ID, ev); err != nil {
		t.Fatalf("duplicate return should be idempotent: %v", err)
	}
	if role.WorldUnits[0].Count != 90 || role.WorldUnits[0].Locked != 0 {
		t.Fatalf("units=%+v want count=90 locked=0", role.WorldUnits)
	}
	if len(role.WorldLocks) != 0 {
		t.Fatalf("locks=%+v want empty", role.WorldLocks)
	}
}

func TestWorldUnitsCollectGrantCurrency(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", WorldUnits: []model.RoleWorldUnit{
		{UnitID: 1001, Count: 100},
	}}
	m, repo := newWorldTestManager(role)
	if err := m.LockWorldUnits(context.Background(), 1, role.ID, 21, []*pb.UnitStack{{UnitId: 1001, Count: 10}}); err != nil {
		t.Fatal(err)
	}
	ev := &pb.WorldEvent{EventId: 2001,
		Type: pb.WorldEventType_WORLD_EVENT_COLLECT, ClientSeq: 21,
		Collect: &pb.WorldCollectResult{CurrencyId: 3001, Amount: 500},
	}
	if err := m.ApplyWorldEvent(context.Background(), role.ID, ev); err != nil {
		t.Fatal(err)
	}
	if err := m.ApplyWorldEvent(context.Background(), role.ID, ev); err != nil {
		t.Fatal(err)
	}
	if len(role.Currencies) != 1 || role.Currencies[0].CurrencyID != 3001 || role.Currencies[0].Count != 500 {
		t.Fatalf("currencies=%+v", role.Currencies)
	}
	if repo.role == nil || len(role.WorldLocks) != 1 {
		t.Fatalf("lock should remain until return")
	}
}

func TestWorldBattleRewardIdempotent(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r"}
	m, _ := newWorldTestManager(role)
	ev := &pb.WorldEvent{EventId: 5001, RoleId: 7,
		Type: pb.WorldEventType_WORLD_EVENT_BATTLE,
		Battle: &pb.WorldBattleResult{
			Winner: 1, RoleKills: 3,
			Rewards: []*pb.TaskReward{
				{Type: pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY, Id: 1, Count: 500},
			},
		},
	}
	if err := m.ApplyWorldEvent(context.Background(), role.ID, ev); err != nil {
		t.Fatal(err)
	}
	if err := m.ApplyWorldEvent(context.Background(), role.ID, ev); err != nil {
		t.Fatal(err)
	}
	if role.WorldKills != 3 {
		t.Fatalf("kills=%d want 3", role.WorldKills)
	}
	if len(role.Currencies) != 1 || role.Currencies[0].Count != 500 {
		t.Fatalf("currencies=%+v", role.Currencies)
	}
}
