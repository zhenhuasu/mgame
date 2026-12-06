package repo

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/guild/model"
)

// Create 插入公会并加入会长；重名映射 ErrGuildNameExists；成员写入失败回滚公会
func (r *mongoRepo) Create(ctx context.Context, g *model.Guild, leaderName string, leaderLevel int32, maxMembers int) error {
	now := time.Now()
	err := dbmongo.Insert(ctx, r.guilds, guildDoc{
		GuildID:      g.ID,
		Name:         g.Name,
		LeaderRoleID: g.LeaderRoleID,
		Level:        g.Level,
		JoinMode:     g.JoinMode,
		MemberCount:  0,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
	if err != nil {
		if dbmongo.IsDuplicate(err) {
			n, cerr := dbmongo.Count(ctx, r.guilds, bson.M{"name": g.Name})
			if cerr == nil && n > 0 {
				return ErrGuildNameExists
			}
		}
		return err
	}
	if err := r.AddMember(ctx, g.ID, g.LeaderRoleID, leaderName, leaderLevel, model.PositionLeader, maxMembers); err != nil {
		_, _ = dbmongo.DeleteOne(ctx, r.guilds, bson.M{"guild_id": g.ID})
		return err
	}
	return nil
}

// Get 按 guild_id 读取
func (r *mongoRepo) Get(ctx context.Context, guildID int64) (*model.Guild, bool, error) {
	doc, ok, err := dbmongo.Get[guildDoc](ctx, r.guilds, bson.M{"guild_id": guildID})
	if err != nil || !ok {
		return nil, ok, err
	}
	g := toGuild(doc)
	return &g, true, nil
}

// List 公会列表
func (r *mongoRepo) List(ctx context.Context, limit int64) ([]model.Guild, error) {
	if limit <= 0 {
		limit = listLimit
	}
	docs, err := dbmongo.Find[guildDoc](ctx, r.guilds, bson.M{},
		options.Find().SetSort(bson.D{{Key: "guild_id", Value: 1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := make([]model.Guild, 0, len(docs))
	for _, d := range docs {
		out = append(out, toGuild(d))
	}
	return out, nil
}

// SetNotice 修改公告
func (r *mongoRepo) SetNotice(ctx context.Context, guildID int64, notice string) error {
	return r.setGuild(ctx, guildID, bson.M{"notice": notice})
}

// SetJoinMode 修改加入方式
func (r *mongoRepo) SetJoinMode(ctx context.Context, guildID int64, mode int32) error {
	return r.setGuild(ctx, guildID, bson.M{"join_mode": mode})
}

// SetLeader 修改会长
func (r *mongoRepo) SetLeader(ctx context.Context, guildID int64, roleID int64) error {
	return r.setGuild(ctx, guildID, bson.M{"leader_role_id": roleID})
}

func (r *mongoRepo) setGuild(ctx context.Context, guildID int64, set bson.M) error {
	set["updated_at"] = time.Now()
	res, err := dbmongo.UpdateOne(ctx, r.guilds, bson.M{"guild_id": guildID}, bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrGuildNotFound
	}
	return nil
}

// Delete 删除公会文档
func (r *mongoRepo) Delete(ctx context.Context, guildID int64) error {
	_, err := dbmongo.DeleteOne(ctx, r.guilds, bson.M{"guild_id": guildID})
	return err
}
