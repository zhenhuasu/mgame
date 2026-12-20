package march

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/world/model"
)

// huntIntent 处理打怪：目标必须是存活怪物，胜利后进入刷新计时并恢复 NPC 守军。
type huntIntent struct {
	noopIntent
}

func (huntIntent) ValidateCreate(env IntentEnv, in *IntentCreateInput) error {
	if in == nil || in.Tile == nil {
		return fmt.Errorf("target tile has no object")
	}
	env.EnsureTileGarrison(in.Tile)
	typ := in.Tile.TargetType
	if typ == model.TargetUnspecified {
		typ = env.DeriveTargetType(in.Tile)
	}
	if typ != model.TargetMonster {
		return fmt.Errorf("target is not monster")
	}
	if in.Tile.MonsterRespawnAtMS > 0 {
		return fmt.Errorf("monster unavailable")
	}
	return nil
}

func (huntIntent) OnArrive(ctx context.Context, env IntentEnv, march *model.March, tile *model.Tile, now int64) {
	if tile == nil {
		env.FailMarch(ctx, march, now, "target gone")
		return
	}
	env.EnsureTileGarrison(tile)
	if !env.TargetMatches(march.Target, tile) {
		env.FailMarch(ctx, march, now, "target changed")
		return
	}
	if tile.MonsterRespawnAtMS > 0 || len(tile.Garrisons) == 0 {
		env.FailMarch(ctx, march, now, "monster unavailable")
		return
	}
	if err := env.StartBattle(ctx, march, tile, now); err != nil {
		env.FailMarch(ctx, march, now, err.Error())
	}
}

func (huntIntent) OnBattleEnd(ctx context.Context, env IntentEnv, march *model.March, tile *model.Tile, winner int32, survivors map[int64][]model.UnitStack, now int64) {
	if winner != 1 || tile == nil {
		env.StartMarchReturn(ctx, march, survivors, now)
		return
	}
	env.DefeatMonster(ctx, march, tile, now)
	env.StartMarchReturn(ctx, march, survivors, now)
}
