package service

import (
	"context"
	"errors"
	"time"

	"github.com/zhenhuasu/mgame/pay/repo"
)

// finalizeTask 是待写入的最终发货结果。
type finalizeTask struct {
	orderID int64
	result  finalResult
}

// persistFinal 把最终结果写入 Mongo。
// 设计约束：
// 1. 不持 attemptRegistry 锁执行 I/O。
// 2. 成功或 ErrOrderState 都视为完成，避免永久占用 attempt。
// 3. 其它错误保留 finalizing attempt，由 RunJobs 周期重试。
func (d *deliveryEngine) persistFinal(_ context.Context, task finalizeTask) {
	// 最终状态写入不应因请求/事件 ctx 取消而丢失，使用独立短超时。
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	now := d.now()
	var err error
	switch task.result.kind {
	case finalDelivered:
		err = d.repo.MarkDelivered(ctx, task.orderID, now)
	case finalFailed:
		err = d.repo.MarkDeliveryFailure(ctx, task.orderID, task.result.reason, now.Add(d.cfg.Order.RetryInterval()), now)
	default:
		// 未知结果不自动发货，记录并结束 attempt，等待人工排查。
		deliverLog.Errorf("unknown final result order=%d kind=%d", task.orderID, task.result.kind)
		d.attempts.CompleteFinalize(task.orderID)
		setPendingFinalizations(d.attempts.FinalizingCount())
		return
	}

	switch {
	case err == nil:
		d.attempts.CompleteFinalize(task.orderID)
		payDeliveryTotal.WithLabelValues(deliveryResultLabel(task.result.kind)).Inc()
	case errors.Is(err, repo.ErrOrderState):
		// 其它路径已经推进状态，例如迟到 ACK、退款或租约回收。
		// 当前 attempt 的最终结果不再需要重试。
		d.attempts.CompleteFinalize(task.orderID)
		payDeliveryTotal.WithLabelValues("superseded").Inc()
	case errors.Is(err, repo.ErrOrderNotFound):
		deliverLog.Warnf("final delivery order not found order=%d: %v", task.orderID, err)
		d.attempts.CompleteFinalize(task.orderID)
		payDeliveryTotal.WithLabelValues("not_found").Inc()
	default:
		next := d.now().Add(d.cfg.Order.RetryInterval())
		d.attempts.RetryFinalize(task.orderID, next)
		payDeliveryPersistFailures.Inc()
		deliverLog.Warnf("persist delivery result order=%d: %v", task.orderID, err)
	}
	setPendingFinalizations(d.attempts.FinalizingCount())
}

// flushPendingFinalizations 重试之前写库失败的最终结果。
func (d *deliveryEngine) flushPendingFinalizations(ctx context.Context) {
	tasks := d.attempts.PendingFinalizations(d.now(), d.cfg.Order.RetryBatchSize)
	for _, task := range tasks {
		d.persistFinal(ctx, task)
	}
}

func deliveryResultLabel(kind finalKind) string {
	if kind == finalDelivered {
		return "delivered"
	}
	return "failed"
}
