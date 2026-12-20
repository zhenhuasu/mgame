package service

import (
	"context"

	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/world/service/internal/battle"
	"github.com/zhenhuasu/mgame/world/service/internal/rally"
	"github.com/zhenhuasu/mgame/world/service/internal/viewport"
)

// RallyCreate 创建集结招募。
func (m *Manager) RallyCreate(ctx context.Context, roleID, guildID int64, req *pb.RallyCreateReq) (*model.Rally, error) {
	return m.rallySvc.Create(ctx, roleID, guildID, req)
}

// RallyJoin 加入招募中的集结。
func (m *Manager) RallyJoin(ctx context.Context, roleID, guildID int64, req *pb.RallyJoinReq) (*model.Rally, error) {
	return m.rallySvc.Join(ctx, roleID, guildID, req)
}

// RallyLeave 成员离开招募中的集结。
func (m *Manager) RallyLeave(ctx context.Context, roleID, rallyID, clientSeq int64) (*model.Rally, error) {
	return m.rallySvc.Leave(ctx, roleID, rallyID, clientSeq)
}

// RallyLaunch 发起集结并生成队长 March。
func (m *Manager) RallyLaunch(ctx context.Context, roleID, rallyID, clientSeq int64) (*model.Rally, *model.March, error) {
	return m.rallySvc.Launch(ctx, roleID, rallyID, clientSeq)
}

// RallyCancel 取消集结。
func (m *Manager) RallyCancel(ctx context.Context, roleID, rallyID, clientSeq int64) (*model.Rally, error) {
	return m.rallySvc.Cancel(ctx, roleID, rallyID, clientSeq)
}

// NotifyRallyFailed 通知 game 释放尚未成功加入/创建集结的锁定部队。
func (m *Manager) NotifyRallyFailed(roleID, clientSeq int64, lockID, reason string) {
	m.rallySvc.NotifyFailed(roleID, clientSeq, lockID, reason)
}

// RallyInfo 返回指定集结当前快照。
func (m *Manager) RallyInfo(rallyID int64) *pb.RallyInfo { return m.rallySvc.Info(rallyID) }

// Rallies 返回当前活跃集结快照。
func (m *Manager) Rallies(worldID int64) []*pb.RallyInfo { return m.rallySvc.List(worldID) }

// Info 返回客户端缓存世界所需的元信息。
func (m *Manager) Info() *pb.WorldInfo { return m.viewSvc.Info() }

// Viewport 返回视口内静态 RLE 与动态地块，并登记角色视口订阅。
func (m *Manager) Viewport(ctx context.Context, roleID int64, centerX, centerZ, radius int32) (*pb.WorldInfo, []*pb.WorldChunk, error) {
	return m.viewSvc.Viewport(ctx, roleID, centerX, centerZ, radius)
}

// TileDetail 返回单个地块详情。
func (m *Manager) TileDetail(ctx context.Context, tileID int64) (*pb.WorldTile, *pb.WorldCity, error) {
	return m.viewSvc.TileDetail(ctx, tileID)
}

func (m *Manager) chunkForTile(tileID int64) []*pb.WorldChunk {
	return m.viewSvc.ChunkForTile(tileID)
}
func (m *Manager) markChunkDirty(chunkID int64) { m.viewSvc.MarkDirty(chunkID) }
func (m *Manager) flushViewChanges()            { m.viewSvc.FlushChanges() }

// AckOutbox 标记 game 已确认的事件。
func (m *Manager) AckOutbox(ctx context.Context, eventID int64) error {
	return m.outboxSvc.Ack(ctx, eventID)
}

// 根包公开错误别名，保持与内部包错误可直接比较。
var (
	ErrRallyNotFound      = rally.ErrNotFound
	ErrRallyInvalid       = rally.ErrInvalid
	ErrRallyState         = rally.ErrState
	ErrRallyLimit         = rally.ErrLimit
	ErrViewportOutOfRange = viewport.ErrViewportOutOfRange
	ErrTileNotFound       = viewport.ErrTileNotFound

	ErrBattleNotFound = battle.ErrBattleNotFound
	ErrBattleClosed   = battle.ErrBattleClosed
	ErrBattleNotYours = battle.ErrBattleNotYours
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

// battleSink 把战斗包的下行推送适配到根包 Notifier，保持动态注入的 notifier 生效。
type battleSink struct{ m *Manager }

func (s battleSink) PushWorld(roleIDs []int64, msg interface{}) {
	if s.m != nil {
		s.m.push(roleIDs, msg)
	}
}

// CastBattle 把技能指令转交战斗服务。
func (m *Manager) CastBattle(roleID, battleID, casterID, skillID, targetID, clientSeq int64, clientTick int32) (int32, error) {
	return m.battleSvc.Cast(roleID, battleID, casterID, skillID, targetID, clientSeq, clientTick)
}

// BattleAction 处理撤退等指令。
func (m *Manager) BattleAction(ctx context.Context, roleID, battleID int64, action pb.BattleAction) error {
	return m.battleSvc.Action(ctx, roleID, battleID, action)
}

// BattleSnapshot 返回单场战斗快照。
func (m *Manager) BattleSnapshot(roleID, battleID int64) (*pb.BattleSnapshotNotify, error) {
	return m.battleSvc.Snapshot(roleID, battleID)
}

// BattleSnapshotByID 返回管理/观战用快照。
func (m *Manager) BattleSnapshotByID(roleID, battleID int64) (*pb.BattleSnapshotNotify, error) {
	return m.battleSvc.SnapshotByID(roleID, battleID)
}

// BattleReplay 返回按 tick 排序的关键帧与指令日志。
func (m *Manager) BattleReplay(ctx context.Context, roleID, battleID int64, fromTick, limit int32) (*pb.BattleReplayAck, error) {
	return m.battleSvc.Replay(ctx, roleID, battleID, fromTick, limit)
}

// SpectateBattle 订阅/取消订阅进行中战斗的只读快照。
func (m *Manager) SpectateBattle(roleID, battleID int64, stop bool) error {
	return m.battleSvc.Spectate(roleID, battleID, stop)
}

// Battles 返回参与中的战斗快照。
func (m *Manager) Battles(roleID int64) []*pb.BattleInfo {
	return m.battleSvc.Battles(roleID)
}

// AdvanceBattleShard 推进单个战斗分片；每个分片由独立 ticker 顺序调用。
func (m *Manager) AdvanceBattleShard(ctx context.Context, now int64, shard int) {
	if m == nil || m.battleSvc == nil {
		return
	}
	m.battleSvc.AdvanceShard(ctx, now, shard)
}

var (
	_ BattleRuntime = (*Manager)(nil)
	_ BattleSink    = (Notifier)(nil)
)
