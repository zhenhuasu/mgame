package maps

// TreeMap 是基于 AVL 树的有序 Map 实现，满足 dsa.NavigableMap 和 dsa.RankMap。
//
// 键顺序由构造时传入的 less 决定，因此 K 不要求实现 constraints.Ordered。
// 节点维护子树大小，FindNth 和 Forecast 均为 O(log n)。
// TreeMap 不是并发安全的；多 goroutine 同时访问时请使用 SyncMap 包装。
//
// TreeMap 的零值不可使用，必须通过 NewTreeMap 注入比较函数。
type TreeMap[K comparable, V any] struct {
	less func(K, K) bool
	root *avlNode[K, V]
}

// NewTreeMap 创建有序 Map。
//
// less 必须定义严格弱序：less(a, a) 必须为 false，且传递性成立。
// less 为 nil 会 panic。
func NewTreeMap[K comparable, V any](less func(K, K) bool) *TreeMap[K, V] {
	if less == nil {
		panic("maps: nil comparator")
	}
	return &TreeMap[K, V]{less: less}
}

// Empty 判断 Map 是否为空。
func (m *TreeMap[K, V]) Empty() bool {
	return m.root == nil
}

// Size 返回键值对数量。
func (m *TreeMap[K, V]) Size() int {
	return avlSize(m.root)
}

// HasKey 判断 key 是否存在。
func (m *TreeMap[K, V]) HasKey(k K) bool {
	_, ok := m.Load(k)
	return ok
}

// Keys 返回按 less 升序排列的 key 副本。
func (m *TreeMap[K, V]) Keys() []K {
	keys := make([]K, 0, m.Size())
	m.Range(func(k K, _ V) bool {
		keys = append(keys, k)
		return true
	})
	return keys
}

// Load 返回 key 对应的值和是否存在。
func (m *TreeMap[K, V]) Load(k K) (V, bool) {
	for n := m.root; n != nil; {
		switch {
		case m.less(k, n.key):
			n = n.left
		case m.less(n.key, k):
			n = n.right
		default:
			return n.value, true
		}
	}
	var zero V
	return zero, false
}

// Get 返回 key 对应的值；key 不存在时返回零值。
func (m *TreeMap[K, V]) Get(k K) V {
	v, _ := m.Load(k)
	return v
}

// Range 按 less 升序遍历所有键值对；f 返回 false 时停止遍历。
//
// 遍历期间不要修改 Map，否则行为未定义。
func (m *TreeMap[K, V]) Range(f func(K, V) bool) {
	m.rangeNode(m.root, f)
}

func (m *TreeMap[K, V]) rangeNode(n *avlNode[K, V], f func(K, V) bool) bool {
	if n == nil {
		return true
	}
	if !m.rangeNode(n.left, f) {
		return false
	}
	if !f(n.key, n.value) {
		return false
	}
	return m.rangeNode(n.right, f)
}

// Dump 返回当前内容的副本。
func (m *TreeMap[K, V]) Dump() map[K]V {
	out := make(map[K]V, m.Size())
	m.Range(func(k K, v V) bool {
		out[k] = v
		return true
	})
	return out
}

// String 返回按 key 升序排列的格式化结果。
func (m *TreeMap[K, V]) String() string {
	return m.PrettyString()
}

// Store 写入键值对，已存在的 key 会被覆盖。
func (m *TreeMap[K, V]) Store(k K, v V) {
	m.root = m.store(m.root, k, v)
}

func (m *TreeMap[K, V]) store(n *avlNode[K, V], k K, v V) *avlNode[K, V] {
	if n == nil {
		return &avlNode[K, V]{key: k, value: v, height: 1, size: 1}
	}

	switch {
	case m.less(k, n.key):
		n.left = m.store(n.left, k, v)
	case m.less(n.key, k):
		n.right = m.store(n.right, k, v)
	default:
		n.value = v
		return n
	}
	return avlRebalance(n)
}

// Delete 删除 key；key 不存在时不做任何事。
func (m *TreeMap[K, V]) Delete(k K) {
	m.root = m.deleteNode(m.root, k)
}

func (m *TreeMap[K, V]) deleteNode(n *avlNode[K, V], k K) *avlNode[K, V] {
	if n == nil {
		return nil
	}

	switch {
	case m.less(k, n.key):
		n.left = m.deleteNode(n.left, k)
	case m.less(n.key, k):
		n.right = m.deleteNode(n.right, k)
	default:
		if n.left == nil {
			return n.right
		}
		if n.right == nil {
			return n.left
		}
		succ := minNode(n.right)
		n.key = succ.key
		n.value = succ.value
		n.right = m.deleteMin(n.right)
	}
	return avlRebalance(n)
}

func (m *TreeMap[K, V]) deleteMin(n *avlNode[K, V]) *avlNode[K, V] {
	if n.left == nil {
		return n.right
	}
	n.left = m.deleteMin(n.left)
	return avlRebalance(n)
}

func minNode[K comparable, V any](n *avlNode[K, V]) *avlNode[K, V] {
	for n.left != nil {
		n = n.left
	}
	return n
}

// Clear 清空 Map。
func (m *TreeMap[K, V]) Clear() {
	m.root = nil
}
