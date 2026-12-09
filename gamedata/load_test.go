package gamedata

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gogo/protobuf/proto"

	"github.com/zhenhuasu/mgame/gamedata/pb"
)

func TestLoadGeneratedTables(t *testing.T) {
	items, err := LoadItems(filepath.Join("..", "data", "generated", "items.pb"))
	if err != nil {
		t.Fatalf("load items: %v", err)
	}
	if err := ValidateItems(items); err != nil {
		t.Fatalf("validate items: %v", err)
	}
	tasks, err := LoadTasks(filepath.Join("..", "data", "generated", "tasks.pb"))
	if err != nil {
		t.Fatalf("load tasks: %v", err)
	}
	if err := ValidateTasks(tasks); err != nil {
		t.Fatalf("validate tasks: %v", err)
	}
	if err := ValidateTaskItems(items, tasks); err != nil {
		t.Fatalf("validate task items: %v", err)
	}
	activities, err := LoadActivities(filepath.Join("..", "data", "generated", "activities.pb"))
	if err != nil {
		t.Fatalf("load activities: %v", err)
	}
	if err := ValidateActivities(activities); err != nil {
		t.Fatalf("validate activities: %v", err)
	}
	payments, err := LoadPayments(filepath.Join("..", "data", "generated", "payments.pb"))
	if err != nil {
		t.Fatalf("load payments: %v", err)
	}
	if err := ValidatePayments(payments); err != nil {
		t.Fatalf("validate payments: %v", err)
	}
	if err := ValidatePaymentItems(items, payments); err != nil {
		t.Fatalf("validate payment items: %v", err)
	}
	if len(items.Items) != 3 || len(tasks.Tasks) != 3 || len(activities.Activities) != 4 || len(payments.Products) != 2 {
		t.Fatalf("unexpected counts: items=%d tasks=%d activities=%d payments=%d",
			len(items.Items), len(tasks.Tasks), len(activities.Activities), len(payments.Products))
	}
}

func TestLoadMissingAndCorrupt(t *testing.T) {
	if _, err := LoadItems(filepath.Join(t.TempDir(), "missing.pb")); err == nil {
		t.Fatal("expected missing file error")
	}
	path := filepath.Join(t.TempDir(), "bad.pb")
	if err := os.WriteFile(path, []byte{0xff, 0xff}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadItems(path); err == nil {
		t.Fatal("expected corrupt file error")
	}
}

func TestValidateTaskItemsRejectsUnknownItem(t *testing.T) {
	items := &pb.ItemTable{Items: []*pb.Item{{Id: 1, Name: "a"}}}
	tasks := &pb.TaskTable{Tasks: []*pb.Task{{
		Id:            "t",
		Name:          "T",
		ConditionType: "level",
		Target:        1,
		Rewards:       []*pb.Reward{{Type: 1, Id: 2, Count: 1}},
	}}}
	if err := ValidateTasks(tasks); err != nil {
		t.Fatalf("validate tasks: %v", err)
	}
	if err := ValidateTaskItems(items, tasks); err == nil {
		t.Fatal("expected unknown reward item error")
	}
}

func TestValidateTasksRejectsCycle(t *testing.T) {
	table := &pb.TaskTable{Tasks: []*pb.Task{
		{Id: "a", Name: "A", ConditionType: "level", Target: 1, PrevTaskId: "b", Rewards: []*pb.Reward{{Type: 1, Id: 1, Count: 1}}},
		{Id: "b", Name: "B", ConditionType: "level", Target: 1, PrevTaskId: "a", Rewards: []*pb.Reward{{Type: 1, Id: 1, Count: 1}}},
	}}
	if err := ValidateTasks(table); err == nil {
		t.Fatal("expected cycle error")
	}
}

func TestValidateItemsRejectsBadUsable(t *testing.T) {
	table := &pb.ItemTable{Items: []*pb.Item{{Id: 1, Name: "a", Usable: true}}}
	if err := ValidateItems(table); err == nil {
		t.Fatal("expected usable item effect error")
	}
}

func TestValidateActivitiesRejectsBadReward(t *testing.T) {
	table := &pb.ActivityTable{Activities: []*pb.Activity{{
		Id:            "a",
		Name:          "A",
		Schedule:      &pb.Schedule{Type: "fixed"},
		ConditionType: "level",
		Target:        1,
		Rewards:       []*pb.Reward{{Type: 9, Id: 1, Count: 1}},
	}}}
	if err := ValidateActivities(table); err == nil {
		t.Fatal("expected bad reward type error")
	}
}

func TestLoadRoundTrip(t *testing.T) {
	table := &pb.ItemTable{Version: 1, Items: []*pb.Item{{Id: 1, Name: "a"}}}
	data, err := proto.Marshal(table)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "items.pb")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadItems(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].Name != "a" {
		t.Fatalf("unexpected table: %+v", got)
	}
}
