package model

// Structure 表示地块上的建筑/据点类型，数值与 proto WorldStructure 保持一致。
type Structure uint8

const (
	StructureNone        Structure = 0
	StructureMainCity    Structure = 1
	StructureFort        Structure = 2
	StructureResource    Structure = 3
	StructureNeutralCity Structure = 4
)

// GarrisonEntry 是一次驻防/增援写入的独立账本项；增援和撤退必须按来源 entry
// 精确处理，不能覆盖其他角色或 NPC 的驻军。
type GarrisonEntry struct {
	RoleID        int64       `bson:"role_id,omitempty" json:"role_id,omitempty"`
	GuildID       int64       `bson:"guild_id,omitempty" json:"guild_id,omitempty"`
	SourceMarchID int64       `bson:"source_march_id,omitempty" json:"source_march_id,omitempty"`
	LockID        string      `bson:"lock_id,omitempty" json:"lock_id,omitempty"`
	NPC           bool        `bson:"npc,omitempty" json:"npc,omitempty"`
	Units         []UnitStack `bson:"units,omitempty" json:"units,omitempty"`
	JoinedAtMS    int64       `bson:"joined_at_ms,omitempty" json:"joined_at_ms,omitempty"`
	Contribution  int64       `bson:"contribution,omitempty" json:"contribution,omitempty"`
}

// Tile 是动态地块状态。静态地形由 mapgen 生成，不落库；
// 只有本结构中的非默认状态才会写入 Mongo/Redis。
type Tile struct {
	WorldID        int64  `bson:"world_id" json:"world_id"`
	TileID         int64  `bson:"tile_id" json:"tile_id"`
	X              int32  `bson:"x" json:"x"`
	Z              int32  `bson:"z" json:"z"`
	ChunkID        int64  `bson:"chunk_id" json:"chunk_id"`
	MapVersion     int32  `bson:"map_version" json:"map_version"`
	ConfigVersion  int32  `bson:"config_version" json:"config_version"`
	OwnerRoleID    int64  `bson:"owner_role_id" json:"owner_role_id"`
	OwnerGuildID   int64  `bson:"owner_guild_id" json:"owner_guild_id"`
	Structure      uint8  `bson:"structure" json:"structure"`
	Level          uint8  `bson:"level" json:"level"`
	OccupyRoleID   int64  `bson:"occupy_role_id" json:"occupy_role_id"`
	ProtectUntilMS int64  `bson:"protect_until_ms" json:"protect_until_ms"`
	BattleID       int64  `bson:"battle_id" json:"battle_id"`
	StateFlags     uint32 `bson:"state_flags" json:"state_flags"`
	Version        uint32 `bson:"version" json:"version"`
	UpdatedAtMS    int64  `bson:"updated_at_ms" json:"updated_at_ms"`

	TargetType         TargetType      `bson:"target_type,omitempty" json:"target_type,omitempty"`
	MonsterRespawnAtMS int64           `bson:"monster_respawn_at_ms,omitempty" json:"monster_respawn_at_ms,omitempty"`
	ObjectID           int64           `bson:"object_id,omitempty" json:"object_id,omitempty"`
	Name               string          `bson:"name,omitempty" json:"name,omitempty"`
	ResourceCurrencyID int64           `bson:"resource_currency_id,omitempty" json:"resource_currency_id,omitempty"`
	ResourceStock      int64           `bson:"resource_stock,omitempty" json:"resource_stock,omitempty"`
	ResourceStockMax   int64           `bson:"resource_stock_max,omitempty" json:"resource_stock_max,omitempty"`
	ResourceStockAtMS  int64           `bson:"resource_stock_at_ms,omitempty" json:"resource_stock_at_ms,omitempty"`
	ResourceRegenPerHr int64           `bson:"resource_regen_per_hour,omitempty" json:"resource_regen_per_hour,omitempty"`
	GarrisonRoleID     int64           `bson:"garrison_role_id,omitempty" json:"garrison_role_id,omitempty"`
	GarrisonGuildID    int64           `bson:"garrison_guild_id,omitempty" json:"garrison_guild_id,omitempty"`
	Garrison           []UnitStack     `bson:"garrison,omitempty" json:"garrison,omitempty"`
	Garrisons          []GarrisonEntry `bson:"garrisons,omitempty" json:"garrisons,omitempty"`
}

// NormalizeGarrison 把旧数据中的扁平 Garrison 迁移为账本项，并同步兼容摘要字段。
func (t *Tile) NormalizeGarrison() {
	if len(t.Garrisons) == 0 && len(t.Garrison) > 0 {
		npc := t.GarrisonRoleID == 0 && t.GarrisonGuildID == 0
		t.Garrisons = []GarrisonEntry{{
			RoleID:  t.GarrisonRoleID,
			GuildID: t.GarrisonGuildID,
			NPC:     npc,
			Units:   CloneUnits(t.Garrison),
		}}
	}
	for i := range t.Garrisons {
		t.Garrisons[i].Units = CloneUnits(t.Garrisons[i].Units)
	}
	t.SyncLegacyGarrison()
}

// SyncLegacyGarrison 重新计算旧协议字段，保证新旧客户端看到一致的驻军。
func (t *Tile) SyncLegacyGarrison() {
	t.Garrison = nil
	t.GarrisonRoleID = 0
	t.GarrisonGuildID = 0
	for _, g := range t.Garrisons {
		if !g.NPC && t.GarrisonRoleID == 0 {
			t.GarrisonRoleID = g.RoleID
			t.GarrisonGuildID = g.GuildID
		}
		t.Garrison = MergeUnitStacks(t.Garrison, g.Units)
	}
}

// MergeUnitStacks 合并相同兵种的部队栈，保持首次出现的顺序。
func MergeUnitStacks(dst []UnitStack, add []UnitStack) []UnitStack {
	for _, u := range add {
		found := false
		for i := range dst {
			if dst[i].UnitID == u.UnitID {
				dst[i].Count += u.Count
				dst[i].HP += u.HP
				found = true
				break
			}
		}
		if !found {
			dst = append(dst, u)
		}
	}
	return dst
}
