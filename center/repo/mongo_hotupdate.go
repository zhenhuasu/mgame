package repo

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/zhenhuasu/mgame/center/model"
	coreMongo "github.com/zhenhuasu/mgame/core/mongo"
)

func (r *MongoRepo) ListHotUpdates(ctx context.Context, platform, channel string) ([]model.HotUpdate, error) {
	filter := bson.M{}
	if platform != "" {
		filter["platform"] = platform
	}
	if channel != "" {
		filter["channel"] = channel
	}
	return coreMongo.Find[model.HotUpdate](ctx, r.coll(collHotUpdates), filter,
		options.Find().SetSort(bson.D{{Key: "platform", Value: 1}, {Key: "channel", Value: 1}}))
}

func (r *MongoRepo) CurrentHotUpdate(ctx context.Context, platform, channel string) (*model.HotUpdate, bool, error) {
	h, ok, err := coreMongo.Get[model.HotUpdate](ctx, r.coll(collHotUpdates), bson.M{
		"platform": platform, "channel": channel, "enabled": true,
	})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &h, true, nil
}

func (r *MongoRepo) HotUpdateByID(ctx context.Context, id string) (*model.HotUpdate, bool, error) {
	h, ok, err := coreMongo.Get[model.HotUpdate](ctx, r.coll(collHotUpdates), bson.M{"_id": id})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &h, true, nil
}

func (r *MongoRepo) CreateHotUpdate(ctx context.Context, h *model.HotUpdate) error {
	if h.ID == "" {
		h.ID = newID()
	}
	return wrapWriteErr(coreMongo.Insert(ctx, r.coll(collHotUpdates), h))
}

func (r *MongoRepo) UpdateHotUpdate(ctx context.Context, h *model.HotUpdate) error {
	return r.replaceByID(ctx, r.coll(collHotUpdates), h.ID, h)
}

func (r *MongoRepo) DeleteHotUpdate(ctx context.Context, id string) (bool, error) {
	return r.deleteByID(ctx, r.coll(collHotUpdates), id)
}
