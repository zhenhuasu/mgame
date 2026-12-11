package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/pay/model"
)

type ackInSendDeliverer struct {
	m       *Manager
	orderID int64
}

func (d *ackInSendDeliverer) SendOnline(context.Context, *model.Order) (int, error) {
	// 模拟 ACK 在 SendOnline 返回后、MarkSessions 之前到达。
	d.m.OnDeliverAck(d.orderID, true, 0, "")
	return 1, nil
}

func (d *ackInSendDeliverer) SendOffline(context.Context, *model.Order) (bool, error) {
	return false, nil
}

func TestDeliverAcceptsAckBeforeSessionsRegistered(t *testing.T) {
	r := newFakeRepo()
	m := testManager(t, r)
	o, err := m.CreateOrder(context.Background(), 1, 2, "diamond_60", model.PlatformApple, "")
	if err != nil {
		t.Fatal(err)
	}
	paid, err := r.MarkPaid(context.Background(), o.OrderID, "txn-1", "", "", "sandbox", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	m.SetDeliverer(&ackInSendDeliverer{m: m, orderID: o.OrderID})
	if err := m.Deliver(context.Background(), paid); err != nil {
		t.Fatal(err)
	}
	got, _, _ := r.Get(context.Background(), o.OrderID)
	if got.Status != model.StatusDelivered {
		t.Fatalf("expected delivered, got %s", got.Status)
	}
}

func TestPersistFinalRetriesAfterTransientFailure(t *testing.T) {
	r := newFakeRepo()
	m := testManager(t, r)
	d := &fakeDeliverer{online: 1, offline: true}
	m.SetDeliverer(d)
	o, err := m.CreateOrder(context.Background(), 1, 2, "diamond_60", model.PlatformApple, "")
	if err != nil {
		t.Fatal(err)
	}
	paid, err := r.MarkPaid(context.Background(), o.OrderID, "txn-1", "", "", "sandbox", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Deliver(context.Background(), paid); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.failDelivered = errors.New("mongo temporarily unavailable")
	r.mu.Unlock()
	m.OnDeliverAck(o.OrderID, true, 0, "")
	if got, _, _ := r.Get(context.Background(), o.OrderID); got.Status != model.StatusDelivering {
		t.Fatalf("expected still delivering after persist failure, got %s", got.Status)
	}
	if n := m.delivery.attempts.FinalizingCount(); n != 1 {
		t.Fatalf("expected one pending finalization, got %d", n)
	}

	r.mu.Lock()
	r.failDelivered = nil
	r.mu.Unlock()
	m.delivery.attempts.RetryFinalize(o.OrderID, time.Time{})
	m.delivery.flushPendingFinalizations(context.Background())
	if got, _, _ := r.Get(context.Background(), o.OrderID); got.Status != model.StatusDelivered {
		t.Fatalf("expected delivered after compensation, got %s", got.Status)
	}
	if n := m.delivery.attempts.FinalizingCount(); n != 0 {
		t.Fatalf("expected no pending finalization, got %d", n)
	}
}

func TestRecoverStaleDelivery(t *testing.T) {
	r := newFakeRepo()
	m := testManager(t, r)
	o, err := m.CreateOrder(context.Background(), 1, 2, "diamond_60", model.PlatformApple, "")
	if err != nil {
		t.Fatal(err)
	}
	paid, err := r.MarkPaid(context.Background(), o.OrderID, "txn-1", "", "", "sandbox", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Minute)
	r.mu.Lock()
	r.orders[paid.OrderID].Status = model.StatusDelivering
	r.orders[paid.OrderID].LeaseUntil = &past
	r.mu.Unlock()
	m.delivery.recoverStale(context.Background())
	got, _, _ := r.Get(context.Background(), o.OrderID)
	if got.Status != model.StatusPaid {
		t.Fatalf("expected paid after stale recovery, got %s", got.Status)
	}
}

func TestMarkExhaustedMovesToTerminal(t *testing.T) {
	r := newFakeRepo()
	m := testManager(t, r)
	o, err := m.CreateOrder(context.Background(), 1, 2, "diamond_60", model.PlatformApple, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.MarkPaid(context.Background(), o.OrderID, "txn-1", "", "", "sandbox", time.Now()); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.orders[o.OrderID].DeliverAttempts = int32(m.cfg.Order.DeliverMaxAttempts)
	r.mu.Unlock()
	m.delivery.markExhausted(context.Background())
	got, _, _ := r.Get(context.Background(), o.OrderID)
	if got.Status != model.StatusDeliveryFailed {
		t.Fatalf("expected delivery_failed, got %s", got.Status)
	}
}
