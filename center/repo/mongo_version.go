package repo

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/zhenhuasu/mgame/center/model"
	coreMongo "github.com/zhenhuasu/mgame/core/mongo"
)

func (r *MongoRepo) ListVersions(ctx context.Context, platform, channel string) ([]model.ClientVersion, error) {
	filter := bson.M{}
	if platform != "" {
		filter["platform"] = platform
	}
	if channel != "" {
		filter["channel"] = channel
	}
	return coreMongo.Find[model.ClientVersion](ctx, r.coll(collVersions), filter,
		options.Find().SetSort(bson.D{{Key: "platform", Value: 1}, {Key: "channel", Value: 1}}))
}

func (r *MongoRepo) CurrentVersion(ctx context.Context, platform, channel string) (*model.ClientVersion, bool, error) {
	v, ok, err := coreMongo.Get[model.ClientVersion](ctx, r.coll(collVersions), bson.M{
		"platform": platform, "channel": channel, "enabled": true,
	})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &v, true, nil
}

func (r *MongoRepo) VersionByID(ctx context.Context, id string) (*model.ClientVersion, bool, error) {
	v, ok, err := coreMongo.Get[model.ClientVersion](ctx, r.coll(collVersions), bson.M{"_id": id})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &v, true, nil
}

func (r *MongoRepo) CreateVersion(ctx context.Context, v *model.ClientVersion) error {
	if v.ID == "" {
		v.ID = newID()
	}
	return wrapWriteErr(coreMongo.Insert(ctx, r.coll(collVersions), v))
}

func (r *MongoRepo) UpdateVersion(ctx context.Context, v *model.ClientVersion) error {
	return r.replaceByID(ctx, r.coll(collVersions), v.ID, v)
}

func (r *MongoRepo) DeleteVersion(ctx context.Context, id string) (bool, error) {
	return r.deleteByID(ctx, r.coll(collVersions), id)
}
