package data

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gogo/protobuf/proto"

	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
)

func TestLoadGeneratedTables(t *testing.T) {
	d, err := Load(
		filepath.Join("..", "..", "data", "generated", "items.pb"),
		filepath.Join("..", "..", "data", "generated", "tasks.pb"),
	)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(d.Items) != 3 || len(d.Tasks) != 3 {
		t.Fatalf("items=%d tasks=%d, want 3/3", len(d.Items), len(d.Tasks))
	}
	if d.Items[0].ID == 0 || d.Items[0].Name == "" {
		t.Fatalf("item not converted: %+v", d.Items[0])
	}
	if d.Tasks[0].ID == "" || len(d.Tasks[0].Rewards) == 0 {
		t.Fatalf("task not converted: %+v", d.Tasks[0])
	}
}

func TestLoadRejectsTaskRewardMissingItem(t *testing.T) {
	items := &datapb.ItemTable{Items: []*datapb.Item{{Id: 1, Name: "a"}}}
	tasks := &datapb.TaskTable{Tasks: []*datapb.Task{{
		Id:            "t",
		Name:          "T",
		ConditionType: "level",
		Target:        1,
		Rewards:       []*datapb.Reward{{Type: 1, Id: 2, Count: 1}},
	}}}
	itemsPath, tasksPath := writeTables(t, items, tasks)
	if _, err := Load(itemsPath, tasksPath); err == nil {
		t.Fatal("expected unknown task reward item error")
	}
}

func writeTables(t *testing.T, items *datapb.ItemTable, tasks *datapb.TaskTable) (string, string) {
	t.Helper()
	dir := t.TempDir()
	itemsPath := filepath.Join(dir, "items.pb")
	tasksPath := filepath.Join(dir, "tasks.pb")
	writeProto(t, itemsPath, items)
	writeProto(t, tasksPath, tasks)
	return itemsPath, tasksPath
}

func writeProto(t *testing.T, path string, msg proto.Message) {
	t.Helper()
	raw, err := proto.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}
