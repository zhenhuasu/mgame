package service

import (
	"context"
	"fmt"
	"time"

	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/pay/model"
	"github.com/zhenhuasu/mgame/pay/repo"
)

var deliverLog = logx.New("pay.deliver")

type attempt struct {
	sessions    int
	acked       int
	offline     int
	delivered   bool
	offlineMode bool
	done        bool
	startedAt   time.Time
}

// Deliver 触发订单发货：先广播在线直发，全部离线后再走邮件。
func (m *Manager) Deliver(ctx context.Context, o *model.Order) error {
	if o == nil || o.OrderID == 0 {
		return fmt.Errorf("invalid order")
	}
	if m.deliverer == nil {
		return fmt.Errorf("pay deliverer not configured")
	}
	m.mu.Lock()
	if a, ok := m.attempts[o.OrderID]; ok && !a.done {
		m.mu.Unlock()
		return nil
	}
	current, err := m.repo.MarkDelivering(ctx, o.OrderID, time.Now())
	if err != nil {
		m.mu.Unlock()
		if err == repo.ErrOrderState {
			return nil
		}
		return err
	}
	m.mu.Unlock()

	n, err := m.deliverer.SendOnline(ctx, current)
	if err != nil {
		deliverLog.Warnf("pay online deliver order=%d: %v", o.OrderID, err)
		return m.sendOffline(context.Background(), o.OrderID)
	}
	if n <= 0 {
		return m.sendOffline(context.Background(), o.OrderID)
	}
	m.startAttempt(o.OrderID, n, false)
	return nil
}

// OnDeliverAck game 回执。
func (m *Manager) OnDeliverAck(orderID int64, online bool, code int32, reason string) {
	m.mu.Lock()
	a, ok := m.attempts[orderID]
	if !ok || a.done {
		m.mu.Unlock()
		return
	}
	if a.offlineMode {
		a.done = true
		delete(m.attempts, orderID)
		m.mu.Unlock()
		if code == 0 && !online {
			m.markDelivered(orderID)
			return
		}
		m.markFailure(orderID, fmt.Sprintf("offline mail delivery: %s", reason))
		return
	}
	a.acked++
	if online && code == 0 {
		a.delivered = true
		a.done = true
		delete(m.attempts, orderID)
		m.mu.Unlock()
		m.markDelivered(orderID)
		return
	}
	if !online && code == 0 {
		a.offline++
	}
	if a.acked >= a.sessions && !a.done {
		a.done = true
		delete(m.attempts, orderID)
		offline := a.offline > 0
		m.mu.Unlock()
		if offline {
			m.sendOffline(context.Background(), orderID)
		} else {
			m.markFailure(orderID, fmt.Sprintf("all game delivery failed: %s", reason))
		}
		return
	}
	m.mu.Unlock()
}

func (m *Manager) startAttempt(orderID int64, sessions int, offline bool) {
	m.mu.Lock()
	m.attempts[orderID] = &attempt{sessions: sessions, offlineMode: offline, startedAt: time.Now()}
	m.mu.Unlock()
	time.AfterFunc(m.cfg.Order.DeliverTimeout(), func() { m.timeoutAttempt(orderID) })
}

func (m *Manager) timeoutAttempt(orderID int64) {
	m.mu.Lock()
	a, ok := m.attempts[orderID]
	if !ok || a.done {
		m.mu.Unlock()
		return
	}
	a.done = true
	delete(m.attempts, orderID)
	offlineMode := a.offlineMode
	delivered := a.delivered
	offline := a.offline > 0
	m.mu.Unlock()
	if delivered {
		m.markDelivered(orderID)
		return
	}
	if offlineMode {
		m.markFailure(orderID, "offline mail delivery ack timeout")
		return
	}
	if offline {
		m.sendOffline(context.Background(), orderID)
		return
	}
	m.markFailure(orderID, "game delivery ack timeout")
}

func (m *Manager) sendOffline(ctx context.Context, orderID int64) error {
	o, ok, err := m.repo.Get(ctx, orderID)
	if err != nil {
		return err
	}
	if !ok {
		return repo.ErrOrderNotFound
	}
	if o.Status != model.StatusPaid && o.Status != model.StatusDelivering {
		return nil
	}
	sent, err := m.deliverer.SendOffline(ctx, o)
	if err != nil || !sent {
		m.markFailure(orderID, fmt.Sprintf("offline delivery: %v", err))
		if err != nil {
			return err
		}
		return fmt.Errorf("no game available for offline delivery")
	}
	m.startAttempt(orderID, 1, true)
	return nil
}

func (m *Manager) markDelivered(orderID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.repo.MarkDelivered(ctx, orderID, time.Now()); err != nil {
		deliverLog.Warnf("mark pay delivered order=%d: %v", orderID, err)
	}
}

func (m *Manager) markFailure(orderID int64, reason string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	now := time.Now()
	if err := m.repo.MarkDeliveryFailure(ctx, orderID, reason, now.Add(m.cfg.Order.RetryInterval()), now); err != nil {
		deliverLog.Warnf("mark pay delivery failure order=%d: %v", orderID, err)
	}
}

// RunJobs 周期性关闭过期订单并重试发货。
func (m *Manager) RunJobs(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.runOnce(ctx)
		}
	}
}

func (m *Manager) runOnce(ctx context.Context) {
	now := time.Now()
	if n, err := m.repo.ExpirePending(ctx, now); err != nil {
		deliverLog.Warnf("expire pay orders: %v", err)
	} else if n > 0 {
		deliverLog.Infof("expired pay orders count=%d", n)
	}
	orders, err := m.repo.ListRetry(ctx, now, 200)
	if err != nil {
		deliverLog.Warnf("list pay retry orders: %v", err)
		return
	}
	for i := range orders {
		o := &orders[i]
		if o.DeliverAttempts >= int32(m.cfg.Order.DeliverMaxAttempts) {
			continue
		}
		go m.Deliver(context.Background(), o)
	}
}
