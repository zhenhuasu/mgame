package link

import (
	"strings"
	"testing"
	"time"

	pb "github.com/zhenhuasu/mgame/proto"
)

func TestTopologyNames(t *testing.T) {
	topo := New("mgame", "1", "secret", 1)
	if got := topo.Stream(); got != "MGAME_CHAT_1" {
		t.Fatalf("stream = %q", got)
	}
	if got := topo.RPCSubject(); got != "mgame.chat.1.rpc" {
		t.Fatalf("rpc subject = %q", got)
	}
	if got := topo.GuildSyncSubject(42); got != "mgame.chat.1.guild.42" {
		t.Fatalf("guild subject = %q", got)
	}
	if got := topo.GuildSyncWildcard(); !strings.HasSuffix(got, ".guild.>") {
		t.Fatalf("guild wildcard = %q", got)
	}
	cfg := topo.StreamConfig()
	if cfg.Name != topo.Stream() || len(cfg.Subjects) != 2 {
		t.Fatalf("stream config = %+v", cfg)
	}
}

func TestSignVerify(t *testing.T) {
	topo := New("mgame", "1", "secret", 1)
	header, err := topo.SignHeaders(time.Now())
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if err := topo.VerifyHeaders(header, time.Now()); err != nil {
		t.Fatalf("verify: %v", err)
	}
	header[HeaderHMAC] = "bad"
	if err := topo.VerifyHeaders(header, time.Now()); err == nil {
		t.Fatal("expected bad hmac error")
	}
	header[HeaderServerID] = "2"
	if err := topo.VerifyHeaders(header, time.Now()); err == nil {
		t.Fatal("expected server mismatch error")
	}
}

func TestTransmitRoundTrip(t *testing.T) {
	topo := New("mgame", "1", "", 1)
	req := &pb.Transmit{Uid: 7, RoleId: 8, RoleName: "n", RoleLevel: 9, MsgId: 10, Payload: []byte("x")}
	msg, err := topo.RPCRequest(req)
	if err != nil {
		t.Fatalf("rpc request: %v", err)
	}
	out, err := DecodeTransmit(msg.Payload)
	if err != nil {
		t.Fatalf("decode transmit: %v", err)
	}
	if out.Uid != req.Uid || out.RoleId != req.RoleId || out.MsgId != req.MsgId {
		t.Fatalf("round trip = %+v", out)
	}
	if err := topo.VerifyHeaders(msg.Header, time.Now()); err != nil {
		t.Fatalf("verify empty secret: %v", err)
	}
}
