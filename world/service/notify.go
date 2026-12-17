package service

import (
	"context"
	"sync/atomic"
	"time"

	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
)

// Notifier 由 handler 实现：Push 推客户端，Event 推 game 可靠结算事件。
type Notifier interface {
	PushWorld(roleIDs []int64, msg interface{})
	WorldEvent(roleID int64, ev *pb.WorldEvent)
}

type viewSub struct {
	roleID int64
	cx     int32
	cz     int32
	radius int32
}

type pendingCast struct {
	roleID     int64
	casterID   int64
	skillID    int64
	targetID   int64
	clientSeq  int64
	clientTick int32
}

func (m *Manager) push(roleIDs []int64, msg interface{}) {
	if m.notifier != nil {
		m.notifier.PushWorld(roleIDs, msg)
	}
}

func (m *Manager) newEvent(roleID int64, typ pb.WorldEventType, marchID, battleID, tileID, clientSeq int64, reason string) *pb.WorldEvent {
	if roleID <= 0 {
		return nil
	}
	seq, err := m.repo.NextID(context.Background(), m.opts.WorldID, "outbox")
	if err != nil {
		seq = atomic.AddInt64(&m.outboxSeq, 1)
	}
	return &pb.WorldEvent{
		EventId:      seq,
		WorldId:      m.opts.WorldID,
		RoleId:       roleID,
		Type:         typ,
		MarchId:      marchID,
		BattleId:     battleID,
		TileId:       tileID,
		ClientSeq:    clientSeq,
		OccurredAtMs: time.Now().UnixMilli(),
		Reason:       reason,
	}
}

// dispatchEvent 在业务字段填充完成后持久化并广播，保证 outbox 与实时推送内容一致。
func (m *Manager) dispatchEvent(ev *pb.WorldEvent) {
	if ev == nil {
		return
	}
	if err := m.saveOutbox(ev, time.Now().UnixMilli()); err != nil {
		return
	}
	if m.notifier != nil {
		m.notifier.WorldEvent(ev.RoleId, ev)
	}
}

func (m *Manager) putMarchLocked(march *model.March) {
	m.marches[march.MarchID] = march
	if m.marchesByRole[march.RoleID] == nil {
		m.marchesByRole[march.RoleID] = make(map[int64]struct{})
	}
	m.marchesByRole[march.RoleID][march.MarchID] = struct{}{}
	if march.ClientSeq != 0 {
		m.marchByClient[marchClientKey(march.RoleID, march.ClientSeq)] = march.MarchID
	}
	m.scheduleMarchDue(march)
}

func (m *Manager) removeMarchLocked(march *model.March) {
	delete(m.marches, march.MarchID)
	if set := m.marchesByRole[march.RoleID]; set != nil {
		delete(set, march.MarchID)
		if len(set) == 0 {
			delete(m.marchesByRole, march.RoleID)
		}
	}
	if march.ClientSeq != 0 {
		delete(m.marchByClient, marchClientKey(march.RoleID, march.ClientSeq))
	}
}

func (m *Manager) battleShardIndex(battleID int64) int {
	if len(m.battleShards) <= 1 {
		return 0
	}
	idx := battleID % int64(len(m.battleShards))
	if idx < 0 {
		idx = -idx
	}
	return int(idx)
}

func (m *Manager) putBattleLocked(battle *model.Battle) {
	m.battles[battle.BattleID] = battle
	if len(m.battleShards) > 0 {
		m.battleShards[m.battleShardIndex(battle.BattleID)][battle.BattleID] = struct{}{}
	}
	m.battleByTile[battle.TileID] = battle.BattleID
	battlesRunning.Set(float64(len(m.battles)))
}

func (m *Manager) removeBattleLocked(battle *model.Battle) {
	delete(m.battles, battle.BattleID)
	if len(m.battleShards) > 0 {
		delete(m.battleShards[m.battleShardIndex(battle.BattleID)], battle.BattleID)
	}
	if m.battleByTile[battle.TileID] == battle.BattleID {
		delete(m.battleByTile, battle.TileID)
	}
	delete(m.casts, battle.BattleID)
	delete(m.views, battle.BattleID)
	battlesRunning.Set(float64(len(m.battles)))
}

func (m *Manager) recordViewSub(roleID int64, cx, cy, radius int32) {
	if roleID <= 0 {
		return
	}
	m.viewMu.Lock()
	m.viewSubs[roleID] = &viewSub{roleID: roleID, cx: cx, cz: cy, radius: radius}
	m.viewMu.Unlock()
}

func (m *Manager) markChunkDirty(chunkID int64) {
	if chunkID == 0 {
		return
	}
	m.viewMu.Lock()
	m.dirtyChunks[chunkID] = struct{}{}
	m.viewMu.Unlock()
}

// flushViewChanges 按 200ms 批量把脏 chunk 推给订阅视口的在线角色。
func (m *Manager) flushViewChanges() {
	m.viewMu.Lock()
	if len(m.dirtyChunks) == 0 || len(m.viewSubs) == 0 {
		m.viewMu.Unlock()
		return
	}
	dirty := make([]int64, 0, len(m.dirtyChunks))
	for id := range m.dirtyChunks {
		dirty = append(dirty, id)
	}
	m.dirtyChunks = make(map[int64]struct{})
	subs := make([]viewSub, 0, len(m.viewSubs))
	for _, sub := range m.viewSubs {
		subs = append(subs, *sub)
	}
	m.viewMu.Unlock()
	if m.notifier == nil {
		return
	}

	chunkSize := m.gen.ChunkSize()
	var byChunk []*pb.WorldChunk
	world := m.Info()
	for i := range subs {
		sub := subs[i]
		roleID := sub.roleID
		byChunk = byChunk[:0]
		for _, chunkID := range dirty {
			cx := int32(uint32(chunkID >> 32))
			cy := int32(uint32(chunkID))
			if absInt32(cx-sub.cx) > sub.radius || absInt32(cy-sub.cz) > sub.radius {
				continue
			}
			chunks := m.chunkForChunkID(chunkID, cx, cy, chunkSize)
			byChunk = append(byChunk, chunks...)
		}
		if len(byChunk) > 0 {
			m.push([]int64{roleID}, &pb.WorldChunkNotify{World: world, Chunks: byChunk})
		}
	}
}

func absInt32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}
