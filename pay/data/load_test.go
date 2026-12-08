package data

import (
	"testing"

	"github.com/zhenhuasu/mgame/pay/model"
)

func TestLoadGeneratedPayments(t *testing.T) {
	products, err := Load("../../data/generated/payments.pb")
	if err != nil {
		t.Fatal(err)
	}
	if len(products) == 0 {
		t.Fatal("expected products")
	}
	seen := map[string]bool{}
	for _, p := range products {
		if p.ID == "" || p.Name == "" {
			t.Fatalf("invalid product: %+v", p)
		}
		if seen[p.ID] {
			t.Fatalf("duplicate product id %q", p.ID)
		}
		seen[p.ID] = true
	}
}

func TestValidateRejectsUnknownType(t *testing.T) {
	if err := Validate([]model.Product{{ID: "x", Name: "x", Type: "unknown", AppleProductID: "a", Rewards: []model.Reward{{Type: 2, ID: 1, Count: 1}}}}); err == nil {
		t.Fatal("expected validation error")
	}
}
