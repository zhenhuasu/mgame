package service

import (
	"container/heap"
	"sync"

	"github.com/zhenhuasu/mgame/world/model"
)

type dueKind uint8

const (
	dueMarch   dueKind = 0
	dueRally   dueKind = 1
	dueMonster dueKind = 2
)

// marchDueEntry 是统一 timer 堆中的一次计划。状态或版本变化后旧条目会自然失效。
// 沿用 marchDueEntry 名称以保持既有行军测试与堆排序字段兼容。
type marchDueEntry struct {
	kind     dueKind
	dueMS    int64
	marchID  int64
	targetID int64
	roleID   int64
	state    model.MarchState
	version  uint32
}

type marchDueHeap []marchDueEntry

func (h marchDueHeap) Len() int { return len(h) }

func (h marchDueHeap) Less(i, j int) bool {
	if h[i].dueMS == h[j].dueMS {
		if h[i].kind != h[j].kind {
			return h[i].kind < h[j].kind
		}
		if h[i].marchID == h[j].marchID {
			return h[i].targetID < h[j].targetID
		}
		return h[i].marchID < h[j].marchID
	}
	return h[i].dueMS < h[j].dueMS
}

func (h marchDueHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }

func (h *marchDueHeap) Push(x interface{}) {
	*h = append(*h, x.(marchDueEntry))
}

func (h *marchDueHeap) Pop() interface{} {
	old := *h
	n := len(old)
	v := old[n-1]
	*h = old[:n-1]
	return v
}

type marchDueShard struct {
	mu sync.Mutex
	h  marchDueHeap
}

// marchDueIndex 按 roleShards 分区保存行军到期计划，避免单堆与单个 tick 扫描。
type marchDueIndex struct {
	shards []*marchDueShard
}

func newMarchDueIndex(shards int) *marchDueIndex {
	if shards <= 0 {
		shards = 1
	}
	idx := &marchDueIndex{shards: make([]*marchDueShard, shards)}
	for i := range idx.shards {
		idx.shards[i] = &marchDueShard{}
	}
	return idx
}

func (i *marchDueIndex) shard(roleID int64) *marchDueShard {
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

func (i *marchDueIndex) schedule(m *model.March) {
	dueMS, ok := marchDueAt(m)
	if !ok {
		return
	}
	shard := i.shard(m.RoleID)
	shard.mu.Lock()
	heap.Push(&shard.h, marchDueEntry{
		kind:     dueMarch,
		dueMS:    dueMS,
		marchID:  m.MarchID,
		targetID: m.MarchID,
		roleID:   m.RoleID,
		state:    m.State,
		version:  m.Version,
	})
	shard.mu.Unlock()
}

// scheduleRally 登记集结招募过期 timer。
func (i *marchDueIndex) scheduleRally(r *model.Rally) {
	if r == nil || r.State != model.RallyRecruiting || r.ExpireAtMS <= 0 {
		return
	}
	shard := i.shard(r.LeaderRoleID)
	shard.mu.Lock()
	heap.Push(&shard.h, marchDueEntry{
		kind: dueRally, dueMS: r.ExpireAtMS, targetID: r.RallyID, roleID: r.LeaderRoleID, version: r.Version,
	})
	shard.mu.Unlock()
}

// scheduleMonster 登记怪物刷新 timer；targetID 为地块 ID，version 为地块版本。
func (i *marchDueIndex) scheduleMonster(tileID, dueMS int64, version uint32) {
	if tileID == 0 || dueMS <= 0 {
		return
	}
	shard := i.shard(tileID)
	shard.mu.Lock()
	heap.Push(&shard.h, marchDueEntry{
		kind: dueMonster, dueMS: dueMS, targetID: tileID, roleID: tileID, version: version,
	})
	shard.mu.Unlock()
}

// popDue 弹出所有到期条目；陈旧条目由调用方按 id/role/state/version 再次校验。
func (i *marchDueIndex) popDue(nowMS int64) []marchDueEntry {
	var out []marchDueEntry
	for _, shard := range i.shards {
		shard.mu.Lock()
		for shard.h.Len() > 0 && shard.h[0].dueMS <= nowMS {
			out = append(out, heap.Pop(&shard.h).(marchDueEntry))
		}
		shard.mu.Unlock()
	}
	return out
}

func (m *Manager) scheduleMarchDue(march *model.March) {
	if m.due != nil {
		m.due.schedule(march)
	}
}

func (m *Manager) scheduleRallyDue(rally *model.Rally) {
	if m.due != nil {
		m.due.scheduleRally(rally)
	}
}

func (m *Manager) scheduleMonsterDue(tile *model.Tile, version uint32) {
	if m.due != nil && tile != nil {
		m.due.scheduleMonster(tile.TileID, tile.MonsterRespawnAtMS, version)
	}
}
