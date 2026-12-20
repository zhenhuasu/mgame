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
	MarchPurposeHunt      MarchPurpose = 7
)

// MarchIntent 与 proto MarchIntent 数值保持一致。
type MarchIntent uint8

const (
	MarchIntentUnspecified MarchIntent = 0
	MarchIntentOccupy      MarchIntent = 1
	MarchIntentAttack      MarchIntent = 2
	MarchIntentGarrison    MarchIntent = 3
	MarchIntentCollect     MarchIntent = 4
	MarchIntentWithdraw    MarchIntent = 5
	MarchIntentReturn      MarchIntent = 6
	MarchIntentHunt        MarchIntent = 7
)

// IntentFromPurpose 兼容旧数据：旧 March 只有 Purpose，没有 Intent。
func IntentFromPurpose(p MarchPurpose) MarchIntent {
	switch p {
	case MarchPurposeOccupy:
		return MarchIntentOccupy
	case MarchPurposeAttack:
		return MarchIntentAttack
	case MarchPurposeReinforce:
		return MarchIntentGarrison
	case MarchPurposeCollect:
		return MarchIntentCollect
	case MarchPurposeWithdraw:
		return MarchIntentWithdraw
	case MarchPurposeReturn:
		return MarchIntentReturn
	case MarchPurposeHunt:
		return MarchIntentHunt
	default:
		return MarchIntentUnspecified
	}
}

// PurposeFromIntent 生成旧客户端使用的兼容 Purpose。
func PurposeFromIntent(i MarchIntent) MarchPurpose {
	switch i {
	case MarchIntentOccupy:
		return MarchPurposeOccupy
	case MarchIntentAttack:
		return MarchPurposeAttack
	case MarchIntentGarrison:
		return MarchPurposeReinforce
	case MarchIntentCollect:
		return MarchPurposeCollect
	case MarchIntentWithdraw:
		return MarchPurposeWithdraw
	case MarchIntentReturn:
		return MarchPurposeReturn
	case MarchIntentHunt:
		return MarchPurposeHunt
	default:
		return MarchPurposeNone
	}
}

// TargetType 与 proto WorldTargetType 数值保持一致。
type TargetType uint8

const (
	TargetUnspecified    TargetType = 0
	TargetResource       TargetType = 1
	TargetPlayerCity     TargetType = 2
	TargetGuildStructure TargetType = 3
	TargetNeutralCity    TargetType = 4
	TargetMonster        TargetType = 5
)

// TargetSnapshot 是创建行军时锁定的目标身份；目标变化时用快照判定是否失效，
// 不能用地块版本号，因为驻军/资源数量变化不应导致行军中止。
type TargetSnapshot struct {
	TileID       int64      `bson:"tile_id" json:"tile_id"`
	TargetType   TargetType `bson:"target_type" json:"target_type"`
	ObjectID     int64      `bson:"object_id,omitempty" json:"object_id,omitempty"`
	OwnerRoleID  int64      `bson:"owner_role_id,omitempty" json:"owner_role_id,omitempty"`
	OwnerGuildID int64      `bson:"owner_guild_id,omitempty" json:"owner_guild_id,omitempty"`
	Level        int32      `bson:"level,omitempty" json:"level,omitempty"`
	TileVersion  uint32     `bson:"tile_version,omitempty" json:"tile_version,omitempty"`
	CapturedAtMS int64      `bson:"captured_at_ms,omitempty" json:"captured_at_ms,omitempty"`
}

// MarchMember 是一个参与行军的角色；集结时多个成员共享队长 March。
type MarchMember struct {
	RoleID       int64       `bson:"role_id" json:"role_id"`
	GuildID      int64       `bson:"guild_id,omitempty" json:"guild_id,omitempty"`
	LockID       string      `bson:"lock_id,omitempty" json:"lock_id,omitempty"`
	ClientSeq    int64       `bson:"client_seq,omitempty" json:"client_seq,omitempty"`
	OriginTileID int64       `bson:"origin_tile_id,omitempty" json:"origin_tile_id,omitempty"`
	Units        []UnitStack `bson:"units,omitempty" json:"units,omitempty"`
	JoinedAtMS   int64       `bson:"joined_at_ms,omitempty" json:"joined_at_ms,omitempty"`
	Contribution int64       `bson:"contribution,omitempty" json:"contribution,omitempty"`
}

// CloneUnits 深拷贝部队栈，避免结算时共享底层数组。
func CloneUnits(in []UnitStack) []UnitStack {
	if len(in) == 0 {
		return nil
	}
	out := make([]UnitStack, len(in))
	copy(out, in)
	return out
}

// March 是一次行军的完整世界态。路径按 x/z 交替存储，避免额外结构。
type March struct {
	MarchID        int64          `bson:"march_id" json:"march_id"`
	WorldID        int64          `bson:"world_id" json:"world_id"`
	RoleID         int64          `bson:"role_id" json:"role_id"`
	GuildID        int64          `bson:"guild_id" json:"guild_id"`
	FromTileID     int64          `bson:"from_tile_id" json:"from_tile_id"`
	ToTileID       int64          `bson:"to_tile_id" json:"to_tile_id"`
	Path           []int32        `bson:"path" json:"path"`
	PathVersion    int32          `bson:"path_version" json:"path_version"`
	MapVersion     int32          `bson:"map_version" json:"map_version"`
	ConfigVersion  int32          `bson:"config_version" json:"config_version"`
	Purpose        MarchPurpose   `bson:"purpose" json:"purpose"`
	Intent         MarchIntent    `bson:"intent,omitempty" json:"intent,omitempty"`
	Members        []MarchMember  `bson:"members,omitempty" json:"members,omitempty"`
	Target         TargetSnapshot `bson:"target,omitempty" json:"target,omitempty"`
	NextActionAtMS int64          `bson:"next_action_at_ms,omitempty" json:"next_action_at_ms,omitempty"`
	RallyID        int64          `bson:"rally_id,omitempty" json:"rally_id,omitempty"`
	Units          []UnitStack    `bson:"units" json:"units"`
	Speed          int32          `bson:"speed" json:"speed"`
	DepartAtMS     int64          `bson:"depart_at_ms" json:"depart_at_ms"`
	ArriveAtMS     int64          `bson:"arrive_at_ms" json:"arrive_at_ms"`
	CollectEndMS   int64          `bson:"collect_end_ms,omitempty" json:"collect_end_ms,omitempty"`
	ReturnPath     []int32        `bson:"return_path,omitempty" json:"return_path,omitempty"`
	ReturnStartMS  int64          `bson:"return_start_ms,omitempty" json:"return_start_ms,omitempty"`
	ReturnArriveMS int64          `bson:"return_arrive_ms,omitempty" json:"return_arrive_ms,omitempty"`
	State          MarchState     `bson:"state" json:"state"`
	BattleID       int64          `bson:"battle_id" json:"battle_id"`
	ClientSeq      int64          `bson:"client_seq" json:"client_seq"`
	ClientTick     int32          `bson:"client_tick,omitempty" json:"client_tick,omitempty"`
	Version        uint32         `bson:"version" json:"version"`
	Loot           []Loot         `bson:"loot,omitempty" json:"loot,omitempty"`
	CreatedAtMS    int64          `bson:"created_at_ms" json:"created_at_ms"`
	UpdatedAtMS    int64          `bson:"updated_at_ms" json:"updated_at_ms"`
}

// Loot 是待回传 game 的资源收益。
type Loot struct {
	CurrencyID int64 `bson:"currency_id" json:"currency_id"`
	Amount     int64 `bson:"amount" json:"amount"`
}
