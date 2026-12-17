package service

import (
	"context"

	pb "github.com/zhenhuasu/mgame/proto"
)

// BattleRuntime 是本地战斗引擎边界；后续远程 battle 实现同一接口即可接入。
type BattleRuntime interface {
	CastBattle(roleID, battleID, casterID, skillID, targetID, clientSeq int64, clientTick int32) (int32, error)
	BattleAction(ctx context.Context, roleID, battleID int64, action pb.BattleAction) error
	BattleSnapshot(roleID, battleID int64) (*pb.BattleSnapshotNotify, error)
	AdvanceBattleShard(ctx context.Context, now int64, shard int)
}

// BattleSink 是战斗下行与可靠事件输出边界。
type BattleSink interface {
	PushWorld(roleIDs []int64, msg interface{})
	WorldEvent(roleID int64, ev *pb.WorldEvent)
}

// AdvanceBattleShard 推进单个战斗分片；每个分片由独立 ticker 顺序调用。
func (m *Manager) AdvanceBattleShard(ctx context.Context, now int64, shard int) {
	if m == nil {
		return
	}
	m.tickBattlesShard(ctx, now, shard)
}

var (
	_ BattleRuntime = (*Manager)(nil)
	_ BattleSink    = (Notifier)(nil)
)
