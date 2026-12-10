package queue

import "sync/atomic"

// mpscCell 是 MPSC 环形队列的槽位。
//
// sequence 用来协调生产者和消费者对 value 的访问：
//   - 初始化时 sequence = 槽位下标；
//   - 生产者预留槽位后写入 value，再把 sequence 设置为逻辑位置 pos+1；
//   - 消费者读取到匹配的 sequence 后才读取 value，随后把 sequence 推进到
//     下一轮可写位置 pos+容量。
//
// value 本身不是原子类型，但生产者在发布 sequence 之前写入、消费者在读取
// sequence 之后读取，二者通过 atomic 操作建立 happens-before 关系。
type mpscCell[T any] struct {
	sequence atomic.Uint64
	value    T
}

// MPSC 是有界无锁多生产者单消费者队列（Multi-Producer Single-Consumer）。
//
// 多个 goroutine 可以并发调用 Push；Pop 必须只由一个 goroutine 调用。
// 队列满时 Push 返回 false，队列空时 Pop 返回 false，均不会阻塞或扩容。
//
// 实现采用 Vyukov 风格 sequence ring：
//   - 生产者通过 CAS 竞争 enqueue 位置；
//   - 消费者独占 dequeue 位置，因此不需要 CAS；
//   - 每个槽位用 sequence 判断“可写/可读”，避免覆盖尚未消费的数据。
//
// 容量会被向上取整到 2 的幂，且最小为 2。Len 是近似值，可能包含已经预留
// 但尚未发布 value 的生产中元素，因此只适合监控和调试，不用于同步判断。
//
// MPSC 不实现 dsa.Queue：有界队列的 Push 需要返回是否成功，且单消费者语义
// 与 dsa.Queue 的通用迭代/查看接口不完全匹配。
type MPSC[T any] struct {
	buffer  []mpscCell[T]
	mask    uint64
	enqueue atomic.Uint64
	dequeue atomic.Uint64
}

// NewMPSC 创建有界 MPSC 队列。
//
// capacity 小于 2 时按 2 处理；其他值会向上取整到最近的 2 的幂。
// 例如 3 -> 4、5 -> 8、8 -> 8。
func NewMPSC[T any](capacity int) *MPSC[T] {
	size := normalizeMPSCapacity(capacity)
	q := &MPSC[T]{
		buffer: make([]mpscCell[T], size),
		mask:   uint64(size - 1),
	}
	for i := range q.buffer {
		q.buffer[i].sequence.Store(uint64(i))
	}
	return q
}

// normalizeMPSCapacity 把容量归一化为不小于 2 的 2 的幂。
func normalizeMPSCapacity(capacity int) int {
	if capacity < 2 {
		return 2
	}
	if capacity&(capacity-1) == 0 {
		return capacity
	}

	size := 1
	for size < capacity {
		size <<= 1
	}
	return size
}

// Push 尝试把一个元素写入队尾，多个生产者可以并发调用。
//
// 返回 false 表示队列已满，调用方应稍后重试或将元素交给其他处理路径。
// Push 不会阻塞，也不会覆盖尚未消费的数据。
func (q *MPSC[T]) Push(v T) bool {
	pos := q.enqueue.Load()
	for {
		cell := &q.buffer[pos&q.mask]
		seq := cell.sequence.Load()
		diff := int64(seq - pos)

		switch {
		case diff == 0:
			// 槽位处于本轮可写状态，先抢占逻辑位置，再写入数据。
			if q.enqueue.CompareAndSwap(pos, pos+1) {
				cell.value = v
				// 发布数据：消费者看到 pos+1 后才能安全读取 value。
				cell.sequence.Store(pos + 1)
				return true
			}
			// CAS 失败说明其他生产者先占用了该位置，重新读取最新位置。
			pos = q.enqueue.Load()
		case diff < 0:
			// 槽位仍属于上一轮，说明队列已满。
			return false
		default:
			// 理论上生产者不会看到超前 sequence；重新读取位置以便继续尝试。
			pos = q.enqueue.Load()
		}
	}
}

// Pop 尝试从队首取出一个元素，必须只由一个消费者 goroutine 调用。
//
// 返回 false 表示队列为空。Pop 不会阻塞，也不会修改其他槽位的状态。
func (q *MPSC[T]) Pop() (T, bool) {
	pos := q.dequeue.Load()
	cell := &q.buffer[pos&q.mask]
	seq := cell.sequence.Load()
	diff := int64(seq - (pos + 1))

	if diff != 0 {
		var zero T
		return zero, false
	}

	v := cell.value

	// 清理槽位中的引用，避免底层数组长期持有已出队对象。
	var zero T
	cell.value = zero

	// 推进到下一轮可写位置，允许生产者复用该槽位；再更新 dequeue 供 Len 使用。
	cell.sequence.Store(pos + q.mask + 1)
	q.dequeue.Store(pos + 1)
	return v, true
}

// Len 返回当前队列长度的近似值。
//
// 由于生产者会先预留 enqueue 位置、再发布槽位数据，Len 可能把尚未完全发布
// 的元素也算入其中。需要精确判断时，请以 Push/Pop 的返回值语义为准。
func (q *MPSC[T]) Len() int {
	enq := q.enqueue.Load()
	deq := q.dequeue.Load()
	if enq <= deq {
		return 0
	}

	n := enq - deq
	if n > uint64(len(q.buffer)) {
		return len(q.buffer)
	}
	return int(n)
}

// Cap 返回实际容量。
//
// 实际容量是 NewMPSC 归一化后的 2 的幂，可能大于创建时传入的 capacity。
func (q *MPSC[T]) Cap() int {
	return len(q.buffer)
}
