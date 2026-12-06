package config

import "testing"

func TestLoadCenter(t *testing.T) {
	cfg, err := LoadCenter("center.yaml")
	if err != nil {
		t.Fatalf("load center: %v", err)
	}
	if cfg.Listen == "" || cfg.CenterID == "" || cfg.Advertise == "" {
		t.Fatalf("listen/id/advertise not filled: %+v", cfg)
	}
	if cfg.Client.DefaultPlatform == "" || cfg.Client.DefaultChannel == "" {
		t.Fatalf("client defaults not filled: %+v", cfg.Client)
	}
	if cfg.HTTP.MaxBodyBytes <= 0 || cfg.Cache.Prefix == "" || cfg.Cache.TTLSeconds <= 0 {
		t.Fatalf("http/cache defaults invalid: %+v", cfg)
	}
}

func TestCenterValidateBootstrapPair(t *testing.T) {
	cfg := &Center{
		ServerID: "1",
		Registry: Registry{Endpoints: []string{"127.0.0.1:2379"}},
		Mongo:    Mongo{URI: "mongodb://127.0.0.1:27017"},
		Redis:    Redis{Addr: "127.0.0.1:6379"},
		Admin:    CenterAdmin{JWTSecret: "secret", BootstrapUsername: "admin"},
	}
	if err := cfg.validate(); err == nil {
		t.Fatal("bootstrap username without password should fail")
	}
}

func TestCenterValidateRequiresRegistry(t *testing.T) {
	cfg := &Center{
		ServerID: "1",
		Mongo:    Mongo{URI: "mongodb://127.0.0.1:27017"},
		Redis:    Redis{Addr: "127.0.0.1:6379"},
		Admin:    CenterAdmin{JWTSecret: "secret"},
	}
	if err := cfg.validate(); err == nil {
		t.Fatal("missing registry.endpoints should fail")
	}
}
