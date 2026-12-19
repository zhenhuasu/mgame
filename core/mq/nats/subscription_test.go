package nats_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	natsio "github.com/nats-io/nats.go"

	"github.com/zhenhuasu/mgame/core/mq"
)

func TestPullDurableSharedConsumerSurvivesUnsubscribe(t *testing.T) {
	_, addr := startJetStream(t)
	c1, _ := newTestConnector(t, addr, nil)
	c2, _ := newTestConnector(t, addr, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	if err := c1.EnsureStream(ctx, mq.StreamConfig{
		Name:     "MQ_PULL",
		Subjects: []string{"mq.pull.>"},
		Storage:  mq.StorageMemory,
	}); err != nil {
		t.Fatalf("ensure stream: %v", err)
	}
	got := make(chan string, 4)
	handler := func(_ context.Context, msg mq.Message) error {
		got <- string(msg.Payload)
		return nil
	}
	opt := mq.SubscribeOptions{
		Subject: "mq.pull.event",
		Durable: "shared-pull",
		Stream:  "MQ_PULL",
		Pull:    true,
		Batch:   1,
		Handler: handler,
	}
	sub1, err := c1.Subscribe(ctx, opt)
	if err != nil {
		t.Fatalf("pull subscribe c1: %v", err)
	}
	if err := c1.Publish(ctx, mq.Message{Subject: "mq.pull.event", Payload: []byte("a")}); err != nil {
		t.Fatalf("publish a: %v", err)
	}
	select {
	case v := <-got:
		if v != "a" {
			t.Fatalf("got %q, want a", v)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for first pull message")
	}
	if err := sub1.Unsubscribe(); err != nil {
		t.Fatalf("unsubscribe c1: %v", err)
	}

	// 持久消费者必须保留，供其他实例继续消费。
	nc, err := natsio.Connect(addr)
	if err != nil {
		t.Fatalf("connect raw nats: %v", err)
	}
	defer nc.Close()
	js, err := nc.JetStream()
	if err != nil {
		t.Fatalf("jetstream: %v", err)
	}
	if _, err := js.ConsumerInfo("MQ_PULL", "shared-pull"); err != nil {
		t.Fatalf("durable consumer missing after unsubscribe: %v", err)
	}

	sub2, err := c2.Subscribe(ctx, opt)
	if err != nil {
		t.Fatalf("pull subscribe c2: %v", err)
	}
	defer sub2.Unsubscribe()
	if err := c2.Publish(ctx, mq.Message{Subject: "mq.pull.event", Payload: []byte("b")}); err != nil {
		t.Fatalf("publish b: %v", err)
	}
	select {
	case v := <-got:
		if v != "b" {
			t.Fatalf("got %q, want b", v)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for second pull message")
	}
}

func TestPullDeadLetterAfterMaxDeliver(t *testing.T) {
	_, addr := startJetStream(t)
	c, _ := newTestConnector(t, addr, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := c.EnsureStream(ctx, mq.StreamConfig{
		Name:     "MQ_DLQ",
		Subjects: []string{"mq.source.>", "mq.dlq.dead"},
		Storage:  mq.StorageMemory,
	}); err != nil {
		t.Fatalf("ensure stream: %v", err)
	}
	dlqCh := make(chan mq.Message, 1)
	dlqSub, err := c.Subscribe(ctx, mq.SubscribeOptions{
		Subject:    "mq.dlq.dead",
		Stream:     "MQ_DLQ",
		Ephemeral:  true,
		DeliverNew: true,
		Handler: func(_ context.Context, msg mq.Message) error {
			dlqCh <- msg
			return nil
		},
	})
	if err != nil {
		t.Fatalf("subscribe dlq: %v", err)
	}
	defer dlqSub.Unsubscribe()

	var attempts atomic.Int32
	var lastDelivered atomic.Uint64
	sub, err := c.Subscribe(ctx, mq.SubscribeOptions{
		Subject:           "mq.source.event",
		Durable:           "dlq-pull",
		Stream:            "MQ_DLQ",
		Pull:              true,
		Batch:             1,
		MaxDeliver:        3,
		MaxAckPending:     8,
		DeadLetterSubject: "mq.dlq.dead",
		Handler: func(_ context.Context, msg mq.Message) error {
			attempts.Add(1)
			lastDelivered.Store(uint64(msg.Delivered))
			return errors.New("boom")
		},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	defer sub.Unsubscribe()
	if err := c.Publish(ctx, mq.Message{Subject: "mq.source.event", Payload: []byte("bad")}); err != nil {
		t.Fatalf("publish bad: %v", err)
	}
	select {
	case msg := <-dlqCh:
		if string(msg.Payload) != "bad" {
			t.Fatalf("dlq payload = %q", msg.Payload)
		}
		if msg.Header["X-Mgame-Dead-Letter-Subject"] != "mq.source.event" {
			t.Fatalf("dlq headers = %v", msg.Header)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for dead letter; attempts=%d lastDelivered=%d", attempts.Load(), lastDelivered.Load())
	}
}
