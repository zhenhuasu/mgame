package queue

import (
	"sync"

	"github.com/zhenhuasu/mgame/core/dsa"
)

// Sync 用互斥锁包装任意 dsa.Queue，使其方法可以被多个 goroutine 并发调用。
//
// Sync 不改变底层队列的语义，也不会复制元素。Range 采用快照方式：
// 先在锁内收集当前元素，再释放锁执行回调，因此回调内可以安全调用 Sync 的
// 其他方法，且不会与遍历期间的其他写入交错。
//
// Sync 的零值不可直接使用，必须通过 NewSync 注入底层队列。
type Sync[T any] struct {
	mu sync.Mutex
	q  dsa.Queue[T]
}

// NewSync 创建并发安全队列包装器。
//
// q 不能为 nil，否则会 panic。传入 nil 通常意味着装配错误，尽早失败更容易定位。
func NewSync[T any](q dsa.Queue[T]) *Sync[T] {
	if q == nil {
		panic("queue: nil queue")
	}
	return &Sync[T]{q: q}
}

// Add 并发安全地把多个元素追加到队尾。
func (s *Sync[T]) Add(vs ...T) {
	s.mu.Lock()
	s.q.Add(vs...)
	s.mu.Unlock()
}

// PushLast 并发安全地在队尾追加元素。
func (s *Sync[T]) PushLast(v T) {
	s.mu.Lock()
	s.q.PushLast(v)
	s.mu.Unlock()
}

// PeekFirst 并发安全地读取队首元素；空队列返回零值和 false。
func (s *Sync[T]) PeekFirst() (T, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.q.PeekFirst()
}

// PollFirst 并发安全地删除并返回队首元素；空队列返回零值和 false。
func (s *Sync[T]) PollFirst() (T, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.q.PollFirst()
}

// RemoveFirst 并发安全地删除队首元素；空队列时不做任何事。
func (s *Sync[T]) RemoveFirst() {
	s.mu.Lock()
	s.q.RemoveFirst()
	s.mu.Unlock()
}

// Size 并发安全地返回当前元素数量。
func (s *Sync[T]) Size() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.q.Size()
}

// Empty 并发安全地判断队列是否为空。
func (s *Sync[T]) Empty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.q.Empty()
}

// Clear 并发安全地清空队列。
func (s *Sync[T]) Clear() {
	s.mu.Lock()
	s.q.Clear()
	s.mu.Unlock()
}

// Range 并发安全地遍历队列快照；f 返回 false 时提前结束。
//
// 快照在锁内生成，回调在锁外执行，因此回调内调用 Sync 的方法不会死锁。
// 快照不反映遍历期间其他 goroutine 的写入。
func (s *Sync[T]) Range(f func(T) bool) {
	s.mu.Lock()
	items := make([]T, 0, s.q.Size())
	s.q.Range(func(v T) bool {
		items = append(items, v)
		return true
	})
	s.mu.Unlock()

	for _, v := range items {
		if !f(v) {
			return
		}
	}
}

// SyncPriority 用互斥锁包装 Priority，使其方法可以被多个 goroutine 并发调用。
//
// 与 Sync 一样，Range 使用锁内快照、锁外回调，避免回调重入死锁。
//
// SyncPriority 的零值不可直接使用，必须通过 NewSyncPriority 注入优先队列。
type SyncPriority[T any] struct {
	mu sync.Mutex
	q  *Priority[T]
}

// NewSyncPriority 创建并发安全优先队列包装器。
//
// q 不能为 nil，否则会 panic。
func NewSyncPriority[T any](q *Priority[T]) *SyncPriority[T] {
	if q == nil {
		panic("queue: nil priority queue")
	}
	return &SyncPriority[T]{q: q}
}

// Push 并发安全地插入一个元素。
func (s *SyncPriority[T]) Push(v T) {
	s.mu.Lock()
	s.q.Push(v)
	s.mu.Unlock()
}

// Add 并发安全地插入多个元素。
func (s *SyncPriority[T]) Add(vs ...T) {
	s.mu.Lock()
	s.q.Add(vs...)
	s.mu.Unlock()
}

// Peek 并发安全地读取优先级最高的元素；空队列返回零值和 false。
func (s *SyncPriority[T]) Peek() (T, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.q.Peek()
}

// Pop 并发安全地删除并返回优先级最高的元素；空队列返回零值和 false。
func (s *SyncPriority[T]) Pop() (T, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.q.Pop()
}

// Size 并发安全地返回当前元素数量。
func (s *SyncPriority[T]) Size() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.q.Size()
}

// Empty 并发安全地判断优先队列是否为空。
func (s *SyncPriority[T]) Empty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.q.Empty()
}

// Clear 并发安全地清空优先队列。
func (s *SyncPriority[T]) Clear() {
	s.mu.Lock()
	s.q.Clear()
	s.mu.Unlock()
}

// Range 并发安全地遍历优先队列快照；f 返回 false 时提前结束。
//
// 快照保持 Priority 的底层堆数组顺序，不保证优先级顺序。
func (s *SyncPriority[T]) Range(f func(T) bool) {
	s.mu.Lock()
	items := make([]T, 0, s.q.Size())
	s.q.Range(func(v T) bool {
		items = append(items, v)
		return true
	})
	s.mu.Unlock()

	for _, v := range items {
		if !f(v) {
			return
		}
	}
}
