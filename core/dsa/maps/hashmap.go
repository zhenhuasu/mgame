package maps

import "fmt"

// HashMap 是基于原生 map 的无序 Map 实现，满足 dsa.Map。
//
// HashMap 的零值可直接使用，首次 Store 时自动初始化底层 map。
// 遍历顺序不保证，Keys/Range/Dump 的顺序由 Go 运行时决定。
//
// HashMap 不是并发安全的；多 goroutine 同时访问时请使用 SyncMap 包装。
type HashMap[K comparable, V any] struct {
	m map[K]V
}

// NewHashMap 创建带初始容量的 HashMap。
//
// capacity 为负数会 panic。即使不使用该构造函数，HashMap 的零值也可以直接使用。
func NewHashMap[K comparable, V any](capacity int) *HashMap[K, V] {
	if capacity < 0 {
		panic("maps: negative capacity")
	}
	return &HashMap[K, V]{m: make(map[K]V, capacity)}
}

// Empty 判断 Map 是否为空。
func (m *HashMap[K, V]) Empty() bool {
	return len(m.m) == 0
}

// Size 返回键值对数量。
func (m *HashMap[K, V]) Size() int {
	return len(m.m)
}

// HasKey 判断 key 是否存在。
func (m *HashMap[K, V]) HasKey(k K) bool {
	_, ok := m.m[k]
	return ok
}

// Keys 返回所有 key 的副本，顺序不保证。
func (m *HashMap[K, V]) Keys() []K {
	keys := make([]K, 0, len(m.m))
	for k := range m.m {
		keys = append(keys, k)
	}
	return keys
}

// Load 返回 key 对应的值和是否存在。
func (m *HashMap[K, V]) Load(k K) (V, bool) {
	v, ok := m.m[k]
	return v, ok
}

// Get 返回 key 对应的值；key 不存在时返回零值。
func (m *HashMap[K, V]) Get(k K) V {
	return m.m[k]
}

// Range 遍历所有键值对；f 返回 false 时停止遍历。
//
// 遍历期间不要修改 Map，否则行为未定义。
func (m *HashMap[K, V]) Range(f func(K, V) bool) {
	for k, v := range m.m {
		if !f(k, v) {
			return
		}
	}
}

// Dump 返回当前内容的副本。
func (m *HashMap[K, V]) Dump() map[K]V {
	out := make(map[K]V, len(m.m))
	for k, v := range m.m {
		out[k] = v
	}
	return out
}

// String 返回底层 map 的格式化结果，顺序不保证。
func (m *HashMap[K, V]) String() string {
	return fmt.Sprintf("%v", m.m)
}

// Store 写入键值对，已存在的 key 会被覆盖。
func (m *HashMap[K, V]) Store(k K, v V) {
	if m.m == nil {
		m.m = make(map[K]V)
	}
	m.m[k] = v
}

// Delete 删除 key；key 不存在时不做任何事。
func (m *HashMap[K, V]) Delete(k K) {
	delete(m.m, k)
}

// Clear 清空 Map 并保留底层容量。
func (m *HashMap[K, V]) Clear() {
	clear(m.m)
}
