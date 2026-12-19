package service

import (
	"context"
	"time"
)

// RunJobs 周期性关闭过期订单、回收卡死发货并重试。
func (d *deliveryEngine) RunJobs(ctx context.Context) {
	// 启动立即执行一轮，缩短进程重启后的故障恢复时间。
	d.runOnce(ctx)

	interval := d.cfg.Order.JobInterval()
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.runOnce(ctx)
		}
	}
}

// runOnce 是有序的补偿流程：
// 1. 关闭过期未支付订单；
// 2. 回收租约过期的 delivering；
// 3. 把重试耗尽的 paid 迁移到终态；
// 4. 重试之前写库失败的最终结果；
// 5. 扫描可重试 paid 订单。
func (d *deliveryEngine) runOnce(ctx context.Context) {
	d.expirePending(ctx)
	d.recoverStale(ctx)
	d.markExhausted(ctx)
	d.flushPendingFinalizations(ctx)
	d.retryPaid(ctx)
}

func (d *deliveryEngine) expirePending(ctx context.Context) {
	now := d.now()
	if n, err := d.repo.ExpirePending(ctx, now); err != nil {
		deliverLog.Warnf("expire pay orders: %v", err)
	} else if n > 0 {
		deliverLog.Infof("expired pay orders count=%d", n)
	}
}

func (d *deliveryEngine) recoverStale(ctx context.Context) {
	now := d.now()
	orders, err := d.repo.ListStaleDelivering(ctx, now, d.cfg.Order.RetryBatchSize)
	if err != nil {
		deliverLog.Warnf("list.md stale pay orders: %v", err)
		return
	}
	for i := range orders {
		orderID := orders[i].OrderID
		// 本进程仍有 attempt 时，租约可能只是因为等待 ACK 而暂时过期；
		// 交给 attempt 超时/补偿处理，不能在这里重置状态。
		if d.attempts.Active(orderID) {
			continue
		}
		recovered, err := d.repo.RecoverStaleDelivery(ctx, orderID, now)
		if err != nil {
			deliverLog.Warnf("recover stale delivery order=%d: %v", orderID, err)
			continue
		}
		if recovered {
			payDeliveryRecovered.Inc()
			deliverLog.Warnf("recovered stale delivery order=%d", orderID)
		}
	}
}

func (d *deliveryEngine) markExhausted(ctx context.Context) {
	n, err := d.repo.MarkExhausted(ctx, d.cfg.Order.DeliverMaxAttempts, d.now())
	if err != nil {
		deliverLog.Warnf("mark exhausted pay orders: %v", err)
		return
	}
	if n > 0 {
		payDeliveryExhausted.Add(float64(n))
		deliverLog.Errorf("pay delivery exhausted count=%d", n)
	}
}

func (d *deliveryEngine) retryPaid(ctx context.Context) {
	now := d.now()
	orders, err := d.repo.ListRetry(ctx, now, d.cfg.Order.DeliverMaxAttempts, d.cfg.Order.RetryBatchSize)
	if err != nil {
		deliverLog.Warnf("list.md pay retry orders: %v", err)
		return
	}
	for i := range orders {
		o := orders[i]
		if d.attempts.Active(o.OrderID) {
			continue
		}
		go func() {
			if err := d.Deliver(ctx, &o); err != nil {
				deliverLog.Warnf("retry pay order=%d: %v", o.OrderID, err)
			}
		}()
	}
}
