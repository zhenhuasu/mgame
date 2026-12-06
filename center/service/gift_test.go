package service

import (
	"errors"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/center/model"
)

func TestValidateGift(t *testing.T) {
	start := time.Now()
	end := start.Add(time.Hour)
	g := &model.GiftPack{Code: "NEWBIE", Name: "Newbie", Rewards: []model.Reward{{Type: "currency", ID: 1, Count: 10}}, StartAt: &start, EndAt: &end}
	if err := validateGift(g); err != nil {
		t.Fatal(err)
	}
	if g.Status != model.GiftStatusDraft {
		t.Fatalf("default gift status = %q", g.Status)
	}
	g.StartAt = &end
	g.EndAt = &start
	if err := validateGift(g); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("bad time range should fail, got %v", err)
	}
}
