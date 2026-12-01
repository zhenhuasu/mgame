package config

import "testing"

func TestLoadMail(t *testing.T) {
	cfg, err := LoadMail("mail.yaml")
	if err != nil {
		t.Fatalf("load mail: %v", err)
	}
	if cfg.Listen == "" || cfg.Advertise == "" || cfg.MailID == "" {
		t.Fatalf("listen/advertise/id not filled: %+v", cfg)
	}
	if cfg.Mail.MaxTitleLen <= 0 || cfg.Mail.MaxContentLen <= 0 || cfg.Mail.MaxAttachments <= 0 {
		t.Fatalf("mail limits invalid: %+v", cfg.Mail)
	}
	if cfg.Mail.DefaultPageSize <= 0 || cfg.Mail.MaxPageSize < cfg.Mail.DefaultPageSize {
		t.Fatalf("mail page invalid: %+v", cfg.Mail)
	}
	if cfg.Mail.BatchSize <= 0 || cfg.Mail.RolesCollection == "" {
		t.Fatalf("mail distribution invalid: %+v", cfg.Mail)
	}
}

func TestMailDataApplyDefaults(t *testing.T) {
	var d MailData
	d.ApplyDefaults()
	if d.MaxTitleLen != 100 || d.MaxContentLen != 2000 || d.MaxAttachments != 20 {
		t.Fatalf("unexpected size defaults: %+v", d)
	}
	if d.DefaultPageSize != 20 || d.MaxPageSize != 100 || d.ExpireDays() != 30 {
		t.Fatalf("unexpected page/expire defaults: %+v", d)
	}
	if d.BatchSize != 200 || d.RolesCollection != "roles" {
		t.Fatalf("unexpected distribution defaults: %+v", d)
	}

	zero := 0
	d = MailData{DefaultPageSize: 80, MaxPageSize: 10, DefaultExpireDays: &zero}
	d.ApplyDefaults()
	if d.MaxPageSize != 80 {
		t.Fatalf("maxPageSize should follow defaultPageSize: %+v", d)
	}
	if d.ExpireDays() != 0 {
		t.Fatalf("explicit 0 should disable expiry: %+v", d)
	}
	neg := -1
	d.DefaultExpireDays = &neg
	d.ApplyDefaults()
	if d.ExpireDays() != 0 {
		t.Fatalf("negative expire should clamp to 0: %+v", d)
	}
}
