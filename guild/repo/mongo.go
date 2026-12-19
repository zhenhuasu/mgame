package repo

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/zhenhuasu/mgame/guild/model"
)

const (
	colGuilds        = "guilds"
	colInvites       = "guild_invites"
	colLegacyMembers = "guild_members"

	listLimit   = 100
	inviteLimit = 100
)

// guildDoc 公会聚合根：成员内嵌，单文档条件更新即可原子保证权限、容量与一角色一公会。
type guildDoc struct {
	GuildID      int64       `bson:"guild_id"`
	Name         string      `bson:"name"`
	LeaderRoleID int64       `bson:"leader_role_id"`
	Notice       string      `bson:"notice"`
	Level        int32       `bson:"level"`
	JoinMode     int32       `bson:"join_mode"`
	MemberCount  int32       `bson:"member_count"`
	Members      []memberDoc `bson:"members"`
	CreatedAt    time.Time   `bson:"created_at"`
	UpdatedAt    time.Time   `bson:"updated_at"`
}

// memberDoc 内嵌成员（公会归属由外层 guild_id 决定，成员内不再重复存储）
type memberDoc struct {
	RoleID    int64     `bson:"role_id"`
	RoleName  string    `bson:"role_name"`
	RoleLevel int32     `bson:"role_level"`
	Position  int32     `bson:"position"`
	JoinedAt  time.Time `bson:"joined_at"`
}

// legacyMemberDoc 迁移前独立集合的成员文档
type legacyMemberDoc struct {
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
	db      *mongo.Database
	guilds  *mongo.Collection
	invites *mongo.Collection
	legacy  *mongo.Collection
}

// NewMongo 创建公会仓储
func NewMongo(db *mongo.Database) GuildRepo {
	return &mongoRepo{
		db:      db,
		guilds:  db.Collection(colGuilds),
		invites: db.Collection(colInvites),
		legacy:  db.Collection(colLegacyMembers),
	}
}

func toGuild(d guildDoc) model.Guild {
	members := make([]model.GuildMember, 0, len(d.Members))
	for _, m := range d.Members {
		members = append(members, toMember(d.GuildID, m))
	}
	return model.Guild{
		ID: d.GuildID, Name: d.Name, LeaderRoleID: d.LeaderRoleID,
		Notice: d.Notice, Level: d.Level, JoinMode: d.JoinMode,
		MemberCount: d.MemberCount, CreatedAt: d.CreatedAt, Members: members,
	}
}

func toMember(guildID int64, d memberDoc) model.GuildMember {
	return model.GuildMember{
		GuildID: guildID, RoleID: d.RoleID, RoleName: d.RoleName,
		RoleLevel: d.RoleLevel, Position: d.Position, JoinedAt: d.JoinedAt,
	}
}

func toMemberDoc(m model.GuildMember) memberDoc {
	return memberDoc{
		RoleID: m.RoleID, RoleName: m.RoleName,
		RoleLevel: m.RoleLevel, Position: m.Position, JoinedAt: m.JoinedAt,
	}
}

func toLegacyMember(d legacyMemberDoc) model.GuildMember {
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

// findMember 在已加载成员的公会中按 role_id 查找成员
func findMember(g *model.Guild, roleID int64) (model.GuildMember, bool) {
	if g == nil {
		return model.GuildMember{}, false
	}
	for _, m := range g.Members {
		if m.RoleID == roleID {
			return m, true
		}
	}
	return model.GuildMember{}, false
}

// duplicateKeyFields 展开唯一索引冲突的 keyValue 字段路径，用于区分重名与重复入会
func duplicateKeyFields(raw bson.Raw) map[string]bool {
	out := make(map[string]bool)
	var walk func(prefix string, doc bson.Raw)
	walk = func(prefix string, doc bson.Raw) {
		elems, err := doc.Elements()
		if err != nil {
			return
		}
		for _, elem := range elems {
			key := elem.Key()
			full := key
			if prefix != "" {
				full = prefix + "." + key
			}
			out[full] = true
			if sub, ok := elem.Value().DocumentOK(); ok {
				walk(full, sub)
			}
		}
	}
	walk("", raw)
	return out
}
