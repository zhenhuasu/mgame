package repo

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/guild/model"
)

// UpsertInvite 写入邀请（已存在则忽略）
func (r *mongoRepo) UpsertInvite(ctx context.Context, inv *model.GuildInvite) error {
	now := time.Now()
	_, err := dbmongo.Upsert(ctx, r.invites,
		bson.M{"guild_id": inv.GuildID, "role_id": inv.RoleID},
		bson.M{
			"$set":         bson.M{"invited_by": inv.InvitedBy, "invited_by_name": inv.InvitedByName},
			"$setOnInsert": bson.M{"created_at": now},
		})
	if err != nil && !dbmongo.IsDuplicate(err) {
		return err
	}
	return nil
}

// GetInvite 读取邀请
func (r *mongoRepo) GetInvite(ctx context.Context, guildID, roleID int64) (*model.GuildInvite, bool, error) {
	doc, ok, err := dbmongo.Get[inviteDoc](ctx, r.invites, bson.M{"guild_id": guildID, "role_id": roleID})
	if err != nil || !ok {
		return nil, ok, err
	}
	inv := toInvite(doc)
	return &inv, true, nil
}

// ListInvites 角色的待处理邀请
func (r *mongoRepo) ListInvites(ctx context.Context, roleID int64) ([]model.GuildInvite, error) {
	docs, err := dbmongo.Find[inviteDoc](ctx, r.invites, bson.M{"role_id": roleID},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	out := make([]model.GuildInvite, 0, len(docs))
	for _, d := range docs {
		out = append(out, toInvite(d))
	}
	return out, nil
}

// DeleteInvite 删除单条邀请
func (r *mongoRepo) DeleteInvite(ctx context.Context, guildID, roleID int64) (bool, error) {
	n, err := dbmongo.DeleteOne(ctx, r.invites, bson.M{"guild_id": guildID, "role_id": roleID})
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// DeleteInvitesByRole 删除角色全部邀请
func (r *mongoRepo) DeleteInvitesByRole(ctx context.Context, roleID int64) (int64, error) {
	return dbmongo.DeleteMany(ctx, r.invites, bson.M{"role_id": roleID})
}

// DeleteInvitesByGuild 删除公会全部邀请
func (r *mongoRepo) DeleteInvitesByGuild(ctx context.Context, guildID int64) (int64, error) {
	return dbmongo.DeleteMany(ctx, r.invites, bson.M{"guild_id": guildID})
}
