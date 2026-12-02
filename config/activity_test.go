package config

import "testing"

func TestLoadActivity(t *testing.T) {
	cfg, err := LoadActivity("activity.yaml")
	if err != nil {
		t.Fatalf("load activity: %v", err)
	}
	if cfg.Listen == "" || cfg.Advertise == "" || cfg.ActivityID == "" {
		t.Fatalf("listen/advertise/id not filled: %+v", cfg)
	}
	if len(cfg.Data.Activities) != 4 {
		t.Fatalf("activities = %d, want 4", len(cfg.Data.Activities))
	}
}

func TestActivityDataValidate(t *testing.T) {
	valid := ActivityData{Activities: []ActivityConfig{{
		ID: "a", Name: "A", StartAt: "2026-01-01T00:00:00Z", EndAt: "2026-01-02T00:00:00Z",
		ConditionType: "level", Target: 1,
		Rewards: []TaskRewardConfig{{Type: "item", ID: 1, Count: 1}},
	}}}
	if err := valid.validate(); err != nil {
		t.Fatalf("valid activity rejected: %v", err)
	}
	tests := []struct {
		name string
		in   ActivityData
	}{
		{"dup", ActivityData{Activities: []ActivityConfig{
			valid.Activities[0], valid.Activities[0],
		}}},
		{"time", ActivityData{Activities: []ActivityConfig{{
			ID: "a", Name: "A", StartAt: "bad", EndAt: "2026-01-02T00:00:00Z",
			ConditionType: "level", Target: 1,
			Rewards: []TaskRewardConfig{{Type: "item", ID: 1, Count: 1}},
		}}}},
		{"condition", ActivityData{Activities: []ActivityConfig{{
			ID: "a", Name: "A", StartAt: "2026-01-01T00:00:00Z", EndAt: "2026-01-02T00:00:00Z",
			ConditionType: "kill", Target: 1,
			Rewards: []TaskRewardConfig{{Type: "item", ID: 1, Count: 1}},
		}}}},
		{"reward", ActivityData{Activities: []ActivityConfig{{
			ID: "a", Name: "A", StartAt: "2026-01-01T00:00:00Z", EndAt: "2026-01-02T00:00:00Z",
			ConditionType: "login", Target: 1,
			Rewards: []TaskRewardConfig{{Type: "exp", ID: 1, Count: 1}},
		}}}},
	}
	for _, tt := range tests {
		if err := tt.in.validate(); err == nil {
			t.Fatalf("%s: expected error", tt.name)
		}
	}
}

func TestActivityScheduleValidate(t *testing.T) {
	rewards := []TaskRewardConfig{{Type: "item", ID: 1, Count: 1}}
	valid := []ActivityConfig{
		{ID: "fixed", Name: "F", Schedule: &ScheduleConfig{Type: "fixed", StartAt: "2026-01-01T00:00:00Z", EndAt: "2026-01-02T00:00:00Z"}, ConditionType: "level", Target: 1, Rewards: rewards},
		{ID: "range", Name: "R", Schedule: &ScheduleConfig{Type: "weekly_range", StartWeekday: 1, EndWeekday: 5}, ConditionType: "level", Target: 1, Rewards: rewards},
		{ID: "daily", Name: "D", Schedule: &ScheduleConfig{Type: "weekly_daily", Weekdays: []int{1, 3, 5}, StartTime: "20:00:00", EndTime: "22:00:00"}, ConditionType: "level", Target: 1, Rewards: rewards},
		{ID: "cycle", Name: "C", Schedule: &ScheduleConfig{Type: "cycle", DurationDays: 3, IntervalDays: 4}, ConditionType: "level", Target: 1, Rewards: rewards},
	}
	for _, a := range valid {
		if err := (&ActivityData{Activities: []ActivityConfig{a}}).validate(); err != nil {
			t.Fatalf("%s rejected: %v", a.ID, err)
		}
	}
	invalid := []ActivityConfig{
		{ID: "badtype", Name: "B", Schedule: &ScheduleConfig{Type: "cron"}, ConditionType: "level", Target: 1, Rewards: rewards},
		{ID: "both", Name: "B", StartAt: "2026-01-01T00:00:00Z", EndAt: "2026-01-02T00:00:00Z", Schedule: &ScheduleConfig{Type: "cycle", DurationDays: 1}, ConditionType: "level", Target: 1, Rewards: rewards},
		{ID: "dailyorder", Name: "B", Schedule: &ScheduleConfig{Type: "weekly_daily", Weekdays: []int{1}, StartTime: "22:00:00", EndTime: "20:00:00"}, ConditionType: "level", Target: 1, Rewards: rewards},
		{ID: "cyclezero", Name: "B", Schedule: &ScheduleConfig{Type: "cycle", DurationDays: 0}, ConditionType: "level", Target: 1, Rewards: rewards},
	}
	for _, a := range invalid {
		if err := (&ActivityData{Activities: []ActivityConfig{a}}).validate(); err == nil {
			t.Fatalf("%s expected error", a.ID)
		}
	}
}
