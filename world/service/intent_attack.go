package service

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/world/model"
)

// combatIntent 处理进攻/占领两类需先击溃守军的目标。
type combatIntent struct {
	noopIntent
	intent model.MarchIntent
}

func (h combatIntent) ValidateCreate(m *Manager, in *intentCreateInput) error {
	if in == nil || in.Tile == nil {
		return fmt.Errorf("target tile has no object")
	}
	m.ensureTileGarrison(in.Tile)
	if sameTileOwner(in.Tile, in.RoleID, in.GuildID) {
		return fmt.Errorf("target already owned")
	}
	if h.intent == model.MarchIntentOccupy && model.Structure(in.Tile.Structure) == model.StructureMainCity {
		return fmt.Errorf("city is protected")
	}
	typ := in.Tile.TargetType
	if typ == model.TargetUnspecified {
		typ = m.deriveTargetType(in.Tile)
	}
	if h.intent == model.MarchIntentOccupy && typ == model.TargetMonster {
		return fmt.Errorf("monster cannot be occupied")
	}
	return nil
}

func (h combatIntent) OnArrive(ctx context.Context, m *Manager, march *model.March, tile *model.Tile, now int64) {
	if tile == nil {
		m.failMarch(ctx, march, now, "target gone")
		return
	}
	m.ensureTileGarrison(tile)
	if !m.targetMatches(march.Target, tile) {
		m.failMarch(ctx, march, now, "target changed")
		return
	}
	if sameTileOwner(tile, march.RoleID, march.GuildID) {
		m.failMarch(ctx, march, now, "target already owned")
		return
	}
	if model.Structure(tile.Structure) == model.StructureMainCity {
		m.failMarch(ctx, march, now, "city is protected")
		return
	}
	if len(tile.Garrisons) > 0 {
		if err := m.startBattle(ctx, march, tile, now); err != nil {
			m.failMarch(ctx, march, now, err.Error())
		}
		return
	}
	if h.intent == model.MarchIntentOccupy {
		m.occupyTile(ctx, march, tile, now)
	}
	m.startMarchReturn(ctx, march, nil, now)
}

func (h combatIntent) OnBattleEnd(ctx context.Context, m *Manager, march *model.March, tile *model.Tile, winner int32, survivors map[int64][]model.UnitStack, now int64) {
	if winner != 1 || tile == nil {
		m.startMarchReturn(ctx, march, survivors, now)
		return
	}
	m.ensureTileGarrison(tile)
	if tile.TargetType == model.TargetMonster {
		m.defeatMonster(ctx, march, tile, now)
		m.startMarchReturn(ctx, march, survivors, now)
		return
	}
	if marchIntentOf(march) == model.MarchIntentOccupy {
		m.occupyTile(ctx, march, tile, now)
	}
	m.startMarchReturn(ctx, march, survivors, now)
}
