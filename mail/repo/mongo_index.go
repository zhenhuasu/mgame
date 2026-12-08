package repo

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
)

// EnsureIndexes 创建邮箱/任务索引
func (r *Repo) EnsureIndexes(ctx context.Context) error {
	if err := dbmongo.Ensure(ctx, r.boxes, []mongodrv.IndexModel{
		{
			Keys:    bson.D{{Key: "role_id", Value: 1}, {Key: "mail_id", Value: 1}},
			Options: options.Index().SetName("mail_role_id_uq").SetUnique(true),
		},
		{
			Keys:    bson.D{{Key: "role_id", Value: 1}, {Key: "mail_id", Value: -1}},
			Options: options.Index().SetName("mail_role_id_desc"),
		},
		{
			Keys:    bson.D{{Key: "role_id", Value: 1}, {Key: "read", Value: 1}, {Key: "mail_id", Value: -1}},
			Options: options.Index().SetName("mail_role_unread"),
		},
		{
			Keys: bson.D{{Key: "role_id", Value: 1}, {Key: "idempotency_key", Value: 1}},
			Options: options.Index().SetName("mail_idempotency_uq").SetUnique(true).
				SetPartialFilterExpression(bson.M{"idempotency_key": bson.M{"$gt": ""}}),
		},
		{
			Keys:    bson.D{{Key: "expire_at", Value: 1}},
			Options: options.Index().SetName("mail_expire_ttl").SetExpireAfterSeconds(0),
		},
	}...); err != nil {
		return err
	}
	return dbmongo.Ensure(ctx, r.jobs, mongodrv.IndexModel{
		Keys:    bson.D{{Key: "status", Value: 1}, {Key: "updated_at", Value: 1}},
		Options: options.Index().SetName("mail_job_status"),
	})
}
