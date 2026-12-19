package repo

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/guild/model"
)

// Create 一次插入公会聚合（含会长成员），唯一键冲突直接映射业务错误。
func (r *mongoRepo) Create(ctx context.Context, g *model.Guild, leader model.GuildMember) error {
	now := g.CreatedAt
	if now.IsZero() {
		now = time.Now()
	}
	g.CreatedAt = now
	g.MemberCount = 1
	leader.GuildID = g.ID
	leader.Position = model.PositionLeader
	if leader.JoinedAt.IsZero() {
		leader.JoinedAt = now
	}
	doc := guildDoc{
		GuildID:      g.ID,
		Name:         g.Name,
		LeaderRoleID: g.LeaderRoleID,
		Notice:       g.Notice,
		Level:        g.Level,
		JoinMode:     g.JoinMode,
		MemberCount:  1,
		Members:      []memberDoc{toMemberDoc(leader)},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := dbmongo.Insert(ctx, r.guilds, doc); err != nil {
		if dbmongo.IsDuplicate(err) {
			if raw, ok := dbmongo.DuplicateKeyValue(err); ok {
				fields := duplicateKeyFields(raw)
				if fields["name"] || fields["guilds.name"] {
					return ErrGuildNameExists
				}
				if fields["members.role_id"] || fields["role_id"] {
					return ErrAlreadyInGuild
				}
			}
		}
		return err
	}
	g.Members = []model.GuildMember{leader}
	return nil
}

// Get 按 guild_id 读取公会及内嵌成员
func (r *mongoRepo) Get(ctx context.Context, guildID int64) (*model.Guild, bool, error) {
	doc, ok, err := dbmongo.Get[guildDoc](ctx, r.guilds, bson.M{"guild_id": guildID})
	if err != nil || !ok {
		return nil, ok, err
	}
	g := toGuild(doc)
	return &g, true, nil
}

// GetByRole 按 role_id 定位所在公会（唯一多键索引 members.role_id）
func (r *mongoRepo) GetByRole(ctx context.Context, roleID int64) (*model.Guild, bool, error) {
	var doc guildDoc
	err := r.guilds.FindOne(ctx, bson.M{"members.role_id": roleID}).Decode(&doc)
	if err == nil {
		g := toGuild(doc)
		return &g, true, nil
	}
	if err == mongodrv.ErrNoDocuments {
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("mongo %s: find by role: %w", colGuilds, err)
}

// List 公会摘要列表：投影排除 members，避免传输成员数组
func (r *mongoRepo) List(ctx context.Context, limit int64) ([]model.Guild, error) {
	if limit <= 0 {
		limit = listLimit
	}
	docs, err := dbmongo.Find[guildDoc](ctx, r.guilds, bson.M{},
		options.Find().
			SetSort(bson.D{{Key: "guild_id", Value: 1}}).
			SetLimit(limit).
			SetProjection(bson.M{"members": 0}))
	if err != nil {
		return nil, err
	}
	out := make([]model.Guild, 0, len(docs))
	for _, d := range docs {
		out = append(out, toGuild(d))
	}
	return out, nil
}

// ListGuildsByIDs 批量读取公会摘要（邀请列表一次取全，消除 N+1）
func (r *mongoRepo) ListGuildsByIDs(ctx context.Context, ids []int64) ([]model.Guild, error) {
	if len(ids) == 0 {
		return []model.Guild{}, nil
	}
	docs, err := dbmongo.Find[guildDoc](ctx, r.guilds,
		bson.M{"guild_id": bson.M{"$in": ids}},
		options.Find().
			SetSort(bson.D{{Key: "guild_id", Value: 1}}).
			SetProjection(bson.M{"members": 0}))
	if err != nil {
		return nil, err
	}
	out := make([]model.Guild, 0, len(docs))
	for _, d := range docs {
		out = append(out, toGuild(d))
	}
	return out, nil
}

// SetNotice 条件更新公告：操作者须为会长/副会长
func (r *mongoRepo) SetNotice(ctx context.Context, guildID, actorRoleID int64, notice string) error {
	res, err := dbmongo.UpdateOne(ctx, r.guilds,
		guildActorFilter(guildID, actorRoleID, model.PositionLeader, model.PositionVice),
		bson.M{"$set": bson.M{"notice": notice, "updated_at": time.Now()}})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return r.diagnoseActor(ctx, guildID, actorRoleID)
	}
	return nil
}

// SetJoinMode 条件更新加入方式：仅会长
func (r *mongoRepo) SetJoinMode(ctx context.Context, guildID, actorRoleID int64, mode int32) error {
	res, err := dbmongo.UpdateOne(ctx, r.guilds,
		guildActorFilter(guildID, actorRoleID, model.PositionLeader),
		bson.M{"$set": bson.M{"join_mode": mode, "updated_at": time.Now()}})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return r.diagnoseActor(ctx, guildID, actorRoleID)
	}
	return nil
}

// guildActorFilter 构造“公会存在且操作者职位满足”的原子更新过滤条件
func guildActorFilter(guildID, actorRoleID int64, positions ...int32) bson.M {
	return bson.M{
		"guild_id": guildID,
		"members": bson.M{"$elemMatch": bson.M{
			"role_id":  actorRoleID,
			"position": bson.M{"$in": positions},
		}},
	}
}

// diagnoseActor 更新未命中时区分公会不存在、不在公会与权限不足
func (r *mongoRepo) diagnoseActor(ctx context.Context, guildID, actorRoleID int64) error {
	g, ok, err := r.Get(ctx, guildID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrGuildNotFound
	}
	if _, ok := findMember(g, actorRoleID); !ok {
		return ErrNotInGuild
	}
	return ErrNoPermission
}
