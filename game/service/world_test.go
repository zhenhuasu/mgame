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

// TestWorldUnitsLockIDAndRallyLeave 验证新 LockID 锁定、结算兜底和集结离开解锁。
func TestWorldUnitsLockIDAndRallyLeave(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", WorldUnits: []model.RoleWorldUnit{
		{UnitID: 1001, Count: 50},
	}}
	m, _ := newWorldTestManager(role)
	ctx := context.Background()
	if err := m.LockWorldUnitsWithID(ctx, 1, role.ID, 0, "rally-lock-1", 99, []*pb.UnitStack{{UnitId: 1001, Count: 20}}); err != nil {
		t.Fatalf("lock by id: %v", err)
	}
	// 相同 LockID 重发应幂等，不重复扣减 Locked。
	if err := m.LockWorldUnitsWithID(ctx, 1, role.ID, 0, "rally-lock-1", 99, []*pb.UnitStack{{UnitId: 1001, Count: 20}}); err != nil {
		t.Fatalf("idempotent lock: %v", err)
	}
	if role.WorldUnits[0].Locked != 20 {
		t.Fatalf("locked=%d want 20", role.WorldUnits[0].Locked)
	}
	ev := &pb.WorldEvent{EventId: 9001, Type: pb.WorldEventType_WORLD_EVENT_RALLY_LEFT,
		LockId: "rally-lock-1", RallyId: 99}
	if err := m.ApplyWorldEvent(ctx, role.ID, ev); err != nil {
		t.Fatalf("apply rally left: %v", err)
	}
	if role.WorldUnits[0].Locked != 0 || len(role.WorldLocks) != 0 {
		t.Fatalf("lock not released: units=%+v locks=%+v", role.WorldUnits, role.WorldLocks)
	}
	// 再锁并使用不同 clientSeq 的 RETURN 事件，应回退按 LockID 结算。
	if err := m.LockWorldUnitsWithID(ctx, 1, role.ID, 555, "march-lock-2", 0, []*pb.UnitStack{{UnitId: 1001, Count: 10}}); err != nil {
		t.Fatal(err)
	}
	ret := &pb.WorldEvent{EventId: 9002, Type: pb.WorldEventType_WORLD_EVENT_RETURN,
		ClientSeq: 556, LockId: "march-lock-2",
		Return: &pb.WorldReturnResult{Survivors: []*pb.UnitStack{{UnitId: 1001, Count: 5}}}}
	if err := m.ApplyWorldEvent(ctx, role.ID, ret); err != nil {
		t.Fatalf("apply return by lock id: %v", err)
	}
	if len(role.WorldLocks) != 0 || role.WorldUnits[0].Count != 45 || role.WorldUnits[0].Locked != 0 {
		t.Fatalf("bad settle: units=%+v locks=%+v", role.WorldUnits, role.WorldLocks)
	}
}
