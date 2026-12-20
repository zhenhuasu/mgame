// Package timer 实现 world 进程内按角色分片的统一到期时间索引。
// 行军、集结招募过期和怪物刷新共用同一最小堆，调用方按 id/state/version 做陈旧条目校验。
package timer

import (
	"container/heap"
	"sync"

	"github.com/zhenhuasu/mgame/world/model"
)

// Kind 标识统一 timer 条目的业务类型。
type Kind uint8

// 统一 timer 支持的条目类型。
const (
	KindMarch Kind = iota
	KindRally
	KindMonster
)

// Entry 是统一 timer 堆中的一次计划。状态或版本变化后旧条目会自然失效。
type Entry struct {
	Kind     Kind
	DueMS    int64
	TargetID int64
	RoleID   int64
	State    model.MarchState
	Version  uint32
}

type entryHeap []Entry

func (h entryHeap) Len() int { return len(h) }

func (h entryHeap) Less(i, j int) bool {
	if h[i].DueMS == h[j].DueMS {
		if h[i].Kind != h[j].Kind {
			return h[i].Kind < h[j].Kind
		}
		if h[i].TargetID == h[j].TargetID {
			return h[i].RoleID < h[j].RoleID
		}
		return h[i].TargetID < h[j].TargetID
	}
	return h[i].DueMS < h[j].DueMS
}

func (h entryHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }

func (h *entryHeap) Push(x interface{}) {
	*h = append(*h, x.(Entry))
}

func (h *entryHeap) Pop() interface{} {
	old := *h
	n := len(old)
	v := old[n-1]
	*h = old[:n-1]
	return v
}

type shard struct {
	mu sync.Mutex
	h  entryHeap
}

// Index 按 roleShards 分区保存到期计划，避免单堆与单个 tick 扫描。
type Index struct {
	shards []*shard
}

// New 创建按角色分片的 timer 索引；shards 非法时回退为单分片。
func New(shards int) *Index {
	if shards <= 0 {
		shards = 1
	}
	idx := &Index{shards: make([]*shard, shards)}
	for i := range idx.shards {
		idx.shards[i] = &shard{}
	}
	return idx
}

func (i *Index) shard(roleID int64) *shard {
	if len(i.shards) == 1 {
		return i.shards[0]
	}
	v := uint64(roleID)
	v ^= v >> 33
	v *= 0xff51afd7ed558ccd
	v ^= v >> 33
	return i.shards[v%uint64(len(i.shards))]
}

func marchDueAt(m *model.March) (int64, bool) {
	if m == nil {
		return 0, false
	}
	switch m.State {
	case model.MarchMarching:
		return m.ArriveAtMS, m.ArriveAtMS > 0
	case model.MarchCollecting:
		return m.CollectEndMS, m.CollectEndMS > 0
	case model.MarchReturning:
		return m.ReturnArriveMS, m.ReturnArriveMS > 0
	default:
		return 0, false
	}
}

// ScheduleMarch 登记行军到达/采集结束/返程到达 timer。
func (i *Index) ScheduleMarch(m *model.March) {
	dueMS, ok := marchDueAt(m)
	if !ok {
		return
	}
	s := i.shard(m.RoleID)
	s.mu.Lock()
	heap.Push(&s.h, Entry{
		Kind:     KindMarch,
		DueMS:    dueMS,
		TargetID: m.MarchID,
		RoleID:   m.RoleID,
		State:    m.State,
		Version:  m.Version,
	})
	s.mu.Unlock()
}

// ScheduleRally 登记集结招募过期 timer。
func (i *Index) ScheduleRally(r *model.Rally) {
	if r == nil || r.State != model.RallyRecruiting || r.ExpireAtMS <= 0 {
		return
	}
	s := i.shard(r.LeaderRoleID)
	s.mu.Lock()
	heap.Push(&s.h, Entry{
		Kind: KindRally, DueMS: r.ExpireAtMS, TargetID: r.RallyID, RoleID: r.LeaderRoleID, Version: r.Version,
	})
	s.mu.Unlock()
}

// ScheduleMonster 登记怪物刷新 timer；TargetID 为地块 ID，Version 为地块版本。
func (i *Index) ScheduleMonster(tileID, dueMS int64, version uint32) {
	if tileID == 0 || dueMS <= 0 {
		return
	}
	s := i.shard(tileID)
	s.mu.Lock()
	heap.Push(&s.h, Entry{
		Kind: KindMonster, DueMS: dueMS, TargetID: tileID, RoleID: tileID, Version: version,
	})
	s.mu.Unlock()
}

// PopDue 弹出所有到期条目；陈旧条目由调用方按 id/role/state/version 再次校验。
func (i *Index) PopDue(nowMS int64) []Entry {
	var out []Entry
	for _, s := range i.shards {
		s.mu.Lock()
		for s.h.Len() > 0 && s.h[0].DueMS <= nowMS {
			out = append(out, heap.Pop(&s.h).(Entry))
		}
		s.mu.Unlock()
	}
	return out
}
