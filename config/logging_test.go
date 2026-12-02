package config

import "testing"

func TestLoggingDefaultsAndValidate(t *testing.T) {
	var logging Logging
	logging.ApplyDefaults()
	if logging.Format != "json" {
		t.Fatalf("format = %q", logging.Format)
	}
	if logging.File.MaxSizeMB != 100 || logging.File.MaxBackups != 10 || logging.File.MaxAgeDays != 7 {
		t.Fatalf("file defaults = %+v", logging.File)
	}
	if logging.Loki.BatchSize != 200 || logging.Loki.FlushIntervalMs != 1000 || logging.Loki.TimeoutMs != 3000 {
		t.Fatalf("loki defaults = %+v", logging.Loki)
	}
	if err := logging.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestLoggingValidateRejectsBadValues(t *testing.T) {
	tests := []Logging{
		{Format: "text"},
		{Format: "json", File: LogFileConfig{Enabled: true}},
		{Format: "json", Loki: LokiConfig{Enabled: true}},
		{Format: "json", Loki: LokiConfig{Enabled: true, URL: "ftp://example.com", BatchSize: 1, FlushIntervalMs: 1, TimeoutMs: 1}},
	}
	for i, logging := range tests {
		if err := logging.Validate(); err == nil {
			t.Fatalf("case %d should fail: %+v", i, logging)
		}
	}
}
