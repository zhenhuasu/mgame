package maps

import (
	"fmt"
	"strings"
)

// RangeTail 按 less 升序遍历 key >= k 的值；f 返回 false 时停止遍历。
//
// 遍历从第一个不小于 k 的 key 开始，包含 key 恰好等于 k 的元素。
func (m *TreeMap[K, V]) RangeTail(k K, f func(V) bool) {
	m.rangeTail(m.root, k, f)
}

func (m *TreeMap[K, V]) rangeTail(n *avlNode[K, V], k K, f func(V) bool) bool {
	if n == nil {
		return true
	}
	if m.less(n.key, k) {
		return m.rangeTail(n.right, k, f)
	}
	if !m.rangeTail(n.left, k, f) {
		return false
	}
	if !f(n.value) {
		return false
	}
	return m.rangeTail(n.right, k, f)
}

// FirstKey 返回最小的 key；空 Map 返回零值和 false。
func (m *TreeMap[K, V]) FirstKey() (K, bool) {
	if m.root == nil {
		var zero K
		return zero, false
	}
	return minNode(m.root).key, true
}

// LastKey 返回最大的 key；空 Map 返回零值和 false。
func (m *TreeMap[K, V]) LastKey() (K, bool) {
	if m.root == nil {
		var zero K
		return zero, false
	}
	return maxNode(m.root).key, true
}

// Floor 返回不大于 k 的最大 key 及其值；不存在时返回零值和 false。
func (m *TreeMap[K, V]) Floor(k K) (K, V, bool) {
	var best *avlNode[K, V]
	for n := m.root; n != nil; {
		switch {
		case m.less(n.key, k):
			best = n
			n = n.right
		case m.less(k, n.key):
			n = n.left
		default:
			return n.key, n.value, true
		}
	}
	if best == nil {
		var zeroK K
		var zeroV V
		return zeroK, zeroV, false
	}
	return best.key, best.value, true
}

// Ceiling 返回不小于 k 的最小 key 及其值；不存在时返回零值和 false。
func (m *TreeMap[K, V]) Ceiling(k K) (K, V, bool) {
	var best *avlNode[K, V]
	for n := m.root; n != nil; {
		switch {
		case m.less(k, n.key):
			best = n
			n = n.left
		case m.less(n.key, k):
			n = n.right
		default:
			return n.key, n.value, true
		}
	}
	if best == nil {
		var zeroK K
		var zeroV V
		return zeroK, zeroV, false
	}
	return best.key, best.value, true
}

// PrettyString 按 key 升序返回 `{k: v, ...}` 形式的字符串。
func (m *TreeMap[K, V]) PrettyString() string {
	var b strings.Builder
	b.WriteByte('{')
	first := true
	m.Range(func(k K, v V) bool {
		if !first {
			b.WriteString(", ")
		}
		first = false
		fmt.Fprintf(&b, "%v: %v", k, v)
		return true
	})
	b.WriteByte('}')
	return b.String()
}

func maxNode[K comparable, V any](n *avlNode[K, V]) *avlNode[K, V] {
	for n.right != nil {
		n = n.right
	}
	return n
}
