package march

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

func (h combatIntent) ValidateCreate(env IntentEnv, in *IntentCreateInput) error {
	if in == nil || in.Tile == nil {
		return fmt.Errorf("target tile has no object")
	}
	env.EnsureTileGarrison(in.Tile)
	if SameTileOwner(in.Tile, in.RoleID, in.GuildID) {
		return fmt.Errorf("target already owned")
	}
	if h.intent == model.MarchIntentOccupy && model.Structure(in.Tile.Structure) == model.StructureMainCity {
		return fmt.Errorf("city is protected")
	}
	typ := in.Tile.TargetType
	if typ == model.TargetUnspecified {
		typ = env.DeriveTargetType(in.Tile)
	}
	if h.intent == model.MarchIntentOccupy && typ == model.TargetMonster {
		return fmt.Errorf("monster cannot be occupied")
	}
	return nil
}

func (h combatIntent) OnArrive(ctx context.Context, env IntentEnv, march *model.March, tile *model.Tile, now int64) {
	if tile == nil {
		env.FailMarch(ctx, march, now, "target gone")
		return
	}
	env.EnsureTileGarrison(tile)
	if !env.TargetMatches(march.Target, tile) {
		env.FailMarch(ctx, march, now, "target changed")
		return
	}
	if SameTileOwner(tile, march.RoleID, march.GuildID) {
		env.FailMarch(ctx, march, now, "target already owned")
		return
	}
	if model.Structure(tile.Structure) == model.StructureMainCity {
		env.FailMarch(ctx, march, now, "city is protected")
		return
	}
	if len(tile.Garrisons) > 0 {
		if err := env.StartBattle(ctx, march, tile, now); err != nil {
			env.FailMarch(ctx, march, now, err.Error())
		}
		return
	}
	if h.intent == model.MarchIntentOccupy {
		env.OccupyTile(ctx, march, tile, now)
	}
	env.StartMarchReturn(ctx, march, nil, now)
}

func (h combatIntent) OnBattleEnd(ctx context.Context, env IntentEnv, march *model.March, tile *model.Tile, winner int32, survivors map[int64][]model.UnitStack, now int64) {
	if winner != 1 || tile == nil {
		env.StartMarchReturn(ctx, march, survivors, now)
		return
	}
	env.EnsureTileGarrison(tile)
	if tile.TargetType == model.TargetMonster {
		env.DefeatMonster(ctx, march, tile, now)
		env.StartMarchReturn(ctx, march, survivors, now)
		return
	}
	if IntentOf(march) == model.MarchIntentOccupy {
		env.OccupyTile(ctx, march, tile, now)
	}
	env.StartMarchReturn(ctx, march, survivors, now)
}
