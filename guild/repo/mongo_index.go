package repo

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
)

// EnsureIndexes 唯一索引：guilds(guild_id,name) / members.role_id、(guild_id,role_id) / invites(guild_id,role_id)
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
	); err != nil {
		return err
	}
	if err := dbmongo.Ensure(ctx, r.members,
		mongo.IndexModel{
			Keys:    bson.D{{Key: "role_id", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("members_role_id_uq"),
		},
		mongo.IndexModel{
			Keys:    bson.D{{Key: "guild_id", Value: 1}, {Key: "role_id", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("members_guild_role_uq"),
		},
		mongo.IndexModel{
			Keys:    bson.D{{Key: "guild_id", Value: 1}},
			Options: options.Index().SetName("members_guild_idx"),
		},
	); err != nil {
		return err
	}
	return dbmongo.Ensure(ctx, r.invites,
		mongo.IndexModel{
			Keys:    bson.D{{Key: "guild_id", Value: 1}, {Key: "role_id", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("invites_guild_role_uq"),
		},
		mongo.IndexModel{
			Keys:    bson.D{{Key: "role_id", Value: 1}},
			Options: options.Index().SetName("invites_role_idx"),
		},
	)
}
