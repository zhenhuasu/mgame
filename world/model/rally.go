package model

// RallyState 与 proto RallyState 数值保持一致。
type RallyState uint8

const (
	RallyStateUnspecified RallyState = 0
	RallyRecruiting       RallyState = 1
	RallyLaunched         RallyState = 2
	RallyCancelled        RallyState = 3
	RallyExpired          RallyState = 4
)

// RallyMember 是集结成员；成员仅逻辑加入队长 March，不要求先派兵到集结点。
type RallyMember struct {
	RoleID       int64       `bson:"role_id" json:"role_id"`
	GuildID      int64       `bson:"guild_id,omitempty" json:"guild_id,omitempty"`
	OriginTileID int64       `bson:"origin_tile_id,omitempty" json:"origin_tile_id,omitempty"`
	LockID       string      `bson:"lock_id,omitempty" json:"lock_id,omitempty"`
	ClientSeq    int64       `bson:"client_seq,omitempty" json:"client_seq,omitempty"`
	Units        []UnitStack `bson:"units,omitempty" json:"units,omitempty"`
	JoinedAtMS   int64       `bson:"joined_at_ms,omitempty" json:"joined_at_ms,omitempty"`
	Contribution int64       `bson:"contribution,omitempty" json:"contribution,omitempty"`
}

// Rally 是独立持久化的集结聚合；发起后生成队长 March，成员各自返程。
type Rally struct {
	RallyID       int64         `bson:"rally_id" json:"rally_id"`
	WorldID       int64         `bson:"world_id" json:"world_id"`
	LeaderRoleID  int64         `bson:"leader_role_id" json:"leader_role_id"`
	LeaderGuildID int64         `bson:"leader_guild_id,omitempty" json:"leader_guild_id,omitempty"`
	TargetTileID  int64         `bson:"target_tile_id" json:"target_tile_id"`
	Intent        MarchIntent   `bson:"intent" json:"intent"`
	State         RallyState    `bson:"state" json:"state"`
	Members       []RallyMember `bson:"members,omitempty" json:"members,omitempty"`
	CreatedAtMS   int64         `bson:"created_at_ms" json:"created_at_ms"`
	ExpireAtMS    int64         `bson:"expire_at_ms" json:"expire_at_ms"`
	MarchID       int64         `bson:"march_id,omitempty" json:"march_id,omitempty"`
	Version       uint32        `bson:"version" json:"version"`
}

// Normalize 兼容旧数据并深拷贝成员部队。
func (r *Rally) Normalize() {
	if r.Intent == MarchIntentUnspecified {
		r.Intent = MarchIntentAttack
	}
	for i := range r.Members {
		r.Members[i].Units = CloneUnits(r.Members[i].Units)
	}
}

// Clone 返回集结副本，避免跨 goroutine 修改共享切片。
func (r *Rally) Clone() *Rally {
	if r == nil {
		return nil
	}
	c := *r
	c.Members = make([]RallyMember, len(r.Members))
	for i := range r.Members {
		c.Members[i] = r.Members[i]
		c.Members[i].Units = CloneUnits(r.Members[i].Units)
	}
	return &c
}

// MemberIndex 返回指定角色在集结中的下标。
func (r *Rally) MemberIndex(roleID int64) int {
	for i := range r.Members {
		if r.Members[i].RoleID == roleID {
			return i
		}
	}
	return -1
}
