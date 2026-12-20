package service

import (
	"context"
	"testing"

	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/model"
)

// seedBattleTile 把目标地块放入 store，便于在不启动 ticker 的情况下验证结算。
func seedBattleTile(m *Manager, tileID int64, targetType model.TargetType, garrisons []model.GarrisonEntry) *model.Tile {
	x, z := model.TileCoords(tileID)
	tile := &model.Tile{
		WorldID: m.opts.WorldID, TileID: tileID, X: x, Z: z,
		ChunkID: model.TileChunkID(x, z, m.gen.ChunkSize()), MapVersion: m.opts.MapVersion,
		TargetType: targetType, Garrisons: garrisons, StateFlags: 1, Version: 1,
	}
	m.store.PutTile(tile)
	return m.store.Tile(tileID)
}

func battleUnit(id, roleID int64, side model.BattleSide, count int64, hp int64) model.BattleUnit {
	return model.BattleUnit{
		BattleUnitID: id, RoleID: roleID, Side: side, UnitID: 1,
		Count: count, HP: hp, MaxHP: 10, Energy: 100, Cooldowns: map[int64]int32{},
	}
}

// TestBattleFinishDrawPreservesGarrison 验证平局不按战损清空/改写驻军，且每个参战角色独立结算。
func TestBattleFinishDrawPreservesGarrison(t *testing.T) {
	m := newBattleTestManager(t)
	notifier := &captureNotifier{}
	m.SetNotifier(notifier)
	original := []model.GarrisonEntry{
		{RoleID: 2001, Units: []model.UnitStack{{UnitID: 1, Count: 3}}},
		{NPC: true, Units: []model.UnitStack{{UnitID: 1, Count: 2}}},
	}
	tile := seedBattleTile(m, model.TileID(8, 8), model.TargetMonster, original)
	b := &model.Battle{
		BattleID: 5, TileID: tile.TileID, State: model.BattleRunning,
		AttackerRoleID: 1001, AttackerMarchID: 0,
		Participants: []model.BattleParticipant{
			{RoleID: 1001, Side: model.SideAttacker, LockID: "lock-a", ClientSeq: 11},
			{RoleID: 1002, Side: model.SideAttacker, LockID: "lock-b", ClientSeq: 22},
			{RoleID: 0, Side: model.SideDefender, NPC: true},
		},
		Attacker: []model.BattleUnit{
			battleUnit(1, 1001, model.SideAttacker, 0, 0),
			battleUnit(2, 1002, model.SideAttacker, 1, 10),
		},
		Defender: []model.BattleUnit{battleUnit(3, 0, model.SideDefender, 1, 10)},
	}
	m.mu.Lock()
	m.battles[b.BattleID] = b
	m.battleShards[m.battleShardIndex(b.BattleID)][b.BattleID] = struct{}{}
	m.finishBattleLocked(context.Background(), b, nil, 0, 1000)
	m.mu.Unlock()

	got := m.store.Tile(tile.TileID)
	if len(got.Garrisons) != len(original) {
		t.Fatalf("draw changed garrison: %+v want %+v", got.Garrisons, original)
	}
	for i := range original {
		if got.Garrisons[i].RoleID != original[i].RoleID || got.Garrisons[i].NPC != original[i].NPC || len(got.Garrisons[i].Units) != len(original[i].Units) || got.Garrisons[i].Units[0].Count != original[i].Units[0].Count {
			t.Fatalf("draw rewrote garrison[%d]: %+v want %+v", i, got.Garrisons[i], original[i])
		}
	}
	// 两个进攻角色各收到独立 BATTLE 事件（防守 NPC 不下发），平局不带击杀归属。
	byRole := map[int64]*pb.WorldEvent{}
	for _, ev := range notifier.events {
		if ev.Type == pb.WorldEventType_WORLD_EVENT_BATTLE {
			byRole[ev.RoleId] = ev
		}
	}
	if len(byRole) != 2 || byRole[1001].LockId != "lock-a" || byRole[1002].LockId != "lock-b" {
		t.Fatalf("participant events missing: %+v", byRole)
	}
	if byRole[1001].Battle.Winner != 0 || byRole[1002].Battle.Winner != 0 {
		t.Fatalf("draw winner not propagated: %+v %+v", byRole[1001].Battle, byRole[1002].Battle)
	}
	// 重复结算必须幂等，不能再次改动驻军或事件。
	before := len(notifier.events)
	m.mu.Lock()
	m.finishBattleLocked(context.Background(), b, nil, 0, 2000)
	m.mu.Unlock()
	if len(notifier.events) != before {
		t.Fatalf("duplicate finish dispatched events: %d -> %d", before, len(notifier.events))
	}
}

// TestBattleFinishMultiAttackerRewards 验证多进攻参与者按贡献拆分奖励并保留各角色 LockID。
func TestBattleFinishMultiAttackerRewards(t *testing.T) {
	m := newBattleTestManager(t)
	notifier := &captureNotifier{}
	m.SetNotifier(notifier)
	var objTile int64
	var totalReward int64
	for _, obj := range m.gen.Objects() {
		if obj.Kind == "monster" && len(obj.BattleRewards) > 0 {
			objTile = obj.TileID
			for _, r := range obj.BattleRewards {
				totalReward += r.Count
			}
			break
		}
	}
	if objTile == 0 || totalReward <= 0 {
		t.Skip("no rewarded monster object in data")
	}
	tile := seedBattleTile(m, objTile, model.TargetMonster, []model.GarrisonEntry{
		{NPC: true, Units: []model.UnitStack{{UnitID: 1, Count: 1}}},
	})
	b := &model.Battle{
		BattleID: 6, TileID: tile.TileID, State: model.BattleRunning,
		AttackerRoleID: 1001,
		Participants: []model.BattleParticipant{
			{RoleID: 1001, Side: model.SideAttacker, LockID: "lock-a", ClientSeq: 11, Contribution: 3},
			{RoleID: 1002, Side: model.SideAttacker, LockID: "lock-b", ClientSeq: 22, Contribution: 1},
			{RoleID: 0, Side: model.SideDefender, NPC: true},
		},
		Attacker: []model.BattleUnit{
			battleUnit(1, 1001, model.SideAttacker, 1, 10),
			battleUnit(2, 1002, model.SideAttacker, 1, 10),
		},
		Defender: []model.BattleUnit{battleUnit(3, 0, model.SideDefender, 0, 0)},
	}
	// 记录初始驻军，验证 NPC 全灭后重建为空。
	m.mu.Lock()
	m.battles[b.BattleID] = b
	m.battleShards[m.battleShardIndex(b.BattleID)][b.BattleID] = struct{}{}
	m.finishBattleLocked(context.Background(), b, nil, 1, 1000)
	m.mu.Unlock()
	if got := m.store.Tile(tile.TileID); len(got.Garrisons) != 0 {
		t.Fatalf("NPC defeated but garrison remains: %+v", got.Garrisons)
	}
	events := map[int64]*pb.WorldEvent{}
	for _, ev := range notifier.events {
		if ev.Type == pb.WorldEventType_WORLD_EVENT_BATTLE {
			events[ev.RoleId] = ev
		}
	}
	if len(events) != 2 || events[1001].LockId != "lock-a" || events[1002].LockId != "lock-b" {
		t.Fatalf("bad participant events: %+v", events)
	}
	var sum int64
	for _, roleID := range []int64{1001, 1002} {
		bt := events[roleID].Battle
		if bt.Winner != 1 || events[roleID].SettlementKey == "" {
			t.Fatalf("bad settlement fields for %d: %+v", roleID, events[roleID])
		}
		for _, rw := range bt.Rewards {
			sum += rw.Count
		}
	}
	if sum != totalReward {
		t.Fatalf("reward split sum=%d want %d", sum, totalReward)
	}
}

// TestBattleFinishDefenderRebuildsGarrisons 验证防守胜利后按参与者重建 NPC/个人驻军并保留来源与 LockID。
func TestBattleFinishDefenderRebuildsGarrisons(t *testing.T) {
	m := newBattleTestManager(t)
	notifier := &captureNotifier{}
	m.SetNotifier(notifier)
	tile := seedBattleTile(m, model.TileID(9, 9), model.TargetMonster, []model.GarrisonEntry{
		{NPC: true, Units: []model.UnitStack{{UnitID: 1, Count: 1}}},
	})
	b := &model.Battle{
		BattleID: 7, TileID: tile.TileID, State: model.BattleRunning,
		AttackerRoleID: 1001, DefenderRoleID: 0,
		Participants: []model.BattleParticipant{
			{RoleID: 1001, Side: model.SideAttacker, LockID: "atk", ClientSeq: 1},
			{RoleID: 0, Side: model.SideDefender, NPC: true, Contribution: 4},
			{RoleID: 3001, Side: model.SideDefender, LockID: "def-lock", SourceMarchID: 88, Contribution: 6},
		},
		Attacker: []model.BattleUnit{battleUnit(1, 1001, model.SideAttacker, 0, 0)},
		Defender: []model.BattleUnit{
			battleUnit(2, 0, model.SideDefender, 1, 10),
			battleUnit(3, 3001, model.SideDefender, 1, 10),
		},
	}
	m.mu.Lock()
	m.battles[b.BattleID] = b
	m.battleShards[m.battleShardIndex(b.BattleID)][b.BattleID] = struct{}{}
	m.finishBattleLocked(context.Background(), b, nil, 2, 1000)
	m.mu.Unlock()
	got := m.store.Tile(tile.TileID)
	if len(got.Garrisons) != 2 {
		t.Fatalf("garrisons=%+v want 2 entries", got.Garrisons)
	}
	var npc, player bool
	for _, g := range got.Garrisons {
		if g.NPC {
			npc = true
		}
		if g.RoleID == 3001 && g.LockID == "def-lock" && g.SourceMarchID == 88 && g.Contribution == 6 {
			player = true
		}
	}
	if !npc || !player {
		t.Fatalf("rebuilt garrisons missing entry: %+v", got.Garrisons)
	}
	// 防守方角色也收到自己的结算事件，败方进攻角色收到失败结果且无奖励。
	byRole := map[int64]*pb.WorldEvent{}
	for _, ev := range notifier.events {
		if ev.Type == pb.WorldEventType_WORLD_EVENT_BATTLE {
			byRole[ev.RoleId] = ev
		}
	}
	if byRole[3001] == nil || byRole[3001].Battle.Winner != 2 || byRole[3001].LockId != "def-lock" {
		t.Fatalf("defender event missing: %+v", byRole[3001])
	}
	if byRole[1001] == nil || byRole[1001].Battle.Winner != 2 || len(byRole[1001].Battle.Rewards) != 0 {
		t.Fatalf("attacker lose event bad: %+v", byRole[1001])
	}
}
