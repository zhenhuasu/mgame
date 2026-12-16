package model

// UnitStack 是行军/驻军中的一支部队。HP 为整支部队当前总生命。
type UnitStack struct {
	UnitID int64 `bson:"unit_id" json:"unit_id"`
	Count  int64 `bson:"count" json:"count"`
	HP     int64 `bson:"hp" json:"hp"`
	Morale int32 `bson:"morale" json:"morale"`
}

// MarchState 与 proto MarchState 数值保持一致。
type MarchState uint8

const (
	MarchCreated     MarchState = 0
	MarchMarching    MarchState = 1
	MarchArriving    MarchState = 2
	MarchFighting    MarchState = 3
	MarchCollecting  MarchState = 4
	MarchReinforcing MarchState = 5
	MarchReturning   MarchState = 6
	MarchDone        MarchState = 7
	MarchCancelled   MarchState = 8
)

// MarchPurpose 与 proto MarchPurpose 数值保持一致。
type MarchPurpose uint8

const (
	MarchPurposeNone      MarchPurpose = 0
	MarchPurposeOccupy    MarchPurpose = 1
	MarchPurposeAttack    MarchPurpose = 2
	MarchPurposeReinforce MarchPurpose = 3
	MarchPurposeCollect   MarchPurpose = 4
	MarchPurposeWithdraw  MarchPurpose = 5
	MarchPurposeReturn    MarchPurpose = 6
)

// March 是一次行军的完整世界态。路径按 x/z 交替存储，避免额外结构。
type March struct {
	MarchID        int64        `bson:"march_id" json:"march_id"`
	WorldID        int64        `bson:"world_id" json:"world_id"`
	RoleID         int64        `bson:"role_id" json:"role_id"`
	GuildID        int64        `bson:"guild_id" json:"guild_id"`
	FromTileID     int64        `bson:"from_tile_id" json:"from_tile_id"`
	ToTileID       int64        `bson:"to_tile_id" json:"to_tile_id"`
	Path           []int32      `bson:"path" json:"path"`
	PathVersion    int32        `bson:"path_version" json:"path_version"`
	MapVersion     int32        `bson:"map_version" json:"map_version"`
	ConfigVersion  int32        `bson:"config_version" json:"config_version"`
	Purpose        MarchPurpose `bson:"purpose" json:"purpose"`
	Units          []UnitStack  `bson:"units" json:"units"`
	Speed          int32        `bson:"speed" json:"speed"`
	DepartAtMS     int64        `bson:"depart_at_ms" json:"depart_at_ms"`
	ArriveAtMS     int64        `bson:"arrive_at_ms" json:"arrive_at_ms"`
	CollectEndMS   int64        `bson:"collect_end_ms,omitempty" json:"collect_end_ms,omitempty"`
	ReturnPath     []int32      `bson:"return_path,omitempty" json:"return_path,omitempty"`
	ReturnStartMS  int64        `bson:"return_start_ms,omitempty" json:"return_start_ms,omitempty"`
	ReturnArriveMS int64        `bson:"return_arrive_ms,omitempty" json:"return_arrive_ms,omitempty"`
	State          MarchState   `bson:"state" json:"state"`
	BattleID       int64        `bson:"battle_id" json:"battle_id"`
	ClientSeq      int64        `bson:"client_seq" json:"client_seq"`
	ClientTick     int32        `bson:"client_tick,omitempty" json:"client_tick,omitempty"`
	Version        uint32       `bson:"version" json:"version"`
	Loot           []Loot       `bson:"loot,omitempty" json:"loot,omitempty"`
	CreatedAtMS    int64        `bson:"created_at_ms" json:"created_at_ms"`
	UpdatedAtMS    int64        `bson:"updated_at_ms" json:"updated_at_ms"`
}

// Loot 是待回传 game 的资源收益。
type Loot struct {
	CurrencyID int64 `bson:"currency_id" json:"currency_id"`
	Amount     int64 `bson:"amount" json:"amount"`
}
