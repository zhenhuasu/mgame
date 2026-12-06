package repo

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	coreMongo "github.com/zhenhuasu/mgame/core/mongo"
)

// EnsureIndexes 创建中心服基础索引。
func (r *MongoRepo) EnsureIndexes(ctx context.Context) error {
	if err := coreMongo.Ensure(ctx, r.coll(collAdmins),
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "username", Value: 1}},
			Options: options.Index().SetUnique(true),
		},
	); err != nil {
		return err
	}
	if err := coreMongo.Ensure(ctx, r.coll(collVersions),
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "platform", Value: 1}, {Key: "channel", Value: 1}},
			Options: options.Index().SetUnique(true),
		},
	); err != nil {
		return err
	}
	if err := coreMongo.Ensure(ctx, r.coll(collHotUpdates),
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "platform", Value: 1}, {Key: "channel", Value: 1}},
			Options: options.Index().SetUnique(true),
		},
	); err != nil {
		return err
	}
	if err := coreMongo.Ensure(ctx, r.coll(collActivities),
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "activity_id", Value: 1}},
			Options: options.Index().SetUnique(true),
		},
		mongodrv.IndexModel{
			Keys: bson.D{{Key: "status", Value: 1}, {Key: "updated_at", Value: -1}},
		},
	); err != nil {
		return err
	}
	return coreMongo.Ensure(ctx, r.coll(collGifts),
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "code", Value: 1}},
			Options: options.Index().SetUnique(true),
		},
		mongodrv.IndexModel{
			Keys: bson.D{{Key: "status", Value: 1}, {Key: "updated_at", Value: -1}},
		},
	)
}
