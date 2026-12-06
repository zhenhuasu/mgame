package repo

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/zhenhuasu/mgame/center/model"
	coreMongo "github.com/zhenhuasu/mgame/core/mongo"
)

func (r *MongoRepo) ListActivities(ctx context.Context, status string) ([]model.ActivityConfig, error) {
	filter := bson.M{}
	if status != "" {
		filter["status"] = status
	}
	return coreMongo.Find[model.ActivityConfig](ctx, r.coll(collActivities), filter,
		options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}}))
}

func (r *MongoRepo) ActivityByID(ctx context.Context, id string) (*model.ActivityConfig, bool, error) {
	a, ok, err := coreMongo.Get[model.ActivityConfig](ctx, r.coll(collActivities), bson.M{"_id": id})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &a, true, nil
}

func (r *MongoRepo) CreateActivity(ctx context.Context, a *model.ActivityConfig) error {
	if a.ID == "" {
		a.ID = newID()
	}
	return wrapWriteErr(coreMongo.Insert(ctx, r.coll(collActivities), a))
}

func (r *MongoRepo) UpdateActivity(ctx context.Context, a *model.ActivityConfig) error {
	return r.replaceByID(ctx, r.coll(collActivities), a.ID, a)
}

func (r *MongoRepo) DeleteActivity(ctx context.Context, id string) (bool, error) {
	return r.deleteByID(ctx, r.coll(collActivities), id)
}
