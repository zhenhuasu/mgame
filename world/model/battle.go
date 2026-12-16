package model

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
	Retreating     bool            `bson:"retreating,omitempty" json:"retreating,omitempty"`
	NextAttackTick int32           `bson:"next_attack_tick" json:"next_attack_tick"`
	Cooldowns      map[int64]int32 `bson:"cooldowns,omitempty" json:"cooldowns,omitempty"`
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

// Battle 是一场实时战斗。
type Battle struct {
	BattleID        int64         `bson:"battle_id" json:"battle_id"`
	WorldID         int64         `bson:"world_id" json:"world_id"`
	TileID          int64         `bson:"tile_id" json:"tile_id"`
	State           BattleState   `bson:"state" json:"state"`
	Seed            int64         `bson:"seed" json:"seed"`
	ServerTick      int32         `bson:"server_tick" json:"server_tick"`
	StartAtMS       int64         `bson:"start_at_ms" json:"start_at_ms"`
	NextTickAtMS    int64         `bson:"next_tick_at_ms" json:"next_tick_at_ms"`
	MaxEndAtMS      int64         `bson:"max_end_at_ms" json:"max_end_at_ms"`
	AttackerRoleID  int64         `bson:"attacker_role_id" json:"attacker_role_id"`
	DefenderRoleID  int64         `bson:"defender_role_id" json:"defender_role_id"`
	DefenderGuildID int64         `bson:"defender_guild_id" json:"defender_guild_id"`
	Attacker        []BattleUnit  `bson:"attacker" json:"attacker"`
	Defender        []BattleUnit  `bson:"defender" json:"defender"`
	Events          []BattleEvent `bson:"events,omitempty" json:"events,omitempty"`
	Winner          int32         `bson:"winner" json:"winner"`
	Version         uint32        `bson:"version" json:"version"`
}

// BattleResult 是战斗结束后的结算摘要。
type BattleResult struct {
	Winner        int32
	Survivors     []UnitStack
	Losses        []UnitStack
	AttackerKills int64
	DefenderKills int64
	Report        string
}
