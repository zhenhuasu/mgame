package discovery

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/core/registry"
)

func registerGate(t *testing.T, reg *registry.Static, serverID, id, addr string, meta map[string]string) registry.Registration {
	t.Helper()
	r, err := reg.Register(context.Background(), registry.Instance{
		Service:  registry.ServiceGate,
		ServerID: serverID,
		ID:       id,
		Addr:     addr,
		Meta:     meta,
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDirectoryGroupingAndConsistentHash(t *testing.T) {
	reg := registry.NewStatic()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	registerGate(t, reg, "s1", "g1", "ws://127.0.0.1:8801/ws", map[string]string{
		"protocol": "ws", "path": "/ws", "server_name": "一区",
	})
	registerGate(t, reg, "s1", "g2", "ws://127.0.0.1:8811/ws", map[string]string{
		"protocol": "ws", "path": "/ws", "server_name": "一区",
	})
	registerGate(t, reg, "s2", "g3", "wss://127.0.0.1:8802/ws", map[string]string{
		"protocol": "wss", "path": "/ws", "server_name": "二区",
	})

	d := NewDirectory(reg)
	if err := d.Start(ctx); err != nil {
		t.Fatal(err)
	}
	servers := d.Servers()
	if len(servers) != 2 {
		t.Fatalf("servers = %d, want 2", len(servers))
	}
	if servers[0].ServerID != "s1" || servers[0].Name != "一区" || len(servers[0].Gates) != 2 {
		t.Fatalf("unexpected s1: %+v", servers[0])
	}
	if servers[0].Status != StatusOpen || servers[0].Recommended || servers[0].OpenAt != nil {
		t.Fatalf("unexpected s1 defaults: %+v", servers[0])
	}

	first, ok := d.Pick("s1", "1.2.3.4")
	if !ok {
		t.Fatal("pick s1 failed")
	}
	for i := 0; i < 20; i++ {
		got, ok := d.Pick("s1", "1.2.3.4")
		if !ok || got.ID != first.ID {
			t.Fatalf("pick changed: %+v -> %+v", first, got)
		}
	}

	seen := map[string]bool{}
	for i := 0; i < 2000; i++ {
		ip := fmt.Sprintf("10.%d.%d.%d", i/65536%256, i/256%256, i%256)
		got, ok := d.Pick("s1", ip)
		if !ok {
			t.Fatal("pick failed")
		}
		seen[got.ID] = true
	}
	if !seen["g1"] || !seen["g2"] {
		t.Fatalf("distribution missing gates: %+v", seen)
	}
}

func TestDirectoryMinimalRemap(t *testing.T) {
	reg := registry.NewStatic()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	registerGate(t, reg, "s1", "g1", "127.0.0.1:8801", map[string]string{"protocol": "ws", "path": "/ws"})
	registerGate(t, reg, "s1", "g2", "127.0.0.1:8802", map[string]string{"protocol": "ws", "path": "/ws"})
	remove := registerGate(t, reg, "s1", "g3", "127.0.0.1:8803", map[string]string{"protocol": "ws", "path": "/ws"})

	d := NewDirectory(reg)
	if err := d.Start(ctx); err != nil {
		t.Fatal(err)
	}

	before := make(map[string]Gate)
	for i := 0; i < 500; i++ {
		ip := fmt.Sprintf("192.168.0.%d", i%256)
		ip = fmt.Sprintf("192.168.%d.%d", i/256, i%256)
		g, ok := d.Pick("s1", ip)
		if !ok {
			t.Fatal("pick failed")
		}
		before[ip] = g
	}

	if err := remove.Close(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		servers := d.Servers()
		return len(servers) == 1 && len(servers[0].Gates) == 2
	})

	for ip, old := range before {
		if old.ID == "g3" {
			continue
		}
		got, ok := d.Pick("s1", ip)
		if !ok {
			t.Fatalf("pick failed after remove ip=%s", ip)
		}
		if got.ID != old.ID {
			t.Fatalf("unaffected key remapped ip=%s old=%s new=%s", ip, old.ID, got.ID)
		}
	}
}

func TestDirectoryMetaAndFilters(t *testing.T) {
	reg := registry.NewStatic()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	registerGate(t, reg, "s1", "g1", "ws://127.0.0.1:8801/ws", map[string]string{
		"protocol":           "ws",
		"path":               "/ws",
		"server_name":        "一区",
		"server_status":      StatusMaintenance,
		"server_recommended": "true",
		"server_open_at":     "2026-01-02T03:04:05Z",
	})
	registerGate(t, reg, "s1", "bad", "0.0.0.0:8801", map[string]string{"protocol": "ws", "path": "/ws"})

	d := NewDirectory(reg)
	if err := d.Start(ctx); err != nil {
		t.Fatal(err)
	}
	servers := d.Servers()
	if len(servers) != 1 {
		t.Fatalf("servers = %d, want 1", len(servers))
	}
	s := servers[0]
	if s.Name != "一区" || s.Status != StatusMaintenance || !s.Recommended || s.OpenAt == nil {
		t.Fatalf("unexpected meta: %+v", s)
	}
	for _, g := range s.Gates {
		if g.ID == "bad" {
			t.Fatalf("unspecified host not filtered: %+v", g)
		}
	}
}

func TestDirectoryRequiresRegistry(t *testing.T) {
	d := NewDirectory(nil)
	if err := d.Start(context.Background()); err == nil {
		t.Fatal("expected error")
	}
}

func waitFor(t *testing.T, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met")
}
