package service

import (
	"context"
	"testing"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
)

func newItemTestManager(t *testing.T, role *model.Role, defs []*datapb.Item) (*UserManager, *fakeUserRepo) {
	t.Helper()
	r := &fakeUserRepo{role: role}
	m := NewUserManager(NewRepos(r), nil, false, RoleRules{ExpBase: 100, PowerPerLevel: 100, MaxLevel: 100})
	m.online.Put(&OnlineUser{UID: 1, Account: "a", User: &model.User{Account: "a", OnlineRole: role}})
	e, err := NewItemEngine(defs, NewExpItemEffect(m.GainExp))
	if err != nil {
		t.Fatalf("new item engine: %v", err)
	}
	m.SetItemEngine(e)
	m.SetTaskRewardGranter(m)
	return m, r
}

func TestReplaceDataSwapsEngines(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Items: []model.RoleItem{{ItemID: 1001, Count: 1}}}
	m, _ := newItemTestManager(t, role, []*datapb.Item{{Id: 1001, Name: "old"}})
	taskEngine, err := NewTaskEngine(nil)
	if err != nil {
		t.Fatal(err)
	}
	itemEngine, err := NewItemEngine([]*datapb.Item{{Id: 1001, Name: "new"}}, NewExpItemEffect(m.GainExp))
	if err != nil {
		t.Fatal(err)
	}
	m.ReplaceData(taskEngine, itemEngine)

	items, _, err := m.ListItems(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Def.Name != "new" {
		t.Fatalf("items=%+v, want new definition", items)
	}
}

func TestNewItemEngineRejectsInvalidDefs(t *testing.T) {
	eff := NewExpItemEffect(func(context.Context, int64, int64) (*model.Role, int, error) {
		return &model.Role{}, 0, nil
	})
	cases := map[string][]*datapb.Item{
		"zero id":        {{Id: 0}},
		"duplicate id":   {{Id: 1}, {Id: 1}},
		"usable no type": {{Id: 1, Usable: true, EffectValue: 1}},
		"unknown type":   {{Id: 1, Usable: true, EffectType: string(gamedata.ItemEffectType("buff")), EffectValue: 1}},
		"zero value":     {{Id: 1, Usable: true, EffectType: string(gamedata.ItemEffectTypeExp)}},
	}
	for name, defs := range cases {
		if _, err := NewItemEngine(defs, eff); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if _, err := NewItemEngine(nil, eff, eff); err == nil {
		t.Errorf("duplicate effect: expected error")
	}
}

func TestUseItemExpLevelsUpAndPersists(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Name: "r", Level: 1, Items: []model.RoleItem{{ItemID: 1001, Count: 2}}}
	m, r := newItemTestManager(t, role, []*datapb.Item{
		{Id: 1001, Name: "exp", Usable: true, EffectType: string(gamedata.ItemEffectTypeExp), EffectValue: 500},
	})

	res, err := m.UseItem(context.Background(), 1, 1001, 1)
	if err != nil {
		t.Fatal(err)
	}
	if res.Remaining != 1 || res.GainedExp != 500 || res.NewLevel != 3 {
		t.Fatalf("res remaining=%d exp=%d level=%d", res.Remaining, res.GainedExp, res.NewLevel)
	}
	if r.role.Level != 3 || len(r.role.Items) != 1 || r.role.Items[0].Count != 1 {
		t.Fatalf("persisted level=%d items=%+v", r.role.Level, r.role.Items)
	}

	res, err = m.UseItem(context.Background(), 1, 1001, 1)
	if err != nil {
		t.Fatal(err)
	}
	if res.Remaining != 0 || len(r.role.Items) != 0 {
		t.Fatalf("after last use remaining=%d items=%+v", res.Remaining, r.role.Items)
	}
}

func TestUseItemErrors(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Items: []model.RoleItem{{ItemID: 1002, Count: 1}}}
	m, _ := newItemTestManager(t, role, []*datapb.Item{
		{Id: 1001, Usable: true, EffectType: string(gamedata.ItemEffectTypeExp), EffectValue: 100},
		{Id: 1002, Usable: false},
	})

	if _, err := m.UseItem(context.Background(), 1, 9999, 1); err != ErrItemUnknown {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := m.UseItem(context.Background(), 1, 1002, 1); err != ErrItemNotUsable {
		t.Fatalf("not usable: %v", err)
	}
	if _, err := m.UseItem(context.Background(), 1, 1001, 1); err != ErrGoodsNotEnough {
		t.Fatalf("not enough: %v", err)
	}
	if _, err := m.UseItem(context.Background(), 2, 1001, 1); err == nil {
		t.Fatalf("offline: expected error")
	}
}

func TestGrantTaskRewardBatchesInventory(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a"}
	m, r := newItemTestManager(t, role, []*datapb.Item{{Id: 1001, Name: "exp"}})

	rewards := []model.TaskReward{
		{Type: model.GoodsItem, ID: 1001, Count: 3},
		{Type: model.GoodsCurrency, ID: 1, Count: 100},
	}
	if err := m.GrantTaskReward(context.Background(), 1, role, &datapb.Task{}, rewards); err != nil {
		t.Fatal(err)
	}
	if len(r.role.Items) != 1 || r.role.Items[0].Count != 3 {
		t.Fatalf("items=%+v", r.role.Items)
	}
	if len(r.role.Currencies) != 1 || r.role.Currencies[0].Count != 100 {
		t.Fatalf("currencies=%+v", r.role.Currencies)
	}

	if err := m.GrantTaskReward(context.Background(), 1, role, &datapb.Task{}, []model.TaskReward{
		{Type: model.GoodsItem, ID: 9999, Count: 1},
	}); err == nil {
		t.Fatalf("unknown reward item: expected error")
	}
	if len(r.role.Items) != 1 || r.role.Items[0].Count != 3 {
		t.Fatalf("rollback items=%+v", r.role.Items)
	}
}

func TestGrantGoodsByUID(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a"}
	m, r := newItemTestManager(t, role, []*datapb.Item{{Id: 1001, Name: "exp"}})
	rewards := []model.TaskReward{
		{Type: model.GoodsItem, ID: 1001, Count: 2},
		{Type: model.GoodsCurrency, ID: 1, Count: 30},
	}
	if err := m.GrantGoods(context.Background(), 1, rewards); err != nil {
		t.Fatal(err)
	}
	if len(r.role.Items) != 1 || r.role.Items[0].Count != 2 {
		t.Fatalf("items=%+v", r.role.Items)
	}
	if len(r.role.Currencies) != 1 || r.role.Currencies[0].Count != 30 {
		t.Fatalf("currencies=%+v", r.role.Currencies)
	}
	if err := m.GrantGoods(context.Background(), 2, rewards); err == nil {
		t.Fatal("offline uid: expected error")
	}
	if err := m.GrantGoods(context.Background(), 1, []model.TaskReward{
		{Type: model.GoodsItem, ID: 1001, Count: 0},
	}); err == nil {
		t.Fatal("zero count: expected error")
	}
	if len(r.role.Items) != 1 || r.role.Items[0].Count != 2 {
		t.Fatalf("rollback items=%+v", r.role.Items)
	}
}

func TestClaimTaskRewardGrantsInventory(t *testing.T) {
	role := &model.Role{ID: 7, Account: "a", Level: 1}
	m, r := newItemTestManager(t, role, []*datapb.Item{{Id: 1001, Name: "exp"}})
	te, err := NewTaskEngine([]*datapb.Task{{
		Id: 1, Name: "t1", ConditionType: string(gamedata.TaskConditionTypeLevel), Target: 1,
		Rewards: []*datapb.Reward{
			{Type: int32(gamedata.RewardTypeItem), Id: 1001, Count: 2},
			{Type: int32(gamedata.RewardTypeCurrency), Id: 1, Count: 50},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	m.SetTaskEngine(te)
	if err := m.syncTasks(context.Background(), 1, role, false); err != nil {
		t.Fatal(err)
	}

	view, rewards, err := m.ClaimTaskReward(context.Background(), 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if view == nil || view.Task.Status != model.TaskRewarded || len(rewards) != 2 {
		t.Fatalf("view=%+v rewards=%+v", view, rewards)
	}
	if len(r.role.Items) != 1 || r.role.Items[0].Count != 2 ||
		len(r.role.Currencies) != 1 || r.role.Currencies[0].Count != 50 {
		t.Fatalf("items=%+v currencies=%+v", r.role.Items, r.role.Currencies)
	}

	if _, _, err := m.ClaimTaskReward(context.Background(), 1, 1); err == nil {
		t.Fatalf("duplicate claim: expected error")
	}
}
