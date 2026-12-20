package march

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/world/model"
)

// collectIntent 处理采集：先清守军/占领，再原地采集并带战利品返程。
type collectIntent struct {
	noopIntent
}

func (collectIntent) ValidateCreate(env IntentEnv, in *IntentCreateInput) error {
	if in == nil || in.Tile == nil {
		return fmt.Errorf("target tile has no object")
	}
	env.EnsureTileGarrison(in.Tile)
	if model.Structure(in.Tile.Structure) != model.StructureResource {
		return fmt.Errorf("target is not resource")
	}
	return nil
}

func (collectIntent) OnArrive(ctx context.Context, env IntentEnv, march *model.March, tile *model.Tile, now int64) {
	if tile == nil {
		env.FailMarch(ctx, march, now, "target gone")
		return
	}
	env.EnsureTileGarrison(tile)
	if !env.TargetMatches(march.Target, tile) {
		env.FailMarch(ctx, march, now, "target changed")
		return
	}
	if model.Structure(tile.Structure) != model.StructureResource {
		env.FailMarch(ctx, march, now, "target is not resource")
		return
	}
	if SameTileOwner(tile, march.RoleID, march.GuildID) {
		env.StartCollect(ctx, march, tile, now)
		return
	}
	if len(tile.Garrisons) > 0 {
		if err := env.StartBattle(ctx, march, tile, now); err != nil {
			env.FailMarch(ctx, march, now, err.Error())
		}
		return
	}
	env.OccupyTile(ctx, march, tile, now)
	env.StartCollect(ctx, march, tile, now)
}

func (collectIntent) OnTimer(ctx context.Context, env IntentEnv, march *model.March, now int64) {
	env.FinishCollect(ctx, march, now)
}

func (collectIntent) OnBattleEnd(ctx context.Context, env IntentEnv, march *model.March, tile *model.Tile, winner int32, survivors map[int64][]model.UnitStack, now int64) {
	if winner != 1 || tile == nil {
		env.StartMarchReturn(ctx, march, survivors, now)
		return
	}
	env.OccupyTile(ctx, march, tile, now)
	env.StartCollect(ctx, march, tile, now)
}
