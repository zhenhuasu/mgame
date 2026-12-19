package service

import (
	"sort"
	"sync"
)

const lockStripes = 256

// stripedLocker 分片锁：同角色/同公会串行化，角色锁按分片索引升序获取后再取公会锁，
// 避免多角色操作（踢人/转让/邀请）互相等待形成死锁。
type stripedLocker struct {
	roles  []sync.Mutex
	guilds []sync.Mutex
}

func newStripedLocker() *stripedLocker {
	return &stripedLocker{
		roles:  make([]sync.Mutex, lockStripes),
		guilds: make([]sync.Mutex, lockStripes),
	}
}

// lockRoles 获取一组角色分片锁（去重并按索引排序），返回逆序释放函数
func (l *stripedLocker) lockRoles(roleIDs ...int64) func() {
	indices := make([]int, 0, len(roleIDs))
	for _, id := range roleIDs {
		indices = append(indices, lockIndex(id))
	}
	sort.Ints(indices)
	indices = compactInts(indices)
	for _, idx := range indices {
		l.roles[idx].Lock()
	}
	return func() {
		for i := len(indices) - 1; i >= 0; i-- {
			l.roles[indices[i]].Unlock()
		}
	}
}

// lockGuild 获取公会分片锁（调用前必须已持有相关角色锁）
func (l *stripedLocker) lockGuild(guildID int64) func() {
	idx := lockIndex(guildID)
	l.guilds[idx].Lock()
	return func() { l.guilds[idx].Unlock() }
}

func lockIndex(id int64) int {
	u := uint64(id)
	return int(u % lockStripes)
}

func compactInts(sorted []int) []int {
	if len(sorted) < 2 {
		return sorted
	}
	out := sorted[:1]
	for _, v := range sorted[1:] {
		if v != out[len(out)-1] {
			out = append(out, v)
		}
	}
	return out
}
