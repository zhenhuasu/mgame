package service

import (
	"context"
	"time"

	"github.com/zhenhuasu/mgame/world/model"
	svcmetrics "github.com/zhenhuasu/mgame/world/service/internal/metrics"
)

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
	svcmetrics.MonsterDefeatTotal.Inc()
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
	svcmetrics.MonsterRespawnTotal.Inc()
	m.saveTile(ctx, tile)
	m.markChunkDirty(tile.ChunkID)
}
