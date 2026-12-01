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
	if len(cfg.Data.Activities) != 2 {
		t.Fatalf("activities = %d, want 2", len(cfg.Data.Activities))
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
