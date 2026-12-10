package queue

// linkedNode 是 Linked 的链式节点。
type linkedNode[T any] struct {
	value T
	next  *linkedNode[T]
}

// Linked 是链式 FIFO 队列，实现 dsa.Queue。
//
// 内部维护 head/tail/size，入队、出队、查看队首均为 O(1)，Range 为 O(n)。
// 与 Ring 不同，Linked 不需要连续内存，也不会在扩容时搬迁元素，但每个元素
// 都有额外的指针开销。
//
// Linked 的零值可直接使用。它同样不是并发安全的。
type Linked[T any] struct {
	head *linkedNode[T]
	tail *linkedNode[T]
	size int
}

// NewLinked 创建空链式队列。
//
// 该构造函数只是为了让调用方风格统一；Linked 的零值已经可以直接使用。
func NewLinked[T any]() *Linked[T] {
	return &Linked[T]{}
}

// Add 按参数顺序把多个元素追加到队尾，等价于对每个元素调用 PushLast。
func (q *Linked[T]) Add(vs ...T) {
	for _, v := range vs {
		q.PushLast(v)
	}
}

// PushLast 在队尾追加元素，时间复杂度 O(1)。
func (q *Linked[T]) PushLast(v T) {
	n := &linkedNode[T]{value: v}
	if q.tail == nil {
		q.head = n
	} else {
		q.tail.next = n
	}
	q.tail = n
	q.size++
}

// PeekFirst 读取队首元素但不删除；空队列返回零值和 false。
func (q *Linked[T]) PeekFirst() (T, bool) {
	if q.head == nil {
		var zero T
		return zero, false
	}
	return q.head.value, true
}

// PollFirst 删除并返回队首元素；空队列返回零值和 false。
//
// 删除时会把节点的 next 置空，帮助垃圾回收器尽快释放已出队节点。
func (q *Linked[T]) PollFirst() (T, bool) {
	if q.head == nil {
		var zero T
		return zero, false
	}

	n := q.head
	q.head = n.next
	n.next = nil

	if q.head == nil {
		q.tail = nil
	}
	q.size--
	return n.value, true
}

// RemoveFirst 删除队首元素；空队列时不做任何事。
func (q *Linked[T]) RemoveFirst() {
	q.PollFirst()
}

// Size 返回当前元素数量。
func (q *Linked[T]) Size() int {
	return q.size
}

// Empty 判断队列是否为空。
func (q *Linked[T]) Empty() bool {
	return q.size == 0
}

// Clear 清空队列并释放对全部节点的引用。
//
// Linked 会直接丢弃 head/tail，底层节点由垃圾回收器回收；后续可继续复用该队列。
func (q *Linked[T]) Clear() {
	q.head = nil
	q.tail = nil
	q.size = 0
}

// Range 从队首到队尾遍历元素；f 返回 false 时提前结束。
//
// 遍历期间不要修改队列，否则迭代结果可能不符合预期。
func (q *Linked[T]) Range(f func(T) bool) {
	for n := q.head; n != nil; n = n.next {
		if !f(n.value) {
			return
		}
	}
}
