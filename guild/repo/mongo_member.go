package repo

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/guild/model"
)

// AddMember 插入成员 + 条件自增 member_count（原子防超员）
func (r *mongoRepo) AddMember(ctx context.Context, guildID, roleID int64, name string, level, position int32, maxMembers int) error {
	_, err := r.members.InsertOne(ctx, memberDoc{
		GuildID:   guildID,
		RoleID:    roleID,
		RoleName:  name,
		RoleLevel: level,
		Position:  position,
		JoinedAt:  time.Now(),
	})
	if err != nil {
		if dbmongo.IsDuplicate(err) {
			return ErrAlreadyInGuild
		}
		return fmt.Errorf("mongo %s: insert: %w", colMembers, err)
	}

	res, err := dbmongo.UpdateOne(ctx, r.guilds,
		bson.M{"guild_id": guildID, "member_count": bson.M{"$lt": maxMembers}},
		bson.M{"$inc": bson.M{"member_count": 1}, "$set": bson.M{"updated_at": time.Now()}})
	if err != nil {
		_, _ = dbmongo.DeleteOne(ctx, r.members, bson.M{"guild_id": guildID, "role_id": roleID})
		return err
	}
	if res.MatchedCount == 0 {
		_, _ = dbmongo.DeleteOne(ctx, r.members, bson.M{"guild_id": guildID, "role_id": roleID})
		if _, ok, gerr := r.Get(ctx, guildID); gerr != nil {
			return gerr
		} else if !ok {
			return ErrGuildNotFound
		}
		return ErrGuildFull
	}
	return nil
}

// RemoveMember 移除成员并自减计数
func (r *mongoRepo) RemoveMember(ctx context.Context, guildID, roleID int64) (bool, error) {
	n, err := dbmongo.DeleteOne(ctx, r.members, bson.M{"guild_id": guildID, "role_id": roleID})
	if err != nil || n == 0 {
		return false, err
	}
	if _, err := dbmongo.UpdateOne(ctx, r.guilds,
		bson.M{"guild_id": guildID, "member_count": bson.M{"$gt": 0}},
		bson.M{"$inc": bson.M{"member_count": -1}, "$set": bson.M{"updated_at": time.Now()}}); err != nil {
		return true, err
	}
	return true, nil
}

// DeleteMembers 删除公会全部成员
func (r *mongoRepo) DeleteMembers(ctx context.Context, guildID int64) (int64, error) {
	return dbmongo.DeleteMany(ctx, r.members, bson.M{"guild_id": guildID})
}

// GetMember 按 role_id 查成员
func (r *mongoRepo) GetMember(ctx context.Context, roleID int64) (*model.GuildMember, bool, error) {
	doc, ok, err := dbmongo.Get[memberDoc](ctx, r.members, bson.M{"role_id": roleID})
	if err != nil || !ok {
		return nil, ok, err
	}
	m := toMember(doc)
	return &m, true, nil
}

// GetGuildMember 查公会内成员
func (r *mongoRepo) GetGuildMember(ctx context.Context, guildID, roleID int64) (*model.GuildMember, bool, error) {
	doc, ok, err := dbmongo.Get[memberDoc](ctx, r.members, bson.M{"guild_id": guildID, "role_id": roleID})
	if err != nil || !ok {
		return nil, ok, err
	}
	m := toMember(doc)
	return &m, true, nil
}

// ListMembers 公会成员列表（按 joined_at 升序）
func (r *mongoRepo) ListMembers(ctx context.Context, guildID int64) ([]model.GuildMember, error) {
	docs, err := dbmongo.Find[memberDoc](ctx, r.members, bson.M{"guild_id": guildID},
		options.Find().SetSort(bson.D{{Key: "joined_at", Value: 1}, {Key: "role_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]model.GuildMember, 0, len(docs))
	for _, d := range docs {
		out = append(out, toMember(d))
	}
	return out, nil
}

// SetMemberPosition 修改成员职位
func (r *mongoRepo) SetMemberPosition(ctx context.Context, guildID, roleID int64, position int32) error {
	res, err := dbmongo.UpdateOne(ctx, r.members,
		bson.M{"guild_id": guildID, "role_id": roleID},
		bson.M{"$set": bson.M{"position": position}})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotInGuild
	}
	return nil
}
