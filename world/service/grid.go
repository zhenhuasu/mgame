package service

import (
	"context"

	"github.com/zhenhuasu/mgame/world/mapgen"
	"github.com/zhenhuasu/mgame/world/model"
)

type worldGrid struct{ m *Manager }

func (g worldGrid) Width() int32  { return g.m.gen.Width() }
func (g worldGrid) Height() int32 { return g.m.gen.Height() }

func (g worldGrid) Passable(x, z int32) bool { return g.m.gen.Passable(x, z) }

func (g worldGrid) Blocked(x, z int32) bool {
	tile := g.m.store.Tile(model.TileID(x, z))
	if tile == nil {
		return false
	}
	if tile.Structure != uint8(model.StructureNone) {
		return true
	}
	return tile.OwnerRoleID != 0 || tile.OwnerGuildID != 0
}

func structureForObject(kind string) uint8 {
	switch kind {
	case "fort":
		return uint8(model.StructureFort)
	case "neutral_city":
		return uint8(model.StructureNeutralCity)
	default:
		return uint8(model.StructureResource)
	}
}

func genObjectAt(g *mapgen.Generator, tileID int64) (mapgen.Object, bool) {
	x, z := model.TileCoords(tileID)
	return g.ObjectAt(x, z)
}

// findPath 通过寻路 worker 池查找路径；grid 适配 Manager 的静态地形与动态阻挡。
func (m *Manager) findPath(ctx context.Context, sx, sz, tx, tz int32) ([]int32, error) {
	return m.paths.Find(ctx, worldGrid{m: m}, sx, sz, tx, tz, int(m.opts.March.MaxPathSteps))
}
