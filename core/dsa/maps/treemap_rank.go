package maps

// FindNth 返回按 less 升序排列的第 n 个键值对，n 从 0 开始。
//
// n 越界时返回零值和 false。
func (m *TreeMap[K, V]) FindNth(n int) (K, V, bool) {
	if n < 0 || n >= m.Size() {
		var zeroK K
		var zeroV V
		return zeroK, zeroV, false
	}

	for cur := m.root; cur != nil; {
		leftSize := avlSize(cur.left)
		switch {
		case n < leftSize:
			cur = cur.left
		case n == leftSize:
			return cur.key, cur.value, true
		default:
			n -= leftSize + 1
			cur = cur.right
		}
	}

	var zeroK K
	var zeroV V
	return zeroK, zeroV, false
}

// Forecast 返回小于 k 的 key 数量，并报告 k 是否存在。
//
// 返回值 n 等价于 k 在升序序列中的 0-based 插入位置。
func (m *TreeMap[K, V]) Forecast(k K) (n int, exist bool) {
	for cur := m.root; cur != nil; {
		switch {
		case m.less(k, cur.key):
			cur = cur.left
		case m.less(cur.key, k):
			n += avlSize(cur.left) + 1
			cur = cur.right
		default:
			n += avlSize(cur.left)
			return n, true
		}
	}
	return n, false
}
