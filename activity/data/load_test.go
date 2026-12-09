package data

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gogo/protobuf/proto"

	"github.com/zhenhuasu/mgame/activity/model"
	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
)

func TestLoadGeneratedActivities(t *testing.T) {
	defs, err := Load(filepath.Join("..", "..", "data", "generated", "activities.pb"))
	if err != nil {
		t.Fatalf("load activities: %v", err)
	}
	if len(defs) != 4 {
		t.Fatalf("activities = %d, want 4", len(defs))
	}
	byID := make(map[string]model.Definition, len(defs))
	for _, def := range defs {
		byID[def.ID] = def
	}
	fixed := byID["level_10"]
	if fixed.Schedule.Type != model.ScheduleFixed || fixed.StartAt.IsZero() || fixed.EndAt.IsZero() {
		t.Fatalf("fixed activity not parsed: %+v", fixed)
	}
	if len(fixed.Rewards) != 2 || fixed.Rewards[0].Type != gamedata.RewardTypeItem {
		t.Fatalf("fixed rewards not parsed: %+v", fixed.Rewards)
	}
	daily := byID["daily_login"]
	if daily.Schedule.Type != model.ScheduleWeeklyDaily {
		t.Fatalf("daily schedule type = %q", daily.Schedule.Type)
	}
	if daily.Schedule.StartSecond != 20*3600 || daily.Schedule.EndSecond != 22*3600 {
		t.Fatalf("daily clock = %d..%d", daily.Schedule.StartSecond, daily.Schedule.EndSecond)
	}
	if len(daily.Rewards) != 1 || daily.Rewards[0].Type != gamedata.RewardTypeCurrency {
		t.Fatalf("daily rewards not parsed: %+v", daily.Rewards)
	}
}

func TestLoadRejectsInvalidSchedule(t *testing.T) {
	table := &datapb.ActivityTable{Activities: []*datapb.Activity{{
		Id:            "bad",
		Name:          "Bad",
		Schedule:      &datapb.Schedule{Type: "cron"},
		ConditionType: "level",
		Target:        1,
		Rewards:       []*datapb.Reward{{Type: 1, Id: 1, Count: 1}},
	}}}
	data, err := proto.Marshal(table)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "activities.pb")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected invalid schedule error")
	}
}
