package nats_test

import (
	"context"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/core/mq"
)

func TestServeRequests(t *testing.T) {
	_, addr := startJetStream(t)
	c, _ := newTestConnector(t, addr, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	sub, err := c.ServeRequests(ctx, "mq.rpc.server", func(_ context.Context, msg mq.Message) (mq.Message, error) {
		return mq.Message{Payload: append([]byte("pong:"), msg.Payload...)}, nil
	})
	if err != nil {
		t.Fatalf("serve requests: %v", err)
	}
	defer sub.Unsubscribe()

	resp, err := c.Request(ctx, mq.Message{Subject: "mq.rpc.server", Payload: []byte("ping")})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if string(resp.Payload) != "pong:ping" {
		t.Fatalf("response = %q, want pong:ping", resp.Payload)
	}
}

func TestServeRequestsDuplicate(t *testing.T) {
	_, addr := startJetStream(t)
	c, _ := newTestConnector(t, addr, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	handler := func(context.Context, mq.Message) (mq.Message, error) { return mq.Message{}, nil }
	sub, err := c.ServeRequests(ctx, "mq.rpc.dup", handler)
	if err != nil {
		t.Fatalf("first serve: %v", err)
	}
	defer sub.Unsubscribe()
	if _, err := c.ServeRequests(ctx, "mq.rpc.dup", handler); err == nil {
		t.Fatal("expected duplicate request server error")
	}
}

func TestEphemeralDeliverNew(t *testing.T) {
	_, addr := startJetStream(t)
	c, _ := newTestConnector(t, addr, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := c.EnsureStream(ctx, mq.StreamConfig{
		Name:     "MQ_EPH",
		Subjects: []string{"mq.eph.>"},
		Storage:  mq.StorageMemory,
	}); err != nil {
		t.Fatalf("ensure stream: %v", err)
	}
	if err := c.Publish(ctx, mq.Message{Subject: "mq.eph.event", Payload: []byte("old")}); err != nil {
		t.Fatalf("publish old: %v", err)
	}

	got := make(chan mq.Message, 2)
	sub, err := c.Subscribe(ctx, mq.SubscribeOptions{
		Subject:    "mq.eph.event",
		Stream:     "MQ_EPH",
		Ephemeral:  true,
		DeliverNew: true,
		Handler: func(_ context.Context, msg mq.Message) error {
			got <- msg
			return nil
		},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	defer sub.Unsubscribe()

	if err := c.Publish(ctx, mq.Message{Subject: "mq.eph.event", Payload: []byte("new")}); err != nil {
		t.Fatalf("publish new: %v", err)
	}
	select {
	case msg := <-got:
		if string(msg.Payload) != "new" {
			t.Fatalf("payload = %q, want new", msg.Payload)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for new message")
	}
	select {
	case msg := <-got:
		t.Fatalf("unexpected extra message %q", msg.Payload)
	case <-time.After(200 * time.Millisecond):
	}
}
