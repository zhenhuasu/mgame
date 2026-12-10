package maps

import "github.com/zhenhuasu/mgame/core/dsa"

// 编译期断言：确保各实现始终满足 dsa 中的公共接口，
// 避免后续修改方法集时等到调用方编译失败才发现问题。
var (
	_ dsa.Map[int, string]          = (*HashMap[int, string])(nil)
	_ dsa.SafeMap[int, string]      = (*SyncMap[int, string])(nil)
	_ dsa.NavigableMap[int, string] = (*TreeMap[int, string])(nil)
	_ dsa.RankMap[int, string]      = (*TreeMap[int, string])(nil)
)
