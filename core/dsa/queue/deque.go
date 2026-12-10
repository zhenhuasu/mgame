package queue

// Deque 是动态扩容的循环数组双端队列，除实现 dsa.Queue 外还支持队尾读取与删除。
//
// 两端插入/删除均为 O(1) 均摊复杂度，Range 为 O(n)；内存布局和扩容策略与 Ring 相同。
// 零值可直接使用，NewDeque 仅用于预分配容量。
//
// Deque 不是并发安全的；并发访问请使用 Sync 包装其 dsa.Queue 接口。
type Deque[T any] struct {
	ringBuffer[T]
}

// NewDeque 创建初始容量为 capacity 的双端队列。
//
// capacity 为 0 时不预分配内存，首次写入会自动扩容；capacity 为负数会 panic。
// 即使不使用该构造函数，Deque 的零值也可以直接使用。
func NewDeque[T any](capacity int) *Deque[T] {
	return &Deque[T]{ringBuffer: newRingBuffer[T](capacity)}
}

// Add 按参数顺序把多个元素追加到队尾，等价于对每个元素调用 PushLast。
func (q *Deque[T]) Add(vs ...T) {
	for _, v := range vs {
		q.PushLast(v)
	}
}

// PushFirst 在队首插入元素，时间复杂度 O(1) 均摊。
func (q *Deque[T]) PushFirst(v T) {
	q.pushFirst(v)
}

// PushLast 在队尾追加元素，时间复杂度 O(1) 均摊。
func (q *Deque[T]) PushLast(v T) {
	q.pushLast(v)
}

// PeekFirst 读取队首元素但不删除；空队列返回零值和 false。
func (q *Deque[T]) PeekFirst() (T, bool) {
	return q.peekFirst()
}

// PeekLast 读取队尾元素但不删除；空队列返回零值和 false。
func (q *Deque[T]) PeekLast() (T, bool) {
	return q.peekLast()
}

// PollFirst 删除并返回队首元素；空队列返回零值和 false。
func (q *Deque[T]) PollFirst() (T, bool) {
	return q.pollFirst()
}

// PollLast 删除并返回队尾元素；空队列返回零值和 false。
func (q *Deque[T]) PollLast() (T, bool) {
	return q.pollLast()
}

// RemoveFirst 删除队首元素；空队列时不做任何事。
func (q *Deque[T]) RemoveFirst() {
	q.pollFirst()
}

// RemoveLast 删除队尾元素；空队列时不做任何事。
func (q *Deque[T]) RemoveLast() {
	q.pollLast()
}

// Size 返回当前元素数量。
func (q *Deque[T]) Size() int {
	return q.size
}

// Empty 判断队列是否为空。
func (q *Deque[T]) Empty() bool {
	return q.size == 0
}

// Clear 清空队列并保留底层容量，便于后续复用。
func (q *Deque[T]) Clear() {
	q.clear()
}

// Range 从队首到队尾遍历元素；f 返回 false 时提前结束。
//
// 遍历期间不要修改队列，否则迭代顺序和结果可能不符合预期。
func (q *Deque[T]) Range(f func(T) bool) {
	for i := 0; i < q.size; i++ {
		if !f(q.at(i)) {
			return
		}
	}
}
