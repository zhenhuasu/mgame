package service

import (
	"errors"
	"testing"

	"github.com/zhenhuasu/mgame/center/model"
)

func TestValidateActivity(t *testing.T) {
	a := &model.ActivityConfig{
		ActivityID: "level_10", Name: "Level 10", ConditionType: "level", Target: 10,
		Schedule: model.ActivitySchedule{Type: "fixed"},
		Rewards:  []model.Reward{{Type: "item", ID: 1001, Count: 1}},
	}
	if err := validateActivity(a); err != nil {
		t.Fatal(err)
	}
	if a.Status != model.ActivityStatusDraft {
		t.Fatalf("default activity status = %q", a.Status)
	}
	a.Rewards[0].Type = "gold"
	if err := validateActivity(a); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("bad reward should fail, got %v", err)
	}
}
