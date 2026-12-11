package service

import (
	"sync"
	"time"
)

type attemptPhase uint8

const (
	// attemptDispatching：已占位，正在发送，session 数尚未确定。
	attemptDispatching attemptPhase = iota
	// attemptWaiting：已发送，正在等待 game 回执。
	attemptWaiting
	// attemptFinalizing：已有最终结果，正在持久化，不能再次发货。
	attemptFinalizing
)

type finalKind uint8

const (
	finalDelivered finalKind = iota
	finalFailed
)

// finalResult 是一次发货的最终语义结果。
type finalResult struct {
	kind      finalKind
	reason    string
	nextRetry time.Time
}

// deliveryAttempt 是单进程内的发货尝试状态。
// 它只保存内存状态，所有 Mongo/网络 I/O 都由 deliveryEngine 在锁外完成。
type deliveryAttempt struct {
	phase         attemptPhase
	sessionsKnown bool
	sessions      int
	acked         int
	offline       int
	offlineMode   bool
	timer         *time.Timer
	final         finalResult
}

type attemptAction uint8

const (
	attemptNoop attemptAction = iota
	attemptSendOffline
	attemptPersist
)

// attemptDecision 是 attemptRegistry 返回给 deliveryEngine 的动作。
// registry 不直接执行 I/O，避免锁内访问 Mongo/网络。
type attemptDecision struct {
	orderID int64
	action  attemptAction
	result  finalResult
}

// attemptRegistry 管理单进程内的发货 attempt。
// 并发约束：所有方法只操作内存，不调用 repo、provider 或 deliverer。
type attemptRegistry struct {
	mu    sync.Mutex
	items map[int64]*deliveryAttempt
}

func newAttemptRegistry() *attemptRegistry {
	return &attemptRegistry{items: make(map[int64]*deliveryAttempt)}
}

// Begin 在发送前占位。
// 先占位再发送可以保证 ACK 早于 MarkSessions 时不会被丢弃。
func (r *attemptRegistry) Begin(orderID int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.items[orderID]; ok {
		return false
	}
	r.items[orderID] = &deliveryAttempt{phase: attemptDispatching}
	return true
}

// Drop 释放未发送成功的占位。
// finalizing 状态不能被 Drop，否则可能丢失待持久化的最终结果。
func (r *attemptRegistry) Drop(orderID int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.items[orderID]
	if ok && a.phase != attemptFinalizing {
		delete(r.items, orderID)
	}
}

// Active 表示订单仍有本进程 attempt，租约回收应跳过。
func (r *attemptRegistry) Active(orderID int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.items[orderID]
	return ok
}

// MarkSessions 记录在线发送的 session 数。
// 若 ACK 已在发送期间到达，则立即结算。
func (r *attemptRegistry) MarkSessions(orderID int64, sessions int) attemptDecision {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.items[orderID]
	if !ok || a.phase == attemptFinalizing {
		return attemptDecision{orderID: orderID}
	}
	a.sessions = sessions
	a.sessionsKnown = true
	if a.phase == attemptDispatching {
		a.phase = attemptWaiting
	}
	if a.acked < sessions {
		return attemptDecision{orderID: orderID}
	}
	return r.resolveLocked(orderID, a)
}

// Ack 处理 game 发货回执。
// 支持 ACK 早于 MarkSessions：此时只累计计数，等 session 数确定后结算。
func (r *attemptRegistry) Ack(orderID int64, online bool, code int32, reason string) attemptDecision {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.items[orderID]
	if !ok || a.phase == attemptFinalizing {
		return attemptDecision{orderID: orderID}
	}

	if online && code == 0 {
		return r.finishLocked(orderID, a, finalDelivered, "")
	}
	if a.offlineMode {
		// 离线模式下，邮件成功即完成；迟到的在线成功也必须认可，
		// 因为 game 侧按订单号幂等，重复发货不会重复发奖。
		if !online && code == 0 {
			return r.finishLocked(orderID, a, finalDelivered, "")
		}
		if !online {
			return r.finishLocked(orderID, a, finalFailed, deliveryReason("offline mail delivery", reason))
		}
		// 迟到的在线失败回执不应否决已经发出的离线邮件。
		return attemptDecision{orderID: orderID}
	}

	a.acked++
	if !online && code == 0 {
		a.offline++
	}
	if a.sessionsKnown && a.acked >= a.sessions {
		return r.resolveLocked(orderID, a)
	}
	return attemptDecision{orderID: orderID}
}

// Timeout 处理等待 ACK 超时。
func (r *attemptRegistry) Timeout(orderID int64) attemptDecision {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.items[orderID]
	if !ok || a.phase == attemptFinalizing {
		return attemptDecision{orderID: orderID}
	}
	if a.offlineMode {
		return r.finishLocked(orderID, a, finalFailed, "offline mail delivery ack timeout")
	}
	if a.offline > 0 {
		return r.switchOfflineLocked(orderID, a)
	}
	return r.finishLocked(orderID, a, finalFailed, "game delivery ack timeout")
}

// SwitchOffline 把现有 attempt 切换为离线邮件模式。
// 返回 false 表示 attempt 已被迟到 ACK 结算，调用方不要再发送邮件。
func (r *attemptRegistry) SwitchOffline(orderID int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.items[orderID]
	if !ok || a.phase == attemptFinalizing || a.offlineMode {
		return ok && a.phase != attemptFinalizing
	}
	a.offlineMode = true
	a.sessionsKnown = true
	a.sessions = 1
	a.acked = 0
	a.offline = 0
	a.phase = attemptWaiting
	stopTimer(a)
	return true
}

// Fail 在发送失败或没有可用 game 时直接生成失败结果。
func (r *attemptRegistry) Fail(orderID int64, reason string) attemptDecision {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.items[orderID]
	if !ok || a.phase == attemptFinalizing {
		return attemptDecision{orderID: orderID}
	}
	return r.finishLocked(orderID, a, finalFailed, reason)
}

// AttachTimer 绑定超时定时器。
// 若 attempt 已在定时器创建前结算，返回 false，调用方应立即 Stop。
func (r *attemptRegistry) AttachTimer(orderID int64, timer *time.Timer) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.items[orderID]
	if !ok || a.phase == attemptFinalizing {
		return false
	}
	a.timer = timer
	return true
}

// PendingFinalizations 返回当前可以重试持久化的最终结果。
func (r *attemptRegistry) PendingFinalizations(now time.Time, limit int) []finalizeTask {
	r.mu.Lock()
	defer r.mu.Unlock()
	if limit <= 0 {
		limit = 100
	}
	out := make([]finalizeTask, 0, limit)
	for orderID, a := range r.items {
		if a.phase != attemptFinalizing {
			continue
		}
		if !a.final.nextRetry.IsZero() && a.final.nextRetry.After(now) {
			continue
		}
		out = append(out, finalizeTask{orderID: orderID, result: a.final})
		if len(out) >= limit {
			break
		}
	}
	return out
}

// CompleteFinalize 在最终状态成功写入或已被其它路径处理后删除 attempt。
func (r *attemptRegistry) CompleteFinalize(orderID int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.items, orderID)
}

// RetryFinalize 保留最终结果，等待下一轮补偿。
func (r *attemptRegistry) RetryFinalize(orderID int64, next time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a, ok := r.items[orderID]; ok && a.phase == attemptFinalizing {
		a.final.nextRetry = next
	}
}

// FinalizingCount 返回待持久化数量，用于指标。
func (r *attemptRegistry) FinalizingCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, a := range r.items {
		if a.phase == attemptFinalizing {
			n++
		}
	}
	return n
}

func (r *attemptRegistry) resolveLocked(orderID int64, a *deliveryAttempt) attemptDecision {
	if a.offline > 0 {
		return r.switchOfflineLocked(orderID, a)
	}
	return r.finishLocked(orderID, a, finalFailed, deliveryReason("all game delivery failed", ""))
}

func (r *attemptRegistry) switchOfflineLocked(orderID int64, a *deliveryAttempt) attemptDecision {
	stopTimer(a)
	a.phase = attemptWaiting
	a.offlineMode = true
	a.sessionsKnown = true
	a.sessions = 1
	a.acked = 0
	a.offline = 0
	return attemptDecision{orderID: orderID, action: attemptSendOffline}
}

func (r *attemptRegistry) finishLocked(orderID int64, a *deliveryAttempt, kind finalKind, reason string) attemptDecision {
	stopTimer(a)
	a.phase = attemptFinalizing
	a.final = finalResult{kind: kind, reason: reason}
	return attemptDecision{
		orderID: orderID,
		action:  attemptPersist,
		result:  a.final,
	}
}

func stopTimer(a *deliveryAttempt) {
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
}

func deliveryReason(prefix, detail string) string {
	if detail == "" {
		return prefix
	}
	return prefix + ": " + detail
}
