package config

import "testing"

func TestMetricsDefaultsAndValidate(t *testing.T) {
	m := Metrics{Enabled: true, Listen: ":9100"}
	m.ApplyDefaults()
	if m.Path != "/metrics" {
		t.Fatalf("path = %q, want /metrics", m.Path)
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}

	m = Metrics{Enabled: true}
	if err := m.Validate(); err == nil {
		t.Fatal("expected missing listen error")
	}
}
