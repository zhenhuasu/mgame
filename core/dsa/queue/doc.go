// Package queue 提供若干基于泛型的常用队列实现。
//
// 当前包含：
//   - Ring：动态扩容的循环数组 FIFO 队列；
//   - Linked：链式 FIFO 队列；
//   - Deque：循环数组双端队列；
//   - Priority：基于二叉堆的优先队列；
//   - MPSC：有界无锁多生产者单消费者队列；
//   - Sync：dsa.Queue 的并发安全包装；
//   - SyncPriority：Priority 的并发安全包装。
//
// 约定：
//   - 除 MPSC、Sync 和 SyncPriority 外，所有队列都不是并发安全的，多 goroutine 访问时须由调用方加锁；
//   - MPSC 只允许一个消费者调用 Pop，队列满/空时通过返回值表达，不阻塞；
//   - Peek 系列方法只读取队首/队尾，不修改队列；空队列返回零值和 false；
//   - Poll/Pop 系列方法在空队列上返回零值和 false，不 panic；
//   - Remove 系列方法在空队列上不做任何事；
//   - Range 会按队列的逻辑顺序遍历，回调返回 false 时提前结束；
//   - Range 遍历期间不要直接修改原队列，否则行为未定义；Sync.Range 使用快照，回调内可安全读取包装器。
package queue
