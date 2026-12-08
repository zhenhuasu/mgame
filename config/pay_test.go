package config

import "testing"

func TestLoadPay(t *testing.T) {
	cfg, err := LoadPay("pay.yaml")
	if err != nil {
		t.Fatalf("load pay: %v", err)
	}
	if cfg.Listen == "" || cfg.HTTPListen == "" || cfg.Advertise == "" || cfg.PayID == "" {
		t.Fatalf("listen/advertise/id not filled: %+v", cfg)
	}
	if cfg.Data.ProductsFile == "" {
		t.Fatal("productsFile not filled")
	}
	if cfg.Order.ExpireSeconds <= 0 || cfg.Order.DeliverTimeoutMs <= 0 {
		t.Fatalf("order defaults invalid: %+v", cfg.Order)
	}
}
