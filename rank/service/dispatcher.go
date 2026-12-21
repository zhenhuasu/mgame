package service

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zhenhuasu/mgame/rank/model"
)

const (
	defaultUpdateWorkers  = 4
	defaultUpdateQueue    = 1024
	defaultQueryWorkers   = 4
	defaultQueryQueue     = 1024
	defaultNotifyInterval = 100 * time.Millisecond
	defaultNotifyPending  = 1024
	defaultUpdateTimeout  = 3 * time.Second
	defaultQueryTimeout   = 2 * time.Second
)

// DispatcherOptions 控制 rank 内部异步调度的并发、队列与超时。
type DispatcherOptions struct {
	// Workers 更新分片 worker 数；同一 roleID 固定落到同一 shard。
	Workers int
	// QueueSize 每个更新 shard 的最大待处理操作数。
	QueueSize int
	// QueryWorkers 查询 worker 数。
	QueryWorkers int
	// QueryQueueSize 查询队列长度，满时立即拒绝。
	QueryQueueSize int
	// NotifyInterval 排名变化通知合并窗口。
	NotifyInterval time.Duration
	// NotifyMaxPending 通知合并器最多缓存的 (roleID,board) 数。
	NotifyMaxPending int
	// UpdateTimeout 单次更新任务从入队到完成的超时。
	UpdateTimeout time.Duration
	// QueryTimeout 单次查询任务从入队到完成的超时。
	QueryTimeout time.Duration
}

// ApplyDefaults 填充调度默认值。
func (o *DispatcherOptions) ApplyDefaults() {
	if o.Workers <= 0 {
		o.Workers = defaultUpdateWorkers
	}
	if o.QueueSize <= 0 {
		o.QueueSize = defaultUpdateQueue
	}
	if o.QueryWorkers <= 0 {
		o.QueryWorkers = defaultQueryWorkers
	}
	if o.QueryQueueSize <= 0 {
		o.QueryQueueSize = defaultQueryQueue
	}
	if o.NotifyInterval <= 0 {
		o.NotifyInterval = defaultNotifyInterval
	}
	if o.NotifyMaxPending <= 0 {
		o.NotifyMaxPending = defaultNotifyPending
	}
	if o.UpdateTimeout <= 0 {
		o.UpdateTimeout = defaultUpdateTimeout
	}
	if o.QueryTimeout <= 0 {
		o.QueryTimeout = defaultQueryTimeout
	}
}

// Dispatcher 把 Redis I/O 移出 cellnet 全局事件队列：
// 更新按 roleID 分片保序，查询使用独立有界 worker，排名变化异步合并广播。
type Dispatcher struct {
	mgr *RankManager
	opt DispatcherOptions

	shards     []*updateShard
	queryQueue chan listTask
	notify     *changeNotifier

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	stateMu sync.Mutex
	started atomic.Bool
	closed  atomic.Bool
}

// NewDispatcher 创建调度器；调用方须在启动网络前 SetBroadcaster 并 Start。
func NewDispatcher(mgr *RankManager, opt DispatcherOptions) *Dispatcher {
	if mgr == nil {
		panic("rank dispatcher: nil manager")
	}
	opt.ApplyDefaults()

	d := &Dispatcher{
		mgr:        mgr,
		opt:        opt,
		shards:     make([]*updateShard, opt.Workers),
		queryQueue: make(chan listTask, opt.QueryQueueSize),
		notify:     newChangeNotifier(opt.NotifyInterval, opt.NotifyMaxPending),
	}
	for i := range d.shards {
		d.shards[i] = newUpdateShard(d, opt.QueueSize)
	}
	return d
}

// SetBroadcaster 注入合并通知的广播实现；须在 Start 之前调用。
func (d *Dispatcher) SetBroadcaster(b ChangeBroadcaster) {
	d.notify.SetBroadcaster(b)
}

// Start 启动更新、查询与通知 worker；重复调用安全。
func (d *Dispatcher) Start(ctx context.Context) {
	d.stateMu.Lock()
	defer d.stateMu.Unlock()

	if d.closed.Load() || d.started.Load() {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	d.ctx, d.cancel = context.WithCancel(ctx)
	d.started.Store(true)

	for _, s := range d.shards {
		d.wg.Add(1)
		go s.run()
	}
	for i := 0; i < d.opt.QueryWorkers; i++ {
		d.wg.Add(1)
		go d.runQuery()
	}
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		d.notify.run(d.ctx)
	}()
}

// Close 停止接收新任务并等待 worker 退出；正在执行的 Redis 操作由 ctx 取消。
func (d *Dispatcher) Close() {
	d.stateMu.Lock()
	if !d.closed.Swap(true) {
		if d.cancel != nil {
			d.cancel()
		}
	}
	d.stateMu.Unlock()
	d.wg.Wait()
}

// RankChanged 实现 Notifier：只入通知合并器，不在更新 worker 内直接广播。
func (d *Dispatcher) RankChanged(roleID int64, board model.Board, oldRank, newRank int32, score int64) {
	if !d.started.Load() || d.closed.Load() {
		return
	}
	d.notify.Enqueue(model.RankChange{
		RoleID:  roleID,
		Board:   board,
		OldRank: oldRank,
		NewRank: newRank,
		Score:   score,
	})
}

// SubmitUpdate 提交一次更新；队列满或调度器关闭时返回 false。
// done 只在任务真正执行后调用；被合并掉的中间 overwrite 不会回调。
func (d *Dispatcher) SubmitUpdate(board model.Board, profile model.Profile, mode model.UpdateMode, value int64, done func(model.UpdateResult, error)) bool {
	if !d.started.Load() || d.closed.Load() {
		rankQueueDropped.WithLabelValues("update", "closed").Inc()
		return false
	}
	now := time.Now()
	task := updateTask{
		board:      board,
		profile:    profile,
		mode:       mode,
		value:      value,
		enqueuedAt: now,
		deadline:   now.Add(d.opt.UpdateTimeout),
		done:       done,
	}
	shard := d.shards[shardIndex(profile.RoleID, len(d.shards))]
	if !shard.enqueue(task) {
		rankQueueDropped.WithLabelValues("update", "full").Inc()
		return false
	}
	return true
}

// SubmitList 提交一次查询；队列满或调度器关闭时返回 false。
func (d *Dispatcher) SubmitList(board model.Board, offset, limit int, roleID int64, done func(model.ListResult, error)) bool {
	if !d.started.Load() || d.closed.Load() {
		rankQueueDropped.WithLabelValues("list", "closed").Inc()
		return false
	}
	now := time.Now()
	task := listTask{
		board:      board,
		offset:     offset,
		limit:      limit,
		roleID:     roleID,
		enqueuedAt: now,
		deadline:   now.Add(d.opt.QueryTimeout),
		done:       done,
	}
	select {
	case d.queryQueue <- task:
		return true
	default:
		rankQueueDropped.WithLabelValues("list", "full").Inc()
		return false
	}
}

func (d *Dispatcher) runQuery() {
	defer d.wg.Done()
	for {
		select {
		case <-d.ctx.Done():
			return
		case task := <-d.queryQueue:
			d.executeList(task)
		}
	}
}

func (d *Dispatcher) executeUpdate(task updateTask) {
	rankQueueWait.WithLabelValues("update").Observe(time.Since(task.enqueuedAt).Seconds())

	ctx, cancel := context.WithDeadline(d.ctx, task.deadline)
	defer cancel()
	start := time.Now()
	res, err := d.mgr.Update(ctx, task.board, task.profile, task.mode, task.value)
	result := "ok"
	if err != nil {
		result = "failed"
	}
	observeOperation("update", result, start)
	if task.done != nil {
		task.done(res, err)
	}
}

func (d *Dispatcher) executeList(task listTask) {
	rankQueueWait.WithLabelValues("list").Observe(time.Since(task.enqueuedAt).Seconds())

	ctx, cancel := context.WithDeadline(d.ctx, task.deadline)
	defer cancel()
	start := time.Now()
	res, err := d.mgr.List(ctx, task.board, task.offset, task.limit, task.roleID)
	result := "ok"
	if err != nil {
		result = "failed"
	}
	observeOperation("list", result, start)
	if task.done != nil {
		task.done(res, err)
	}
}

func shardIndex(roleID int64, n int) int {
	if n <= 1 {
		return 0
	}
	return int(uint64(roleID) % uint64(n))
}

type updateTask struct {
	board      model.Board
	profile    model.Profile
	mode       model.UpdateMode
	value      int64
	enqueuedAt time.Time
	deadline   time.Time
	done       func(model.UpdateResult, error)
}

type listTask struct {
	board      model.Board
	offset     int
	limit      int
	roleID     int64
	enqueuedAt time.Time
	deadline   time.Time
	done       func(model.ListResult, error)
}

// updateShard 单 worker 分片：同一 roleID 的更新串行执行。
// pending 以 roleID 为 key，保留该角色尚未执行的完整操作顺序；连续同榜单 overwrite 可合并。
type updateShard struct {
	d   *Dispatcher
	max int

	mu      sync.Mutex
	pending map[int64][]updateTask
	order   []int64
	head    int
	queued  map[int64]bool
	size    int
	wake    chan struct{}
}

func newUpdateShard(d *Dispatcher, max int) *updateShard {
	return &updateShard{
		d:       d,
		max:     max,
		pending: make(map[int64][]updateTask),
		queued:  make(map[int64]bool),
		wake:    make(chan struct{}, 1),
	}
}

// enqueue 在锁内合并/追加任务；只有容量不足且无法合并时返回 false。
func (s *updateShard) enqueue(task updateTask) bool {
	key := task.profile.RoleID

	s.mu.Lock()
	ops := s.pending[key]
	if n := len(ops); n > 0 && task.mode == model.UpdateOverwrite &&
		ops[n-1].mode == model.UpdateOverwrite && ops[n-1].board == task.board {
		ops[n-1] = task
		s.pending[key] = ops
		s.signalLocked()
		s.mu.Unlock()
		return true
	}
	if s.size >= s.max {
		s.mu.Unlock()
		return false
	}
	ops = append(ops, task)
	s.pending[key] = ops
	s.size++
	if !s.queued[key] {
		s.queued[key] = true
		s.order = append(s.order, key)
	}
	s.signalLocked()
	s.mu.Unlock()
	return true
}

func (s *updateShard) signalLocked() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// pop 取出下一个角色的待执行操作；调用方持有这些操作直到执行完成。
func (s *updateShard) pop() ([]updateTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for s.head < len(s.order) {
		key := s.order[s.head]
		s.head++
		ops, ok := s.pending[key]
		if !ok || len(ops) == 0 {
			continue
		}
		delete(s.pending, key)
		s.queued[key] = false
		s.size -= len(ops)

		if s.head > 0 && s.head >= len(s.order) {
			s.order = s.order[:0]
			s.head = 0
		} else if s.head > 1024 && s.head*2 >= len(s.order) {
			s.order = append([]int64(nil), s.order[s.head:]...)
			s.head = 0
		}
		return ops, true
	}
	s.order = s.order[:0]
	s.head = 0
	return nil, false
}

func (s *updateShard) run() {
	defer s.d.wg.Done()
	for {
		ops, ok := s.pop()
		if ok {
			for _, task := range ops {
				if s.d.ctx.Err() != nil {
					return
				}
				s.d.executeUpdate(task)
			}
			continue
		}
		select {
		case <-s.d.ctx.Done():
			return
		case <-s.wake:
		}
	}
}
