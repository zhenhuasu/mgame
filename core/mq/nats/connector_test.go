package nats_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/nats-io/nats-server/v2/server"
	natsio "github.com/nats-io/nats.go"

	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/mq"
	mqnats "github.com/zhenhuasu/mgame/core/mq/nats"
)

func startJetStream(t *testing.T) (*server.Server, string) {
	t.Helper()
	srv, err := server.NewServer(&server.Options{
		JetStream: true,
		StoreDir:  t.TempDir(),
		Port:      -1,
		NoLog:     true,
		NoSigs:    true,
	})
	if err != nil {
		t.Fatalf("new nats server: %v", err)
	}
	go srv.Start()
	if !srv.ReadyForConnections(10 * time.Second) {
		srv.Shutdown()
		t.Fatal("nats server not ready")
	}
	t.Cleanup(srv.Shutdown)
	return srv, strings.TrimPrefix(srv.ClientURL(), "nats://")
}

func newTestConnector(t *testing.T, addr string, onEvent cellnet.EventCallback) (*mqnats.Connector, cellnet.EventQueue) {
	t.Helper()
	q := cellnet.NewEventQueue()
	q.StartLoop()
	t.Cleanup(func() { q.StopLoop() })

	c, err := mqnats.Open(context.Background(), mqnats.Options{
		Config: config.MQ{
			Enabled: true,
			Addrs:   []string{addr},
			Prefix:  "test",
		},
		Queue:   q,
		OnEvent: onEvent,
	})
	if err != nil {
		t.Fatalf("open connector: %v", err)
	}
	if c == nil {
		t.Fatal("connector is nil")
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, q
}

func TestOpenDisabled(t *testing.T) {
	c, err := mqnats.Open(context.Background(), mqnats.Options{})
	if err != nil {
		t.Fatalf("open disabled: %v", err)
	}
	if c != nil {
		t.Fatal("expected nil connector when mq disabled")
	}
}

func TestPublishSubscribe(t *testing.T) {
	_, addr := startJetStream(t)
	var connected atomic.Int32
	c, _ := newTestConnector(t, addr, func(ev cellnet.Event) {
		if _, ok := ev.Message().(*cellnet.SessionConnected); ok {
			connected.Add(1)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Health(ctx); err != nil {
		t.Fatalf("health: %v", err)
	}
	if err := c.EnsureStream(ctx, mq.StreamConfig{
		Name:     "MQ_TEST",
		Subjects: []string{"mq.test.>"},
		Storage:  mq.StorageMemory,
	}); err != nil {
		t.Fatalf("ensure stream: %v", err)
	}

	got := make(chan mq.Message, 1)
	sub, err := c.Subscribe(ctx, mq.SubscribeOptions{
		Subject: "mq.test.event",
		Durable: "test-consumer",
		Stream:  "MQ_TEST",
		Handler: func(_ context.Context, msg mq.Message) error {
			got <- msg
			return nil
		},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	defer sub.Unsubscribe()

	if err := c.Publish(ctx, mq.Message{
		ID:      "evt-1",
		Subject: "mq.test.event",
		Key:     "role-1",
		Payload: []byte("hello"),
	}); err != nil {
		t.Fatalf("publish: %v", err)
	}

	select {
	case msg := <-got:
		if msg.ID != "evt-1" {
			t.Fatalf("msg id = %q, want evt-1", msg.ID)
		}
		if msg.Key != "role-1" {
			t.Fatalf("msg key = %q, want role-1", msg.Key)
		}
		if string(msg.Payload) != "hello" {
			t.Fatalf("payload = %q, want hello", msg.Payload)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for message")
	}

	deadline := time.Now().Add(time.Second)
	for connected.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if connected.Load() == 0 {
		t.Fatal("SessionConnected event not delivered")
	}
}

func TestDuplicateSubscription(t *testing.T) {
	_, addr := startJetStream(t)
	c, _ := newTestConnector(t, addr, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := c.EnsureStream(ctx, mq.StreamConfig{
		Name:     "MQ_DUP",
		Subjects: []string{"mq.dup.>"},
		Storage:  mq.StorageMemory,
	}); err != nil {
		t.Fatalf("ensure stream: %v", err)
	}
	opt := mq.SubscribeOptions{
		Subject: "mq.dup.event",
		Durable: "dup",
		Stream:  "MQ_DUP",
		Handler: func(context.Context, mq.Message) error { return nil },
	}
	sub, err := c.Subscribe(ctx, opt)
	if err != nil {
		t.Fatalf("first subscribe: %v", err)
	}
	defer sub.Unsubscribe()
	if _, err := c.Subscribe(ctx, opt); err == nil {
		t.Fatal("expected duplicate subscription error")
	}
}

func TestRequestReply(t *testing.T) {
	srv, addr := startJetStream(t)
	_ = srv
	c, _ := newTestConnector(t, addr, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	nc, err := natsio.Connect(addr)
	if err != nil {
		t.Fatalf("connect responder: %v", err)
	}
	defer nc.Close()
	sub, err := nc.Subscribe("mq.rpc.echo", func(m *natsio.Msg) {
		_ = m.Respond([]byte("pong:" + string(m.Data)))
	})
	if err != nil {
		t.Fatalf("subscribe responder: %v", err)
	}
	defer sub.Unsubscribe()
	if err := nc.Flush(); err != nil {
		t.Fatalf("flush responder: %v", err)
	}

	resp, err := c.Request(ctx, mq.Message{
		Subject: "mq.rpc.echo",
		Payload: []byte("ping"),
	})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if string(resp.Payload) != "pong:ping" {
		t.Fatalf("response = %q", resp.Payload)
	}
}
