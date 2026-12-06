package repo

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/zhenhuasu/mgame/guild/model"
)

const (
	colGuilds  = "guilds"
	colMembers = "guild_members"
	colInvites = "guild_invites"

	listLimit = 100
)

type guildDoc struct {
	GuildID      int64     `bson:"guild_id"`
	Name         string    `bson:"name"`
	LeaderRoleID int64     `bson:"leader_role_id"`
	Notice       string    `bson:"notice"`
	Level        int32     `bson:"level"`
	JoinMode     int32     `bson:"join_mode"`
	MemberCount  int32     `bson:"member_count"`
	CreatedAt    time.Time `bson:"created_at"`
	UpdatedAt    time.Time `bson:"updated_at"`
}

type memberDoc struct {
	GuildID   int64     `bson:"guild_id"`
	RoleID    int64     `bson:"role_id"`
	RoleName  string    `bson:"role_name"`
	RoleLevel int32     `bson:"role_level"`
	Position  int32     `bson:"position"`
	JoinedAt  time.Time `bson:"joined_at"`
}

type inviteDoc struct {
	GuildID       int64     `bson:"guild_id"`
	RoleID        int64     `bson:"role_id"`
	InvitedBy     int64     `bson:"invited_by"`
	InvitedByName string    `bson:"invited_by_name"`
	CreatedAt     time.Time `bson:"created_at"`
}

// mongoRepo Mongo 实现
type mongoRepo struct {
	guilds  *mongo.Collection
	members *mongo.Collection
	invites *mongo.Collection
}

// NewMongo 创建公会仓储
func NewMongo(db *mongo.Database) GuildRepo {
	return &mongoRepo{
		guilds:  db.Collection(colGuilds),
		members: db.Collection(colMembers),
		invites: db.Collection(colInvites),
	}
}

func toGuild(d guildDoc) model.Guild {
	return model.Guild{
		ID: d.GuildID, Name: d.Name, LeaderRoleID: d.LeaderRoleID,
		Notice: d.Notice, Level: d.Level, JoinMode: d.JoinMode,
		MemberCount: d.MemberCount, CreatedAt: d.CreatedAt,
	}
}

func toMember(d memberDoc) model.GuildMember {
	return model.GuildMember{
		GuildID: d.GuildID, RoleID: d.RoleID, RoleName: d.RoleName,
		RoleLevel: d.RoleLevel, Position: d.Position, JoinedAt: d.JoinedAt,
	}
}

func toInvite(d inviteDoc) model.GuildInvite {
	return model.GuildInvite{
		GuildID: d.GuildID, RoleID: d.RoleID, InvitedBy: d.InvitedBy,
		InvitedByName: d.InvitedByName, CreatedAt: d.CreatedAt,
	}
}
