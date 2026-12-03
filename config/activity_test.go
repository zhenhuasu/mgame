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
	if cfg.Data.ActivitiesFile == "" {
		t.Fatal("activitiesFile not filled")
	}
}
