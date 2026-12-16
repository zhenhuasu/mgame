package model

// City 是角色在大地图上的主城记录。
// 同一个 world 内 role_id 唯一，同时一个 tile 只能有一座城市。
type City struct {
	WorldID       int64  `bson:"world_id" json:"world_id"`
	RoleID        int64  `bson:"role_id" json:"role_id"`
	TileID        int64  `bson:"tile_id" json:"tile_id"`
	X             int32  `bson:"x" json:"x"`
	Z             int32  `bson:"z" json:"z"`
	MapVersion    int32  `bson:"map_version" json:"map_version"`
	ConfigVersion int32  `bson:"config_version" json:"config_version"`
	Name          string `bson:"name" json:"name"`
	Level         int32  `bson:"level" json:"level"`
	GuildID       int64  `bson:"guild_id" json:"guild_id"`
	CreatedAtMS   int64  `bson:"created_at_ms" json:"created_at_ms"`
	UpdatedAtMS   int64  `bson:"updated_at_ms" json:"updated_at_ms"`
}
