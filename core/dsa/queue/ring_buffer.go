package queue

// ringBuffer 是 Ring 和 Deque 共用的动态环形缓冲区。
//
// 它只负责底层存储与头尾操作，不对外暴露。逻辑元素从 head 开始，
// 按下标 i 访问时对应物理下标 (head+i)%len(buf)。size 表示当前元素数量。
//
// 环形缓冲区满时按 2 倍扩容，并把逻辑顺序搬迁到新数组的起点，
// 因此扩容后 head 重置为 0；删除元素时会把槽位置零，避免已删除对象被底层数组长期引用。
type ringBuffer[T any] struct {
	// buf 是底层存储；buf 为空表示尚未分配容量，首次写入时按需扩容。
	buf []T

	// head 是逻辑队首元素在 buf 中的物理下标。
	head int

	// size 是当前元素数量，始终满足 0 <= size <= len(buf)。
	size int
}

// newRingBuffer 创建指定初始容量的环形缓冲区。
//
// capacity 为 0 时不会分配内存，首次写入再扩容；capacity 为负数属于调用方错误，
// 会 panic，避免后续出现难以定位的越界问题。
func newRingBuffer[T any](capacity int) ringBuffer[T] {
	if capacity < 0 {
		panic("queue: negative capacity")
	}
	return ringBuffer[T]{buf: make([]T, capacity)}
}

// grow 将底层容量扩大为原来的 2 倍（容量为 0 时扩大为 1）。
//
// 扩容会按逻辑顺序复制到新数组，并把 head 重置为 0。该方法只能在本包内部
// 确认需要扩容时调用，调用后必须保证 len(buf) > 0。
func (r *ringBuffer[T]) grow() {
	nextCap := len(r.buf) * 2
	if nextCap == 0 {
		nextCap = 1
	}

	next := make([]T, nextCap)
	for i := 0; i < r.size; i++ {
		next[i] = r.at(i)
	}

	r.buf = next
	r.head = 0
}

// ensure 在缓冲区已满时扩容，保证下一次写入有可用槽位。
func (r *ringBuffer[T]) ensure() {
	if r.size == len(r.buf) {
		r.grow()
	}
}

// at 返回第 i 个逻辑元素的副本，i 必须满足 0 <= i < size。
func (r *ringBuffer[T]) at(i int) T {
	return r.buf[(r.head+i)%len(r.buf)]
}

// pushLast 在队尾追加元素。容量不足时先扩容；均摊时间复杂度 O(1)。
func (r *ringBuffer[T]) pushLast(v T) {
	r.ensure()
	r.buf[(r.head+r.size)%len(r.buf)] = v
	r.size++
}

// pushFirst 在队首插入元素。容量不足时先扩容；时间复杂度 O(1)。
func (r *ringBuffer[T]) pushFirst(v T) {
	r.ensure()
	r.head = (r.head - 1 + len(r.buf)) % len(r.buf)
	r.buf[r.head] = v
	r.size++
}

// peekFirst 读取队首元素；空队列返回零值和 false。
func (r *ringBuffer[T]) peekFirst() (T, bool) {
	if r.size == 0 {
		var zero T
		return zero, false
	}
	return r.buf[r.head], true
}

// peekLast 读取队尾元素；空队列返回零值和 false。
func (r *ringBuffer[T]) peekLast() (T, bool) {
	if r.size == 0 {
		var zero T
		return zero, false
	}
	return r.at(r.size - 1), true
}

// pollFirst 删除并返回队首元素；空队列返回零值和 false。
//
// 删除后会清空原槽位，避免底层数组继续持有已出队对象。
func (r *ringBuffer[T]) pollFirst() (T, bool) {
	if r.size == 0 {
		var zero T
		return zero, false
	}

	v := r.buf[r.head]
	var zero T
	r.buf[r.head] = zero

	r.head = (r.head + 1) % len(r.buf)
	r.size--
	if r.size == 0 {
		r.head = 0
	}
	return v, true
}

// pollLast 删除并返回队尾元素；空队列返回零值和 false。
func (r *ringBuffer[T]) pollLast() (T, bool) {
	if r.size == 0 {
		var zero T
		return zero, false
	}

	idx := (r.head + r.size - 1) % len(r.buf)
	v := r.buf[idx]
	var zero T
	r.buf[idx] = zero

	r.size--
	if r.size == 0 {
		r.head = 0
	}
	return v, true
}

// clear 清空全部元素并保留底层容量，便于后续复用。
func (r *ringBuffer[T]) clear() {
	clear(r.buf)
	r.head = 0
	r.size = 0
}
