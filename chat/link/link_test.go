package link

import (
	"strings"
	"testing"
	"time"

	pb "github.com/zhenhuasu/mgame/proto"
)

func TestTopologyNames(t *testing.T) {
	topo := New("mgame", "1", "secret", 1)
	if got := topo.PushStream(); got != "MGAME_CHAT_1_PUSH" {
		t.Fatalf("push stream = %q", got)
	}
	if got := topo.GuildStream(); got != "MGAME_CHAT_1_GUILD" {
		t.Fatalf("guild stream = %q", got)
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
	cfgs := topo.StreamConfigs()
	if len(cfgs) != 2 || cfgs[0].Name != topo.PushStream() || cfgs[1].Name != topo.GuildStream() {
		t.Fatalf("stream configs = %+v", cfgs)
	}
	if len(cfgs[0].Subjects) != 1 || len(cfgs[1].Subjects) != 2 {
		t.Fatalf("stream subjects = %+v / %+v", cfgs[0].Subjects, cfgs[1].Subjects)
	}
	if got := topo.GuildDLQSubject(); strings.HasSuffix(got, ".guild.>") {
		t.Fatalf("dlq subject overlaps wildcard: %q", got)
	}
	// 非法字符归一后附加哈希，避免 a.b / a_b 映射到同一 stream/durable。
	a := New("mgame", "a.b", "", 1)
	b := New("mgame", "a_b", "", 1)
	if a.GuildStream() == b.GuildStream() {
		t.Fatalf("sanitize collision: %q == %q", a.GuildStream(), b.GuildStream())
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
