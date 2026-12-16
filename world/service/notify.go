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
	casterID  int64
	skillID   int64
	targetID  int64
	clientSeq int64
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
	m.saveOutbox(ev, time.Now().UnixMilli())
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

func (m *Manager) putBattleLocked(battle *model.Battle) {
	m.battles[battle.BattleID] = battle
	m.battleByTile[battle.TileID] = battle.BattleID
}

func (m *Manager) removeBattleLocked(battle *model.Battle) {
	delete(m.battles, battle.BattleID)
	if m.battleByTile[battle.TileID] == battle.BattleID {
		delete(m.battleByTile, battle.TileID)
	}
	delete(m.casts, battle.BattleID)
	delete(m.views, battle.BattleID)
}
