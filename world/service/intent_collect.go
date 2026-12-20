package service

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/world/model"
)

// collectIntent 处理采集：先清守军/占领，再原地采集并带战利品返程。
type collectIntent struct {
	noopIntent
}

func (collectIntent) ValidateCreate(m *Manager, in *intentCreateInput) error {
	if in == nil || in.Tile == nil {
		return fmt.Errorf("target tile has no object")
	}
	m.ensureTileGarrison(in.Tile)
	if model.Structure(in.Tile.Structure) != model.StructureResource {
		return fmt.Errorf("target is not resource")
	}
	return nil
}

func (collectIntent) OnArrive(ctx context.Context, m *Manager, march *model.March, tile *model.Tile, now int64) {
	if tile == nil {
		m.failMarch(ctx, march, now, "target gone")
		return
	}
	m.ensureTileGarrison(tile)
	if !m.targetMatches(march.Target, tile) {
		m.failMarch(ctx, march, now, "target changed")
		return
	}
	if model.Structure(tile.Structure) != model.StructureResource {
		m.failMarch(ctx, march, now, "target is not resource")
		return
	}
	if sameTileOwner(tile, march.RoleID, march.GuildID) {
		m.startCollect(ctx, march, tile, now)
		return
	}
	if len(tile.Garrisons) > 0 {
		if err := m.startBattle(ctx, march, tile, now); err != nil {
			m.failMarch(ctx, march, now, err.Error())
		}
		return
	}
	m.occupyTile(ctx, march, tile, now)
	m.startCollect(ctx, march, tile, now)
}

func (collectIntent) OnTimer(ctx context.Context, m *Manager, march *model.March, now int64) {
	m.finishCollect(ctx, march, now)
}

func (collectIntent) OnBattleEnd(ctx context.Context, m *Manager, march *model.March, tile *model.Tile, winner int32, survivors map[int64][]model.UnitStack, now int64) {
	if winner != 1 || tile == nil {
		m.startMarchReturn(ctx, march, survivors, now)
		return
	}
	m.occupyTile(ctx, march, tile, now)
	m.startCollect(ctx, march, tile, now)
}
