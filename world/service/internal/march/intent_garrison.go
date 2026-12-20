package march

import (
	"context"

	"github.com/zhenhuasu/mgame/world/model"
)

// garrisonIntent 处理增援/驻防：保留独立 GarrisonEntry，不覆盖其他角色/NPC 驻军。
type garrisonIntent struct {
	noopIntent
}

func (garrisonIntent) ValidateCreate(_ IntentEnv, in *IntentCreateInput) error {
	return ValidateOwnedTarget(in.Tile, in.RoleID, in.GuildID)
}

func (garrisonIntent) OnArrive(ctx context.Context, env IntentEnv, march *model.March, tile *model.Tile, now int64) {
	if tile == nil {
		env.FailMarch(ctx, march, now, "target gone")
		return
	}
	env.EnsureTileGarrison(tile)
	if !env.TargetMatches(march.Target, tile) || !SameTileOwner(tile, march.RoleID, march.GuildID) {
		env.FailMarch(ctx, march, now, "target changed")
		return
	}
	if tile.BattleID != 0 && env.JoinBattleDefender(ctx, march, tile, now) {
		return
	}
	for i := range march.Members {
		member := &march.Members[i]
		units := model.CloneUnits(member.Units)
		if len(units) == 0 {
			continue
		}
		addGarrisonEntry(tile, model.GarrisonEntry{
			RoleID: member.RoleID, GuildID: member.GuildID,
			SourceMarchID: march.MarchID, LockID: member.LockID,
			Units: units, JoinedAtMS: now,
		})
	}
	tile.Version++
	tile.UpdatedAtMS = now
	tile.NormalizeGarrison()
	env.SaveTile(ctx, tile)
	env.MarkChunkDirty(tile.ChunkID)
	env.FinishReinforce(ctx, march, nil, now)
}

// addGarrisonEntry 合并同角色同来源的账本项，避免同一次增援重复产生碎片。
func addGarrisonEntry(tile *model.Tile, entry model.GarrisonEntry) {
	if tile == nil || len(entry.Units) == 0 {
		return
	}
	for i := range tile.Garrisons {
		g := &tile.Garrisons[i]
		if g.NPC == entry.NPC && g.RoleID == entry.RoleID && g.GuildID == entry.GuildID &&
			g.SourceMarchID == entry.SourceMarchID && g.LockID == entry.LockID {
			g.Units = model.MergeUnitStacks(g.Units, entry.Units)
			g.JoinedAtMS = entry.JoinedAtMS
			return
		}
	}
	tile.Garrisons = append(tile.Garrisons, entry)
}
