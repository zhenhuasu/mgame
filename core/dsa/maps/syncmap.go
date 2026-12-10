package maps

import (
	"sync"

	"github.com/zhenhuasu/mgame/core/dsa"
)

// SyncMap 用读写锁包装任意 dsa.Map，使其方法可以被多个 goroutine 并发调用。
//
// SyncMap 不改变底层 Map 的语义，也不会复制元素。Range 采用快照方式：
// 先在锁内收集当前键值对，再释放锁执行回调，因此回调内可以安全调用 SyncMap 的
// 其他方法，且不会与遍历期间的其他写入交错。
//
// SyncMap 的零值不可直接使用，必须通过 NewSyncMap 注入底层 Map。
type SyncMap[K comparable, V any] struct {
	mu sync.RWMutex
	m  dsa.Map[K, V]
}

// NewSyncMap 创建并发安全 Map 包装器。
//
// m 不能为 nil，否则会 panic。传入 nil 通常意味着装配错误，尽早失败更容易定位。
func NewSyncMap[K comparable, V any](m dsa.Map[K, V]) *SyncMap[K, V] {
	if m == nil {
		panic("maps: nil map")
	}
	return &SyncMap[K, V]{m: m}
}

// Empty 并发安全地判断 Map 是否为空。
func (s *SyncMap[K, V]) Empty() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.m.Empty()
}

// Size 并发安全地返回键值对数量。
func (s *SyncMap[K, V]) Size() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.m.Size()
}

// HasKey 并发安全地判断 key 是否存在。
func (s *SyncMap[K, V]) HasKey(k K) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.m.HasKey(k)
}

// Keys 并发安全地返回所有 key 的副本。
func (s *SyncMap[K, V]) Keys() []K {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.m.Keys()
}

// Load 并发安全地返回 key 对应的值和是否存在。
func (s *SyncMap[K, V]) Load(k K) (V, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.m.Load(k)
}

// Get 并发安全地返回 key 对应的值；key 不存在时返回零值。
func (s *SyncMap[K, V]) Get(k K) V {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.m.Get(k)
}

// Range 并发安全地遍历键值对快照；f 返回 false 时提前结束。
//
// 快照在锁内生成，回调在锁外执行，因此回调内调用 SyncMap 的方法不会死锁。
// 快照不反映遍历期间其他 goroutine 的写入。
func (s *SyncMap[K, V]) Range(f func(K, V) bool) {
	type entry struct {
		k K
		v V
	}

	s.mu.RLock()
	entries := make([]entry, 0, s.m.Size())
	s.m.Range(func(k K, v V) bool {
		entries = append(entries, entry{k: k, v: v})
		return true
	})
	s.mu.RUnlock()

	for _, e := range entries {
		if !f(e.k, e.v) {
			return
		}
	}
}

// Dump 并发安全地返回当前内容的副本。
func (s *SyncMap[K, V]) Dump() map[K]V {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.m.Dump()
}

// String 并发安全地返回底层 Map 的格式化结果。
func (s *SyncMap[K, V]) String() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.m.String()
}

// Store 并发安全地写入键值对。
func (s *SyncMap[K, V]) Store(k K, v V) {
	s.mu.Lock()
	s.m.Store(k, v)
	s.mu.Unlock()
}

// Delete 并发安全地删除 key。
func (s *SyncMap[K, V]) Delete(k K) {
	s.mu.Lock()
	s.m.Delete(k)
	s.mu.Unlock()
}

// Clear 并发安全地清空 Map。
func (s *SyncMap[K, V]) Clear() {
	s.mu.Lock()
	s.m.Clear()
	s.mu.Unlock()
}

// LoadOrStore 返回 key 对应的已有值；key 不存在时写入并返回 v。
//
// 第二个返回值表示值是否已存在：true 表示返回的是已有值，false 表示本次写入。
func (s *SyncMap[K, V]) LoadOrStore(k K, v V) (V, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if old, ok := s.m.Load(k); ok {
		return old, true
	}
	s.m.Store(k, v)
	return v, false
}

// LoadAndDelete 删除 key 并返回旧值。
//
// 第二个返回值表示 key 是否存在。
func (s *SyncMap[K, V]) LoadAndDelete(k K) (V, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	v, ok := s.m.Load(k)
	if ok {
		s.m.Delete(k)
	}
	return v, ok
}

// Raise 返回底层可写 Map。
//
// Raise 不复制数据，也不加锁。调用方必须保证在通过返回的 Map 访问数据期间，
// 没有其他 goroutine 通过 SyncMap 并发访问同一份数据。
func (s *SyncMap[K, V]) Raise() dsa.Map[K, V] {
	return s.m
}
