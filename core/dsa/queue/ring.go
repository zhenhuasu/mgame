package queue

// Ring 是动态扩容的循环数组 FIFO 队列，实现 dsa.Queue。
//
// Ring 的零值可直接使用，等价于初始容量为 0；NewRing 仅用于预分配容量。
// 入队和出队均为 O(1) 均摊复杂度，Range 为 O(n)。
//
// Ring 不是并发安全的；多 goroutine 同时访问时请使用 Sync 包装。
type Ring[T any] struct {
	ringBuffer[T]
}

// NewRing 创建初始容量为 capacity 的循环队列。
//
// capacity 为 0 时不预分配内存，首次 PushLast 会自动扩容；capacity 为负数会 panic。
// 即使不使用该构造函数，Ring 的零值也可以直接使用。
func NewRing[T any](capacity int) *Ring[T] {
	return &Ring[T]{ringBuffer: newRingBuffer[T](capacity)}
}

// Add 按参数顺序把多个元素追加到队尾，等价于对每个元素调用 PushLast。
func (q *Ring[T]) Add(vs ...T) {
	for _, v := range vs {
		q.PushLast(v)
	}
}

// PushLast 在队尾追加元素，均摊时间复杂度 O(1)。
func (q *Ring[T]) PushLast(v T) {
	q.pushLast(v)
}

// PeekFirst 读取队首元素但不删除；空队列返回零值和 false。
func (q *Ring[T]) PeekFirst() (T, bool) {
	return q.peekFirst()
}

// PollFirst 删除并返回队首元素；空队列返回零值和 false。
func (q *Ring[T]) PollFirst() (T, bool) {
	return q.pollFirst()
}

// RemoveFirst 删除队首元素；空队列时不做任何事。
func (q *Ring[T]) RemoveFirst() {
	q.pollFirst()
}

// Size 返回当前元素数量。
func (q *Ring[T]) Size() int {
	return q.size
}

// Empty 判断队列是否为空。
func (q *Ring[T]) Empty() bool {
	return q.size == 0
}

// Clear 清空队列并保留底层容量，便于后续复用。
func (q *Ring[T]) Clear() {
	q.clear()
}

// Range 从队首到队尾遍历元素；f 返回 false 时提前结束。
//
// 遍历期间不要修改队列，否则迭代顺序和结果可能不符合预期。
func (q *Ring[T]) Range(f func(T) bool) {
	for i := 0; i < q.size; i++ {
		if !f(q.at(i)) {
			return
		}
	}
}
