package model

import "time"

// BattleState 与 proto BattleState 数值保持一致。
type BattleState uint8

const (
	BattleNone      BattleState = 0
	BattleRunning   BattleState = 1
	BattleFinished  BattleState = 2
	BattleCancelled BattleState = 3
)

// BattleSide 表示战斗阵营。
type BattleSide uint8

const (
	SideAttacker BattleSide = 1
	SideDefender BattleSide = 2
)

// BattleStatus 是单位身上的持续状态。
type BattleStatus struct {
	Kind      int32 `bson:"kind" json:"kind"`
	Value     int64 `bson:"value" json:"value"`
	UntilTick int32 `bson:"until_tick" json:"until_tick"`
	SourceID  int64 `bson:"source_id" json:"source_id"`
}

// BattleUnit 是战斗中的一个部队栈。HP 为整栈当前总生命。
type BattleUnit struct {
	BattleUnitID   int64           `bson:"battle_unit_id" json:"battle_unit_id"`
	RoleID         int64           `bson:"role_id" json:"role_id"`
	Side           BattleSide      `bson:"side" json:"side"`
	UnitID         int64           `bson:"unit_id" json:"unit_id"`
	Count          int64           `bson:"count" json:"count"`
	HP             int64           `bson:"hp" json:"hp"`
	MaxHP          int64           `bson:"max_hp" json:"max_hp"`
	Morale         int32           `bson:"morale" json:"morale"`
	Energy         int64           `bson:"energy" json:"energy"`
	Row            int32           `bson:"row" json:"row"`
	Col            int32           `bson:"col" json:"col"`
	Retreating     bool            `bson:"retreating,omitempty" json:"retreating,omitempty"`
	RetreatAtTick  int32           `bson:"retreat_at_tick,omitempty" json:"retreat_at_tick,omitempty"`
	NextAttackTick int32           `bson:"next_attack_tick" json:"next_attack_tick"`
	Cooldowns      map[int64]int32 `bson:"cooldowns,omitempty" json:"cooldowns,omitempty"`
	Statuses       []BattleStatus  `bson:"statuses,omitempty" json:"statuses,omitempty"`
}

// BattleCastResult 是本 tick 指令的受理/失败结果。
type BattleCastResult struct {
	ServerTick int32  `bson:"server_tick" json:"server_tick"`
	RoleID     int64  `bson:"role_id" json:"role_id"`
	CasterID   int64  `bson:"caster_id" json:"caster_id"`
	SkillID    int64  `bson:"skill_id" json:"skill_id"`
	TargetID   int64  `bson:"target_id" json:"target_id"`
	ClientSeq  int64  `bson:"client_seq" json:"client_seq"`
	Code       int32  `bson:"code" json:"code"`
	Reason     string `bson:"reason,omitempty" json:"reason,omitempty"`
}

// BattleEvent 是快照中的一条战斗事件。
type BattleEvent struct {
	ServerTick int32  `bson:"server_tick" json:"server_tick"`
	Kind       int32  `bson:"kind" json:"kind"`
	CasterID   int64  `bson:"caster_id" json:"caster_id"`
	TargetID   int64  `bson:"target_id" json:"target_id"`
	SkillID    int64  `bson:"skill_id" json:"skill_id"`
	Value      int64  `bson:"value" json:"value"`
	Reason     string `bson:"reason,omitempty" json:"reason,omitempty"`
}

// BattleParticipant 是战斗中的参战角色；一场战斗可有多个攻守角色，
// 指令权限、结算与奖励都按参与者维度计算。
type BattleParticipant struct {
	RoleID        int64      `bson:"role_id" json:"role_id"`
	GuildID       int64      `bson:"guild_id,omitempty" json:"guild_id,omitempty"`
	Side          BattleSide `bson:"side" json:"side"`
	LockID        string     `bson:"lock_id,omitempty" json:"lock_id,omitempty"`
	ClientSeq     int64      `bson:"client_seq,omitempty" json:"client_seq,omitempty"`
	SourceMarchID int64      `bson:"source_march_id,omitempty" json:"source_march_id,omitempty"`
	OriginTileID  int64      `bson:"origin_tile_id,omitempty" json:"origin_tile_id,omitempty"`
	NPC           bool       `bson:"npc,omitempty" json:"npc,omitempty"`
	Contribution  int64      `bson:"contribution,omitempty" json:"contribution,omitempty"`
	Kills         int64      `bson:"kills,omitempty" json:"kills,omitempty"`
}

// Battle 是一场实时战斗。
type Battle struct {
	BattleID           int64               `bson:"battle_id" json:"battle_id"`
	WorldID            int64               `bson:"world_id" json:"world_id"`
	TileID             int64               `bson:"tile_id" json:"tile_id"`
	MapVersion         int32               `bson:"map_version" json:"map_version"`
	ConfigVersion      int32               `bson:"config_version" json:"config_version"`
	State              BattleState         `bson:"state" json:"state"`
	Seed               int64               `bson:"seed" json:"seed"`
	ServerTick         int32               `bson:"server_tick" json:"server_tick"`
	StartAtMS          int64               `bson:"start_at_ms" json:"start_at_ms"`
	NextTickAtMS       int64               `bson:"next_tick_at_ms" json:"next_tick_at_ms"`
	MaxEndAtMS         int64               `bson:"max_end_at_ms" json:"max_end_at_ms"`
	AttackerRoleID     int64               `bson:"attacker_role_id" json:"attacker_role_id"`
	AttackerGuildID    int64               `bson:"attacker_guild_id" json:"attacker_guild_id"`
	DefenderRoleID     int64               `bson:"defender_role_id" json:"defender_role_id"`
	DefenderGuildID    int64               `bson:"defender_guild_id" json:"defender_guild_id"`
	NextUnitID         int64               `bson:"next_unit_id" json:"next_unit_id"`
	Participants       []BattleParticipant `bson:"participants,omitempty" json:"participants,omitempty"`
	AttackerMarchID    int64               `bson:"attacker_march_id,omitempty" json:"attacker_march_id,omitempty"`
	Attacker           []BattleUnit        `bson:"attacker" json:"attacker"`
	Defender           []BattleUnit        `bson:"defender" json:"defender"`
	Events             []BattleEvent       `bson:"events,omitempty" json:"events,omitempty"`
	CastResults        []BattleCastResult  `bson:"cast_results,omitempty" json:"cast_results,omitempty"`
	CommandSeen        map[string]int32    `bson:"command_seen,omitempty" json:"command_seen,omitempty"`
	Winner             int32               `bson:"winner" json:"winner"`
	LastCheckpointTick int32               `bson:"last_checkpoint_tick,omitempty" json:"last_checkpoint_tick,omitempty"`
	LastCheckpointMS   int64               `bson:"last_checkpoint_ms,omitempty" json:"last_checkpoint_ms,omitempty"`
	Version            uint32              `bson:"version" json:"version"`
}

// BattleCommand 是持久化的战斗指令日志，用于幂等、回放与客服核查。
type BattleCommand struct {
	BattleID    int64     `bson:"battle_id" json:"battle_id"`
	ServerTick  int32     `bson:"server_tick" json:"server_tick"`
	RoleID      int64     `bson:"role_id" json:"role_id"`
	CasterID    int64     `bson:"caster_id" json:"caster_id"`
	SkillID     int64     `bson:"skill_id" json:"skill_id"`
	TargetID    int64     `bson:"target_id" json:"target_id"`
	ClientSeq   int64     `bson:"client_seq" json:"client_seq"`
	ClientTick  int32     `bson:"client_tick" json:"client_tick"`
	Action      int32     `bson:"action" json:"action"`
	Code        int32     `bson:"code" json:"code"`
	Reason      string    `bson:"reason,omitempty" json:"reason,omitempty"`
	CreatedAtMS int64     `bson:"created_at_ms" json:"created_at_ms"`
	ExpireAt    time.Time `bson:"expire_at,omitempty" json:"expire_at,omitempty"`
}

// BattleReplayFrame 是回放关键帧；完整回放由关键帧 + 指令日志重建。
type BattleReplayFrame struct {
	BattleID    int64     `bson:"battle_id" json:"battle_id"`
	Tick        int32     `bson:"tick" json:"tick"`
	Snapshot    []byte    `bson:"snapshot" json:"snapshot"`
	CreatedAtMS int64     `bson:"created_at_ms" json:"created_at_ms"`
	ExpireAt    time.Time `bson:"expire_at,omitempty" json:"expire_at,omitempty"`
}

// WorldMeta 记录静态地图/配置版本，启动时用于 fail-fast 校验。
type WorldMeta struct {
	WorldID            int64  `bson:"_id" json:"world_id"`
	MapVersion         int32  `bson:"map_version" json:"map_version"`
	WorldConfigVersion int32  `bson:"world_config_version" json:"world_config_version"`
	TerrainHash        string `bson:"terrain_hash" json:"terrain_hash"`
	ObjectHash         string `bson:"object_hash" json:"object_hash"`
	UpdatedAtMS        int64  `bson:"updated_at_ms" json:"updated_at_ms"`
}

// BattleResult 是战斗结束后的结算摘要。
type BattleResult struct {
	BattleID          int64
	TileID            int64
	Winner            int32
	WinnerRoleID      int64
	AttackerRoleID    int64
	DefenderRoleID    int64
	AttackerSurvivors []UnitStack
	AttackerLosses    []UnitStack
	DefenderSurvivors []UnitStack
	DefenderLosses    []UnitStack
	AttackerKills     int64
	DefenderKills     int64
	Report            string
	Participants      []BattleParticipantResult
}

// BattleParticipantResult 是单个参战角色的结算结果。
type BattleParticipantResult struct {
	RoleID        int64
	Side          BattleSide
	NPC           bool
	Survivors     []UnitStack
	Losses        []UnitStack
	Kills         int64
	Contribution  int64
	OriginTileID  int64
	SourceMarchID int64
	LockID        string
}
