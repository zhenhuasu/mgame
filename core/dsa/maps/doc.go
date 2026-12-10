// Package maps 提供若干基于泛型的常用 Map 实现。
//
// 当前包含：
//   - HashMap：基于原生 map 的无序实现；
//   - SyncMap：dsa.SafeMap 的并发安全包装；
//   - TreeMap：基于 AVL 树的有序实现，同时支持 NavigableMap 和 RankMap。
//
// 约定：
//   - 除 SyncMap 外，所有实现都不是并发安全的，多 goroutine 访问时须由调用方加锁；
//   - HashMap 的遍历顺序不保证；TreeMap 按构造时传入的 less 升序；
//   - RangeTail(k) 遍历 key >= k 的元素；Floor 返回 <= k 的最大 key，Ceiling 返回 >= k 的最小 key；
//   - FindNth 使用 0-based 下标；Forecast(k) 返回小于 k 的 key 数量，exist 表示 k 是否存在；
//   - SyncMap.Range 使用快照，回调内可安全调用 SyncMap 方法；
//   - SyncMap.Raise 返回底层 Map，调用方必须自行保证不再与 SyncMap 并发访问；
//   - 空 Map 上的读取和删除返回零值/false，不 panic（TreeMap 零值除外，必须用 NewTreeMap 构造）。
package maps
