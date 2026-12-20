package service

import (
	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/world/service/internal/march"
)

func (m *Manager) intentHandler(intent model.MarchIntent) march.IntentHandler {
	return march.HandlerFor(intent)
}

func marchIntentOf(ms *model.March) model.MarchIntent {
	return march.IntentOf(ms)
}

func (m *Manager) targetSnapshot(march *model.March, tile *model.Tile, now int64) model.TargetSnapshot {
	snap := model.TargetSnapshot{TileID: march.ToTileID, CapturedAtMS: now}
	if tile == nil {
		return snap
	}
	m.ensureTileGarrison(tile)
	snap.TargetType = tile.TargetType
	if snap.TargetType == model.TargetUnspecified {
		snap.TargetType = m.deriveTargetType(tile)
	}
	snap.ObjectID = tile.ObjectID
	snap.OwnerRoleID = tile.OwnerRoleID
	snap.OwnerGuildID = tile.OwnerGuildID
	snap.Level = int32(tile.Level)
	snap.TileVersion = tile.Version
	return snap
}

// targetMatches 按目标身份/归属判断快照是否变化；驻军或资源数量变化不算目标变化。
func (m *Manager) targetMatches(snap model.TargetSnapshot, tile *model.Tile) bool {
	if tile == nil {
		return false
	}
	m.ensureTileGarrison(tile)
	typ := tile.TargetType
	if typ == model.TargetUnspecified {
		typ = m.deriveTargetType(tile)
	}
	if snap.TargetType != model.TargetUnspecified && snap.TargetType != typ {
		return false
	}
	if snap.ObjectID != 0 && tile.ObjectID != 0 && snap.ObjectID != tile.ObjectID {
		return false
	}
	if snap.Level != 0 && int32(tile.Level) != snap.Level {
		return false
	}
	switch snap.TargetType {
	case model.TargetResource:
		return model.Structure(tile.Structure) == model.StructureResource
	case model.TargetPlayerCity:
		return model.Structure(tile.Structure) == model.StructureMainCity &&
			tile.OwnerRoleID == snap.OwnerRoleID
	case model.TargetGuildStructure:
		return model.Structure(tile.Structure) == model.StructureFort &&
			tile.OwnerRoleID == snap.OwnerRoleID && tile.OwnerGuildID == snap.OwnerGuildID
	case model.TargetNeutralCity:
		return model.Structure(tile.Structure) == model.StructureNeutralCity &&
			tile.OwnerRoleID == snap.OwnerRoleID && tile.OwnerGuildID == snap.OwnerGuildID
	case model.TargetMonster:
		return typ == model.TargetMonster
	default:
		return tile.OwnerRoleID == snap.OwnerRoleID && tile.OwnerGuildID == snap.OwnerGuildID
	}
}

func (m *Manager) ensureTileGarrison(tile *model.Tile) {
	if tile == nil {
		return
	}
	if len(tile.Garrisons) == 0 && len(tile.Garrison) > 0 {
		tile.NormalizeGarrison()
	}
}

func sameTileOwner(tile *model.Tile, roleID, guildID int64) bool {
	return march.SameTileOwner(tile, roleID, guildID)
}

func validateOwnedTarget(tile *model.Tile, roleID, guildID int64) error {
	return march.ValidateOwnedTarget(tile, roleID, guildID)
}
