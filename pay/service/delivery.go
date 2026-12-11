package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/pay/model"
	"github.com/zhenhuasu/mgame/pay/repo"
)

var deliverLog = logx.New("pay.deliver")

// deliveryStore 是 deliveryEngine 需要的最小仓储接口。
// 由 Manager 使用的完整 OrderRepo 满足该接口；测试可用更小的 fake。
type deliveryStore interface {
	Get(ctx context.Context, orderID int64) (*model.Order, bool, error)
	MarkDelivering(ctx context.Context, orderID int64, now, leaseUntil time.Time) (*model.Order, error)
	MarkDelivered(ctx context.Context, orderID int64, now time.Time) error
	MarkDeliveryFailure(ctx context.Context, orderID int64, reason string, nextRetry time.Time, now time.Time) error
	MarkExhausted(ctx context.Context, maxAttempts int, now time.Time) (int64, error)
	ListStaleDelivering(ctx context.Context, now time.Time, limit int) ([]model.Order, error)
	RecoverStaleDelivery(ctx context.Context, orderID int64, now time.Time) (bool, error)
	ListRetry(ctx context.Context, now time.Time, maxAttempts, limit int) ([]model.Order, error)
	ExpirePending(ctx context.Context, now time.Time) (int64, error)
}

// deliveryEngine 负责订单发货状态机。
// 并发边界：attemptRegistry 只保护内存；本类型在锁外执行 repo/deliverer I/O。
type deliveryEngine struct {
	cfg       config.Pay
	repo      deliveryStore
	deliverer Deliverer
	attempts  *attemptRegistry

	// now/afterFunc 可在测试中替换，避免依赖真实时间。
	now       func() time.Time
	afterFunc func(time.Duration, func()) *time.Timer
}

func newDeliveryEngine(cfg config.Pay, r deliveryStore) *deliveryEngine {
	return &deliveryEngine{
		cfg:       cfg,
		repo:      r,
		attempts:  newAttemptRegistry(),
		now:       time.Now,
		afterFunc: time.AfterFunc,
	}
}

// SetDeliverer 注入发货通道；必须在 RunJobs/请求处理前调用一次。
func (d *deliveryEngine) SetDeliverer(deliverer Deliverer) {
	d.deliverer = deliverer
}

// Deliver 认领并触发一次发货。
// 关键顺序：先占位 -> Mongo 条件认领 -> 发送 -> 记录 session 数 -> 启动超时。
// 先占位可避免 ACK 在 MarkSessions 之前到达时被丢弃。
func (d *deliveryEngine) Deliver(ctx context.Context, o *model.Order) error {
	if o == nil || o.OrderID == 0 {
		return ErrRequestInvalid
	}
	if d.deliverer == nil {
		return ErrDelivererNotConfigured
	}
	if !d.attempts.Begin(o.OrderID) {
		return nil
	}
	now := d.now()
	current, err := d.repo.MarkDelivering(ctx, o.OrderID, now, now.Add(d.cfg.Order.DeliveryLease()))
	if err != nil {
		d.attempts.Drop(o.OrderID)
		if errors.Is(err, repo.ErrOrderState) {
			return nil
		}
		return err
	}

	n, err := d.deliverer.SendOnline(ctx, current)
	if err != nil {
		deliverLog.Warnf("pay online deliver order=%d: %v", o.OrderID, err)
		return d.sendOffline(ctx, o.OrderID)
	}
	if n <= 0 {
		return d.sendOffline(ctx, o.OrderID)
	}

	decision := d.attempts.MarkSessions(o.OrderID, n)
	if decision.action == attemptNoop {
		d.startTimeout(o.OrderID)
	}
	return d.applyDecision(ctx, decision)
}

// OnDeliverAck 处理 game 回执。
// ACK 只改内存并返回动作，真正的 Mongo 写入由 persistFinal 完成。
func (d *deliveryEngine) OnDeliverAck(orderID int64, online bool, code int32, reason string) {
	decision := d.attempts.Ack(orderID, online, code, reason)
	_ = d.applyDecision(context.Background(), decision)
}

func (d *deliveryEngine) sendOffline(ctx context.Context, orderID int64) error {
	o, ok, err := d.repo.Get(ctx, orderID)
	if err != nil {
		// 读库失败时释放内存占位，让租约回收在对账时兜底。
		d.attempts.Drop(orderID)
		return err
	}
	if !ok {
		d.attempts.CompleteFinalize(orderID)
		return repo.ErrOrderNotFound
	}
	if o.Status != model.StatusPaid && o.Status != model.StatusDelivering {
		// 状态已被退款/完成等路径推进，当前 attempt 不再需要发送。
		d.attempts.CompleteFinalize(orderID)
		return nil
	}
	// 先切换为离线模式再发送，保证邮件 ACK 即使立即返回也能命中 attempt。
	if !d.attempts.SwitchOffline(orderID) {
		return nil
	}
	sent, err := d.deliverer.SendOffline(ctx, o)
	if err != nil || !sent {
		reason := "no game available for offline delivery"
		if err != nil {
			reason = fmt.Sprintf("offline delivery: %v", err)
		}
		decision := d.attempts.Fail(orderID, reason)
		return d.applyDecision(ctx, decision)
	}
	d.startTimeout(orderID)
	return nil
}

func (d *deliveryEngine) startTimeout(orderID int64) {
	timer := d.afterFunc(d.cfg.Order.DeliverTimeout(), func() {
		decision := d.attempts.Timeout(orderID)
		_ = d.applyDecision(context.Background(), decision)
	})
	if !d.attempts.AttachTimer(orderID, timer) {
		timer.Stop()
	}
}

func (d *deliveryEngine) applyDecision(ctx context.Context, decision attemptDecision) error {
	switch decision.action {
	case attemptSendOffline:
		return d.sendOffline(ctx, decision.orderID)
	case attemptPersist:
		d.persistFinal(ctx, finalizeTask{orderID: decision.orderID, result: decision.result})
		return nil
	default:
		return nil
	}
}
