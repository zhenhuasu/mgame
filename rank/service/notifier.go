package service

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/zhenhuasu/mgame/rank/model"
)

// ChangeBroadcaster 接收合并后的排名变化；由 handler 实现并负责发送给已握手 game。
type ChangeBroadcaster interface {
	BroadcastRankChanges(changes []model.RankChange)
}

type changeKey struct {
	roleID int64
	board  model.Board
}

// changeNotifier 在固定窗口内按 (roleID, board) 合并排名变化。
// 合并时保留首次变化的 OldRank 与最后一次的 NewRank/Score，避免高频波动放大广播。
type changeNotifier struct {
	interval   time.Duration
	maxPending int

	mu          sync.Mutex
	pending     map[changeKey]model.RankChange
	broadcaster ChangeBroadcaster
}

func newChangeNotifier(interval time.Duration, maxPending int) *changeNotifier {
	return &changeNotifier{
		interval:   interval,
		maxPending: maxPending,
		pending:    make(map[changeKey]model.RankChange),
	}
}

// SetBroadcaster 注入广播实现；须在 Start 之前调用。
func (n *changeNotifier) SetBroadcaster(b ChangeBroadcaster) {
	n.mu.Lock()
	n.broadcaster = b
	n.mu.Unlock()
}

// Enqueue 非阻塞地记录一次变化；同一 key 只保留合并后的最终状态。
func (n *changeNotifier) Enqueue(change model.RankChange) {
	key := changeKey{roleID: change.RoleID, board: change.Board}

	n.mu.Lock()
	if cur, ok := n.pending[key]; ok {
		cur.NewRank = change.NewRank
		cur.Score = change.Score
		n.pending[key] = cur
		n.mu.Unlock()
		return
	}
	if len(n.pending) >= n.maxPending {
		n.mu.Unlock()
		rankNotifyDropped.WithLabelValues("full").Inc()
		return
	}
	n.pending[key] = change
	n.mu.Unlock()
}

// run 周期刷新合并窗口；ctx 取消时尽力刷新一次后退出。
func (n *changeNotifier) run(ctx context.Context) {
	if n.interval <= 0 {
		n.interval = 100 * time.Millisecond
	}
	ticker := time.NewTicker(n.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			n.flush()
			return
		case <-ticker.C:
			n.flush()
		}
	}
}

// flush 将当前窗口内的变化合并后交给 broadcaster。
// 最终排名未变化的记录会被丢弃，避免中间往返产生无效通知。
func (n *changeNotifier) flush() {
	n.mu.Lock()
	if len(n.pending) == 0 {
		n.mu.Unlock()
		return
	}
	pending := n.pending
	n.pending = make(map[changeKey]model.RankChange, len(pending))
	b := n.broadcaster
	n.mu.Unlock()

	changes := make([]model.RankChange, 0, len(pending))
	for _, c := range pending {
		if c.OldRank == c.NewRank {
			continue
		}
		changes = append(changes, c)
	}
	if len(changes) == 0 {
		return
	}

	// 固定排序便于测试与多实例日志对照；board 与 roleID 均为低基数/单次输出。
	sort.Slice(changes, func(i, j int) bool {
		if changes[i].RoleID != changes[j].RoleID {
			return changes[i].RoleID < changes[j].RoleID
		}
		return changes[i].Board < changes[j].Board
	})

	if b == nil {
		rankNotifyDropped.WithLabelValues("no_broadcaster").Add(float64(len(changes)))
		return
	}
	b.BroadcastRankChanges(changes)
}
