package config

import "testing"

func TestLoadChat(t *testing.T) {
	cfg, err := LoadChat("chat.yaml")
	if err != nil {
		t.Fatalf("load chat: %v", err)
	}
	if cfg.Listen == "" || cfg.Advertise == "" || cfg.ChatID == "" {
		t.Fatalf("listen/advertise/id not filled: %+v", cfg)
	}
	if cfg.Chat.MaxContentLen <= 0 || cfg.Chat.DefaultHistory <= 0 || cfg.Chat.MaxHistory < cfg.Chat.DefaultHistory {
		t.Fatalf("chat defaults invalid: %+v", cfg.Chat)
	}
}

func TestChatDataApplyDefaults(t *testing.T) {
	var d ChatData
	d.ApplyDefaults()
	if d.MaxContentLen != 500 || d.DefaultHistory != 20 || d.MaxHistory != 100 || d.Retention() != 30 {
		t.Fatalf("unexpected defaults: %+v", d)
	}

	zero := 0
	d = ChatData{DefaultHistory: 50, MaxHistory: 10, RetentionDays: &zero}
	d.ApplyDefaults()
	if d.MaxHistory != 50 {
		t.Fatalf("maxHistory should follow defaultHistory: %+v", d)
	}
	if d.Retention() != 0 {
		t.Fatalf("explicit 0 should disable TTL: %+v", d)
	}
	neg := -3
	d.RetentionDays = &neg
	if d.Retention() != 0 {
		t.Fatalf("negative retention should disable TTL: %+v", d)
	}
}
