package config

import "testing"

func TestGateValidateServerName(t *testing.T) {
	g := &Gate{ServerID: "s1", Listen: "0.0.0.0:8801", Path: "/ws", Protocol: "ws"}
	if err := g.validate(); err != nil {
		t.Fatal(err)
	}
	if g.ServerName != "s1" {
		t.Fatalf("serverName = %q", g.ServerName)
	}
}

func TestGatePublicURL(t *testing.T) {
	tests := []struct {
		name      string
		advertise string
		protocol  string
		want      string
	}{
		{name: "host port", advertise: "127.0.0.1:8801", protocol: "ws", want: "ws://127.0.0.1:8801/ws"},
		{name: "host port path", advertise: "127.0.0.1:8801/custom", protocol: "ws", want: "ws://127.0.0.1:8801/custom"},
		{name: "full url", advertise: "wss://game.example.com/ws", protocol: "wss", want: "wss://game.example.com/ws"},
		{name: "full url without path", advertise: "wss://game.example.com", protocol: "wss", want: "wss://game.example.com/ws"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := &Gate{Listen: "0.0.0.0:8801", Path: "/ws", Protocol: tt.protocol, Advertise: tt.advertise}
			if got := g.PublicURL(); got != tt.want {
				t.Fatalf("PublicURL() = %q, want %q", got, tt.want)
			}
		})
	}
}
