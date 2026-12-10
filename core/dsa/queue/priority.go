package queue

// Priority 是泛型二叉堆优先队列，实现 dsa.Container。
//
// less 定义元素优先级：less(a, b) 为 true 表示 a 应排在 b 前面。
// 使用最小堆语义时传入 a < b；使用最大堆语义时传入 a > b。
// less 必须满足严格弱序，并且在同一队列生命周期内保持一致。
//
// Push/Pop 为 O(log n)，Peek 为 O(1)，Range 为 O(n)。
// 注意 Range 按底层堆数组顺序遍历，不保证优先级顺序。
//
// Priority 的零值不可直接使用，必须通过 NewPriority 注入比较函数。
// 它不是并发安全的；并发访问请使用 SyncPriority 包装。
type Priority[T any] struct {
	items []T
	less  func(a, b T) bool
}

// NewPriority 创建优先队列。
//
// less 不能为 nil，否则后续 Push/Pop 无法维护堆序；nil 会立即 panic。
func NewPriority[T any](less func(a, b T) bool) *Priority[T] {
	if less == nil {
		panic("queue: nil less function")
	}
	return &Priority[T]{less: less}
}

// Push 插入一个元素并维护堆序，时间复杂度 O(log n)。
func (p *Priority[T]) Push(v T) {
	p.items = append(p.items, v)
	p.up(len(p.items) - 1)
}

// Add 按参数顺序插入多个元素，等价于对每个元素调用 Push。
func (p *Priority[T]) Add(vs ...T) {
	for _, v := range vs {
		p.Push(v)
	}
}

// Peek 读取优先级最高的元素但不删除；空队列返回零值和 false。
func (p *Priority[T]) Peek() (T, bool) {
	if len(p.items) == 0 {
		var zero T
		return zero, false
	}
	return p.items[0], true
}

// Pop 删除并返回优先级最高的元素；空队列返回零值和 false。
//
// 实现方式是把堆顶与最后一个元素交换，缩短切片后对堆顶执行下沉。
func (p *Priority[T]) Pop() (T, bool) {
	n := len(p.items)
	if n == 0 {
		var zero T
		return zero, false
	}

	top := p.items[0]
	last := n - 1
	p.items[0] = p.items[last]

	var zero T
	p.items[last] = zero
	p.items = p.items[:last]

	if last > 0 {
		p.down(0)
	}
	return top, true
}

// Size 返回当前元素数量。
func (p *Priority[T]) Size() int {
	return len(p.items)
}

// Empty 判断优先队列是否为空。
func (p *Priority[T]) Empty() bool {
	return len(p.items) == 0
}

// Clear 清空全部元素并保留底层容量，便于后续复用。
func (p *Priority[T]) Clear() {
	clear(p.items)
	p.items = p.items[:0]
}

// Range 按底层堆数组顺序遍历元素；f 返回 false 时提前结束。
//
// 该顺序不是优先级顺序。如果需要按优先级顺序消费，请循环调用 Pop。
// 遍历期间不要修改队列。
func (p *Priority[T]) Range(f func(T) bool) {
	for _, v := range p.items {
		if !f(v) {
			return
		}
	}
}

// up 将下标 i 的元素上浮到满足堆序的位置。
func (p *Priority[T]) up(i int) {
	for i > 0 {
		parent := (i - 1) / 2
		if !p.less(p.items[i], p.items[parent]) {
			return
		}
		p.items[i], p.items[parent] = p.items[parent], p.items[i]
		i = parent
	}
}

// down 将下标 i 的元素下沉到满足堆序的位置。
func (p *Priority[T]) down(i int) {
	n := len(p.items)
	for {
		left := 2*i + 1
		if left >= n {
			return
		}

		smallest := left
		right := left + 1
		if right < n && p.less(p.items[right], p.items[left]) {
			smallest = right
		}
		if !p.less(p.items[smallest], p.items[i]) {
			return
		}

		p.items[i], p.items[smallest] = p.items[smallest], p.items[i]
		i = smallest
	}
}
