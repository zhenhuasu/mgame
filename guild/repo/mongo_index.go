package repo

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
)

// EnsureIndexes 公会索引：
// guilds(guild_id 唯一, name 唯一, members.role_id 多键唯一保证一角色一公会)；
// guild_invites((guild_id,role_id) 唯一, (role_id,created_at:-1) 覆盖邀请列表排序)。
func (r *mongoRepo) EnsureIndexes(ctx context.Context) error {
	if err := dbmongo.Ensure(ctx, r.guilds,
		mongo.IndexModel{
			Keys:    bson.D{{Key: "guild_id", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("guilds_guild_id_uq"),
		},
		mongo.IndexModel{
			Keys:    bson.D{{Key: "name", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("guilds_name_uq"),
		},
		mongo.IndexModel{
			Keys:    bson.D{{Key: "members.role_id", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("guilds_member_role_uq"),
		},
	); err != nil {
		return err
	}
	if err := dbmongo.DropIfExists(ctx, r.invites, "invites_role_idx"); err != nil {
		return err
	}
	return dbmongo.Ensure(ctx, r.invites,
		mongo.IndexModel{
			Keys:    bson.D{{Key: "guild_id", Value: 1}, {Key: "role_id", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("invites_guild_role_uq"),
		},
		mongo.IndexModel{
			Keys:    bson.D{{Key: "role_id", Value: 1}, {Key: "created_at", Value: -1}},
			Options: options.Index().SetName("invites_role_created_idx"),
		},
	)
}
