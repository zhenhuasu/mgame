package service

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/world/model"
)

// withdrawIntent 处理撤退驻军：只取回角色自身/公会来源的 entry，不搬空其他驻军或 NPC。
type withdrawIntent struct {
	noopIntent
}

func (withdrawIntent) ValidateCreate(_ *Manager, in *intentCreateInput) error {
	return validateOwnedTarget(in.Tile, in.RoleID, in.GuildID)
}

func withdrawIntentMatches(tile *model.Tile, march *model.March, entry model.GarrisonEntry) bool {
	if entry.NPC {
		return false
	}
	if entry.SourceMarchID != 0 && entry.SourceMarchID == march.MarchID {
		return true
	}
	if entry.RoleID == march.RoleID {
		return true
	}
	return march.GuildID != 0 && tile.OwnerGuildID == march.GuildID && entry.GuildID == march.GuildID
}

func (withdrawIntent) OnArrive(ctx context.Context, m *Manager, march *model.March, tile *model.Tile, now int64) {
	if tile == nil {
		m.failMarch(ctx, march, now, "target gone")
		return
	}
	m.ensureTileGarrison(tile)
	if !m.targetMatches(march.Target, tile) || !sameTileOwner(tile, march.RoleID, march.GuildID) {
		m.failMarch(ctx, march, now, "target changed")
		return
	}
	var kept []model.GarrisonEntry
	var withdrawn []model.UnitStack
	for _, g := range tile.Garrisons {
		if withdrawIntentMatches(tile, march, g) {
			withdrawn = model.MergeUnitStacks(withdrawn, g.Units)
			continue
		}
		kept = append(kept, g)
	}
	if len(withdrawn) == 0 {
		m.failMarch(ctx, march, now, "no garrison to withdraw")
		return
	}
	tile.Garrisons = kept
	if len(kept) == 0 {
		tile.StateFlags &^= 1
	}
	tile.Version++
	tile.UpdatedAtMS = now
	tile.NormalizeGarrison()
	m.saveTile(ctx, tile)
	m.markChunkDirty(tile.ChunkID)

	// 撤退部队并入发起者返程部队；game 侧 request 锁在 RETURN 事件中统一结算。
	if len(march.Members) == 0 {
		normalizeMarch(march)
	}
	member := &march.Members[0]
	member.Units = model.MergeUnitStacks(member.Units, withdrawn)
	march.Units = model.MergeUnitStacks(march.Units, withdrawn)
	m.startMarchReturn(ctx, march, map[int64][]model.UnitStack{member.RoleID: member.Units}, now)
}

func (withdrawIntent) ValidateWithdrawTarget(tile *model.Tile, march *model.March) error {
	if tile == nil {
		return fmt.Errorf("target gone")
	}
	return nil
}
