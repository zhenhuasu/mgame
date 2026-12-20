package service

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/world/model"
)

// intentCreateInput 是创建行军时交给 Intent 校验的只读上下文。
type intentCreateInput struct {
	RoleID       int64
	GuildID      int64
	City         *model.City
	TargetTileID int64
	Tile         *model.Tile
	Now          int64
}

// marchIntentHandler 把不同 March Intent 的到达/计时/取消/战后行为拆开，
// 避免到达逻辑继续按 Purpose 写死 switch。
type marchIntentHandler interface {
	ValidateCreate(m *Manager, in *intentCreateInput) error
	OnArrive(ctx context.Context, m *Manager, march *model.March, tile *model.Tile, now int64)
	OnTimer(ctx context.Context, m *Manager, march *model.March, now int64)
	OnCancel(ctx context.Context, m *Manager, march *model.March, now int64)
	OnBattleEnd(ctx context.Context, m *Manager, march *model.March, tile *model.Tile, winner int32, survivors map[int64][]model.UnitStack, now int64)
}

// noopIntent 提供不关心的事件默认实现。
type noopIntent struct{}

func (noopIntent) ValidateCreate(*Manager, *intentCreateInput) error                    { return nil }
func (noopIntent) OnArrive(context.Context, *Manager, *model.March, *model.Tile, int64) {}
func (noopIntent) OnTimer(context.Context, *Manager, *model.March, int64)               {}
func (noopIntent) OnCancel(context.Context, *Manager, *model.March, int64)              {}
func (noopIntent) OnBattleEnd(context.Context, *Manager, *model.March, *model.Tile, int32, map[int64][]model.UnitStack, int64) {
}

var intentHandlers = map[model.MarchIntent]marchIntentHandler{
	model.MarchIntentAttack:   combatIntent{intent: model.MarchIntentAttack},
	model.MarchIntentOccupy:   combatIntent{intent: model.MarchIntentOccupy},
	model.MarchIntentCollect:  collectIntent{},
	model.MarchIntentHunt:     huntIntent{},
	model.MarchIntentGarrison: garrisonIntent{},
	model.MarchIntentWithdraw: withdrawIntent{},
	model.MarchIntentReturn:   noopIntent{},
}

func (m *Manager) intentHandler(intent model.MarchIntent) marchIntentHandler {
	if h, ok := intentHandlers[intent]; ok {
		return h
	}
	return combatIntent{intent: model.MarchIntentAttack}
}

func marchIntentOf(march *model.March) model.MarchIntent {
	if march == nil {
		return model.MarchIntentUnspecified
	}
	if march.Intent != model.MarchIntentUnspecified {
		return march.Intent
	}
	return model.IntentFromPurpose(march.Purpose)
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
	if tile == nil {
		return false
	}
	return tile.OwnerRoleID == roleID || (guildID != 0 && tile.OwnerGuildID == guildID)
}

func validateOwnedTarget(tile *model.Tile, roleID, guildID int64) error {
	if tile == nil {
		return fmt.Errorf("target tile has no object")
	}
	if !sameTileOwner(tile, roleID, guildID) {
		return fmt.Errorf("target not owned")
	}
	return nil
}
