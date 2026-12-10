package queue

import "github.com/zhenhuasu/mgame/core/dsa"

// 编译期断言：确保各实现始终满足 dsa 中的公共接口，
// 避免后续修改方法集时等到调用方编译失败才发现问题。
var (
	_ dsa.Queue[int]     = (*Ring[int])(nil)
	_ dsa.Queue[int]     = (*Linked[int])(nil)
	_ dsa.Queue[int]     = (*Deque[int])(nil)
	_ dsa.Queue[int]     = (*Sync[int])(nil)
	_ dsa.Container[int] = (*Priority[int])(nil)
	_ dsa.Container[int] = (*SyncPriority[int])(nil)
)
