package chat

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/chat/link"
	"github.com/zhenhuasu/mgame/core/mq"
	pb "github.com/zhenhuasu/mgame/proto"
)

type fakeMQ struct {
	streams   []mq.StreamConfig
	subOpt    mq.SubscribeOptions
	published chan mq.Message
	requestFn func(context.Context, mq.Message) (mq.Message, error)
}

func newFakeMQ() *fakeMQ {
	return &fakeMQ{published: make(chan mq.Message, 8)}
}

func (f *fakeMQ) Publish(_ context.Context, msg mq.Message) error {
	f.published <- msg
	return nil
}
func (f *fakeMQ) Subscribe(_ context.Context, opt mq.SubscribeOptions) (mq.Subscription, error) {
	f.subOpt = opt
	return fakeSub{}, nil
}
func (f *fakeMQ) Request(ctx context.Context, msg mq.Message) (mq.Message, error) {
	if f.requestFn == nil {
		return mq.Message{}, errors.New("no test responder")
	}
	return f.requestFn(ctx, msg)
}
func (f *fakeMQ) ServeRequests(context.Context, string, mq.RequestHandler) (mq.Subscription, error) {
	return fakeSub{}, nil
}
func (f *fakeMQ) EnsureStream(_ context.Context, cfg mq.StreamConfig) error {
	f.streams = append(f.streams, cfg)
	return nil
}
func (f *fakeMQ) Health(context.Context) error { return nil }
func (f *fakeMQ) Close() error                 { return nil }

type fakeSub struct{}

func (fakeSub) Unsubscribe() error { return nil }

type captureChatForwarder struct {
	s2c  chan [3]interface{}
	push chan *pb.ChatPush
}

func newCaptureChatForwarder() *captureChatForwarder {
	return &captureChatForwarder{
		s2c:  make(chan [3]interface{}, 1),
		push: make(chan *pb.ChatPush, 1),
	}
}

func (f *captureChatForwarder) ForwardChatS2C(uid int64, msgID uint32, payload []byte) {
	f.s2c <- [3]interface{}{uid, msgID, string(payload)}
}
func (f *captureChatForwarder) PushChat(all bool, roleIDs []int64, excludeRoleID int64, msg *pb.ChatMessage) {
	f.push <- &pb.ChatPush{All: all, RoleIds: roleIDs, ExcludeRoleId: excludeRoleID, Message: msg}
}

func TestMQPoolSendChatSuccessAndFailure(t *testing.T) {
	topo := link.New("mgame", "1", "s3cr3t", 1)
	f := newFakeMQ()
	fwd := newCaptureChatForwarder()
	g := NewMQ(f, topo, time.Second)
	g.post = func(fn func()) { fn() }
	g.SetForwarder(fwd)

	f.requestFn = func(_ context.Context, msg mq.Message) (mq.Message, error) {
		if msg.Subject != topo.RPCSubject() {
			t.Fatalf("request subject=%q, want %q", msg.Subject, topo.RPCSubject())
		}
		if err := topo.VerifyHeaders(msg.Header, time.Now()); err != nil {
			t.Fatalf("verify request headers: %v", err)
		}
		tx, err := link.DecodeTransmit(msg.Payload)
		if err != nil {
			t.Fatalf("decode request transmit: %v", err)
		}
		if tx.Uid != 2001 || tx.RoleId != 45 || tx.RoleName != "mqtest" {
			t.Fatalf("transmit=%+v", tx)
		}
		payload, err := link.EncodeChatS2C(&pb.ChatS2C{Uid: 2001, MsgId: 16840, Payload: []byte("ack")})
		if err != nil {
			t.Fatalf("encode s2c: %v", err)
		}
		return mq.Message{Payload: payload}, nil
	}
	if !g.SendChat(&pb.Transmit{Uid: 2001, RoleId: 45, RoleName: "mqtest"}, nil) {
		t.Fatal("SendChat rejected available mq")
	}
	select {
	case got := <-fwd.s2c:
		if got[0].(int64) != 2001 || got[1].(uint32) != 16840 || got[2].(string) != "ack" {
			t.Fatalf("forwarded s2c=%v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for chat s2c")
	}

	f.requestFn = func(context.Context, mq.Message) (mq.Message, error) {
		return mq.Message{}, context.DeadlineExceeded
	}
	failed := make(chan struct{}, 1)
	if !g.SendChat(&pb.Transmit{Uid: 2001, RoleId: 45}, func() { failed <- struct{}{} }) {
		t.Fatal("SendChat rejected request before async timeout")
	}
	select {
	case <-failed:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for onFail")
	}
}

func TestMQPoolStartSubscribesPushAndPublishesGuildSync(t *testing.T) {
	topo := link.New("mgame", "1", "s3cr3t", 1)
	f := newFakeMQ()
	fwd := newCaptureChatForwarder()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := NewMQ(f, topo, time.Second)
	g.SetForwarder(fwd)
	var resync atomic.Int32
	g.SetResync(func() { resync.Add(1) })
	if err := g.Start(ctx); err != nil {
		t.Fatalf("start mq pool: %v", err)
	}
	if len(f.streams) != 2 || f.streams[0].Name != topo.PushStream() || len(f.streams[0].Subjects) != 1 ||
		f.streams[1].Name != topo.GuildStream() || len(f.streams[1].Subjects) != 2 {
		t.Fatalf("stream configs=%+v", f.streams)
	}
	if f.subOpt.Subject != topo.PushSubject() || !f.subOpt.Ephemeral || !f.subOpt.DeliverNew || f.subOpt.Durable != "" {
		t.Fatalf("push subscribe options=%+v", f.subOpt)
	}
	if resync.Load() != 1 {
		t.Fatalf("resync calls=%d, want 1", resync.Load())
	}
	if f.subOpt.Handler == nil {
		t.Fatal("push handler not captured")
	}

	header, err := topo.SignHeaders(time.Now())
	if err != nil {
		t.Fatalf("sign push: %v", err)
	}
	pushData, err := link.EncodePush(&pb.ChatPush{
		All:           true,
		ExcludeRoleId: 45,
		Message:       &pb.ChatMessage{Seq: 1, Content: "hello"},
	})
	if err != nil {
		t.Fatalf("encode push: %v", err)
	}
	if err := f.subOpt.Handler(ctx, mq.Message{Subject: topo.PushSubject(), Header: header, Payload: pushData}); err != nil {
		t.Fatalf("handle push: %v", err)
	}
	select {
	case got := <-fwd.push:
		if !got.All || got.ExcludeRoleId != 45 || got.Message.Content != "hello" {
			t.Fatalf("push=%+v", got)
		}
	default:
		t.Fatal("push not forwarded")
	}

	badHeader := map[string]string{}
	if err := f.subOpt.Handler(ctx, mq.Message{Subject: topo.PushSubject(), Header: badHeader, Payload: pushData}); err != nil {
		t.Fatalf("bad push headers should drop without retry: %v", err)
	}
	if len(fwd.push) != 0 {
		t.Fatal("bad push was forwarded")
	}

	if !g.SyncGuild(45, 0, 9, 7) {
		t.Fatal("SyncGuild queue rejected message")
	}
	select {
	case msg := <-f.published:
		if msg.Subject != topo.GuildSyncSubject(45) {
			t.Fatalf("guild sync subject=%q", msg.Subject)
		}
		if err := topo.VerifyHeaders(msg.Header, time.Now()); err != nil {
			t.Fatalf("verify guild sync headers: %v", err)
		}
		out, err := link.DecodeGuildSync(msg.Payload)
		if err != nil {
			t.Fatalf("decode guild sync: %v", err)
		}
		if out.RoleId != 45 || out.OldGuildId != 0 || out.NewGuildId != 9 || out.Version != 7 {
			t.Fatalf("guild sync=%+v", out)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for guild sync publish")
	}
}

func TestMQPoolSendChatRejectsNilTransmit(t *testing.T) {
	topo := link.New("mgame", "1", "", 1)
	g := NewMQ(newFakeMQ(), topo, time.Second)
	if g.SendChat(nil, nil) {
		t.Fatal("expected nil transmit rejection")
	}
}
