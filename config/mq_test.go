package config

import "testing"

func TestMQApplyDefaults(t *testing.T) {
	var cfg MQ
	cfg.Validate()

	if cfg.Prefix != "mgame" {
		t.Fatalf("prefix = %q, want mgame", cfg.Prefix)
	}
	if cfg.ConnectTimeoutMs != 3000 || cfg.ReconnectWaitMs != 1000 || cfg.RequestTimeoutMs != 3000 {
		t.Fatalf("timeouts = %d/%d/%d", cfg.ConnectTimeoutMs, cfg.ReconnectWaitMs, cfg.RequestTimeoutMs)
	}
	if cfg.MaxReconnects != -1 {
		t.Fatalf("maxReconnects = %d, want -1", cfg.MaxReconnects)
	}
	if cfg.StreamReplicas != 1 {
		t.Fatalf("streamReplicas = %d, want 1", cfg.StreamReplicas)
	}
	if cfg.RPCWorkers != 8 || cfg.StreamMaxBytes != 256<<20 ||
		cfg.PushMaxAgeMs != 3600000 || cfg.GuildMaxAgeMs != 86400000 {
		t.Fatalf("mq runtime defaults = workers:%d bytes:%d pushAge:%d guildAge:%d",
			cfg.RPCWorkers, cfg.StreamMaxBytes, cfg.PushMaxAgeMs, cfg.GuildMaxAgeMs)
	}
	if cfg.Consumer.MaxDeliver != 10 || cfg.Consumer.AckWaitMs != 30000 ||
		cfg.Consumer.Batch != 64 || cfg.Consumer.ClaimIdleMs != 60000 {
		t.Fatalf("consumer defaults = %+v", cfg.Consumer)
	}
	if cfg.Active() {
		t.Fatal("empty MQ should not be active")
	}
}

func TestMQValidate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     MQ
		wantErr bool
	}{
		{
			name: "disabled without addrs",
			cfg:  MQ{},
		},
		{
			name:    "enabled without addrs",
			cfg:     MQ{Enabled: true},
			wantErr: true,
		},
		{
			name: "enabled with addrs",
			cfg: MQ{
				Enabled: true,
				Addrs:   []string{"127.0.0.1:4222"},
			},
		},
		{
			name: "empty address",
			cfg: MQ{
				Enabled: true,
				Addrs:   []string{" "},
			},
			wantErr: true,
		},
		{
			name: "invalid prefix wildcard",
			cfg: MQ{
				Enabled: true,
				Addrs:   []string{"127.0.0.1:4222"},
				Prefix:  "mgame.>",
			},
			wantErr: true,
		},
		{
			name: "token conflicts with user",
			cfg: MQ{
				Enabled: true,
				Addrs:   []string{"127.0.0.1:4222"},
				Token:   "t",
				User:    "u",
			},
			wantErr: true,
		},
		{
			name: "invalid tls pair",
			cfg: MQ{
				Enabled: true,
				Addrs:   []string{"127.0.0.1:4222"},
				TLS:     MQTLS{Enabled: true, CertFile: "client.crt"},
			},
			wantErr: true,
		},
		{
			name: "invalid max reconnect",
			cfg: MQ{
				Enabled:       true,
				Addrs:         []string{"127.0.0.1:4222"},
				MaxReconnects: -2,
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
