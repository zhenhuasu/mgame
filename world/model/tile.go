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

	ObjectID           int64       `bson:"object_id,omitempty" json:"object_id,omitempty"`
	Name               string      `bson:"name,omitempty" json:"name,omitempty"`
	ResourceCurrencyID int64       `bson:"resource_currency_id,omitempty" json:"resource_currency_id,omitempty"`
	ResourceStock      int64       `bson:"resource_stock,omitempty" json:"resource_stock,omitempty"`
	ResourceStockMax   int64       `bson:"resource_stock_max,omitempty" json:"resource_stock_max,omitempty"`
	ResourceStockAtMS  int64       `bson:"resource_stock_at_ms,omitempty" json:"resource_stock_at_ms,omitempty"`
	ResourceRegenPerHr int64       `bson:"resource_regen_per_hour,omitempty" json:"resource_regen_per_hour,omitempty"`
	GarrisonRoleID     int64       `bson:"garrison_role_id,omitempty" json:"garrison_role_id,omitempty"`
	GarrisonGuildID    int64       `bson:"garrison_guild_id,omitempty" json:"garrison_guild_id,omitempty"`
	Garrison           []UnitStack `bson:"garrison,omitempty" json:"garrison,omitempty"`
}
