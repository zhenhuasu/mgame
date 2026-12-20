package service

import (
	"context"
	"fmt"
	"time"

	"github.com/zhenhuasu/mgame/world/model"
)

// huntIntent 处理打怪：目标必须是存活怪物，胜利后进入刷新计时并恢复 NPC 守军。
type huntIntent struct {
	noopIntent
}

func (huntIntent) ValidateCreate(m *Manager, in *intentCreateInput) error {
	if in == nil || in.Tile == nil {
		return fmt.Errorf("target tile has no object")
	}
	m.ensureTileGarrison(in.Tile)
	typ := in.Tile.TargetType
	if typ == model.TargetUnspecified {
		typ = m.deriveTargetType(in.Tile)
	}
	if typ != model.TargetMonster {
		return fmt.Errorf("target is not monster")
	}
	if in.Tile.MonsterRespawnAtMS > 0 {
		return fmt.Errorf("monster unavailable")
	}
	return nil
}

func (huntIntent) OnArrive(ctx context.Context, m *Manager, march *model.March, tile *model.Tile, now int64) {
	if tile == nil {
		m.failMarch(ctx, march, now, "target gone")
		return
	}
	m.ensureTileGarrison(tile)
	if !m.targetMatches(march.Target, tile) {
		m.failMarch(ctx, march, now, "target changed")
		return
	}
	if tile.MonsterRespawnAtMS > 0 || len(tile.Garrisons) == 0 {
		m.failMarch(ctx, march, now, "monster unavailable")
		return
	}
	if err := m.startBattle(ctx, march, tile, now); err != nil {
		m.failMarch(ctx, march, now, err.Error())
	}
}

func (huntIntent) OnBattleEnd(ctx context.Context, m *Manager, march *model.March, tile *model.Tile, winner int32, survivors map[int64][]model.UnitStack, now int64) {
	if winner != 1 || tile == nil {
		m.startMarchReturn(ctx, march, survivors, now)
		return
	}
	m.defeatMonster(ctx, march, tile, now)
	m.startMarchReturn(ctx, march, survivors, now)
}

// defeatMonster 清空怪物守军并安排刷新。
func (m *Manager) defeatMonster(ctx context.Context, _ *model.March, tile *model.Tile, now int64) {
	if tile == nil {
		return
	}
	respawn := int64(600000)
	if obj, ok := genObjectAt(m.gen, tile.TileID); ok && obj.RespawnMS > 0 {
		respawn = obj.RespawnMS
	}
	tile.MonsterRespawnAtMS = now + respawn
	tile.Garrisons = nil
	tile.Garrison = nil
	tile.GarrisonRoleID = 0
	tile.GarrisonGuildID = 0
	tile.StateFlags &^= 1
	tile.TargetType = model.TargetMonster
	tile.Version++
	tile.UpdatedAtMS = now
	m.saveTile(ctx, tile)
	m.markChunkDirty(tile.ChunkID)
	m.scheduleMonsterDue(tile, tile.Version)
	monsterDefeatTotal.Inc()
}

// respawnMonster 在刷新时间到达时恢复模板内的 NPC 守军；已刷新/非怪物地块直接跳过。
func (m *Manager) respawnMonster(ctx context.Context, tileID int64, now int64) {
	tile := m.store.Tile(tileID)
	if tile == nil || tile.MonsterRespawnAtMS == 0 || tile.MonsterRespawnAtMS > now {
		return
	}
	obj, ok := genObjectAt(m.gen, tileID)
	if !ok || obj.Kind != "monster" {
		return
	}
	var npc []model.UnitStack
	for _, u := range obj.NPCUnits {
		npc = append(npc, model.UnitStack{UnitID: u.UnitID, Count: u.Count})
	}
	tile.Garrisons = nil
	if len(npc) > 0 {
		tile.Garrisons = []model.GarrisonEntry{{NPC: true, Units: npc, JoinedAtMS: now}}
		tile.StateFlags |= 1
	} else {
		tile.StateFlags &^= 1
	}
	tile.MonsterRespawnAtMS = 0
	tile.TargetType = model.TargetMonster
	tile.Version++
	tile.UpdatedAtMS = time.Now().UnixMilli()
	tile.NormalizeGarrison()
	monsterRespawnTotal.Inc()
	m.saveTile(ctx, tile)
	m.markChunkDirty(tile.ChunkID)
}
