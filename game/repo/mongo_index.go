package repo

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
)

// EnsureIndexes 唯一索引：users.account / roles.role_id / roles.name（角色名全局唯一）
func (r *mongoRepo) EnsureIndexes(ctx context.Context) error {
	// 清理旧的同账号唯一索引（不存在时忽略）
	if err := dbmongo.DropIfExists(ctx, r.roles, "roles_account_name_uq"); err != nil {
		return err
	}
	if err := dbmongo.Ensure(ctx, r.users, mongo.IndexModel{
		Keys:    bson.D{{Key: "account", Value: 1}},
		Options: options.Index().SetUnique(true).SetName("users_account_uq"),
	}); err != nil {
		return err
	}
	return dbmongo.Ensure(ctx, r.roles, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "role_id", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("roles_role_id_uq"),
		},
		{
			Keys:    bson.D{{Key: "name", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("roles_name_uq"),
		},
		{
			Keys:    bson.D{{Key: "account", Value: 1}, {Key: "role_id", Value: 1}},
			Options: options.Index().SetName("roles_account_role_idx"),
		},
	}...)
}
