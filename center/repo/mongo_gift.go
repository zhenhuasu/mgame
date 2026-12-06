package repo

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/zhenhuasu/mgame/center/model"
	coreMongo "github.com/zhenhuasu/mgame/core/mongo"
)

func (r *MongoRepo) ListGifts(ctx context.Context, status string) ([]model.GiftPack, error) {
	filter := bson.M{}
	if status != "" {
		filter["status"] = status
	}
	return coreMongo.Find[model.GiftPack](ctx, r.coll(collGifts), filter,
		options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}}))
}

func (r *MongoRepo) GiftByID(ctx context.Context, id string) (*model.GiftPack, bool, error) {
	g, ok, err := coreMongo.Get[model.GiftPack](ctx, r.coll(collGifts), bson.M{"_id": id})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &g, true, nil
}

func (r *MongoRepo) CreateGift(ctx context.Context, g *model.GiftPack) error {
	if g.ID == "" {
		g.ID = newID()
	}
	return wrapWriteErr(coreMongo.Insert(ctx, r.coll(collGifts), g))
}

func (r *MongoRepo) UpdateGift(ctx context.Context, g *model.GiftPack) error {
	return r.replaceByID(ctx, r.coll(collGifts), g.ID, g)
}

func (r *MongoRepo) DeleteGift(ctx context.Context, id string) (bool, error) {
	return r.deleteByID(ctx, r.coll(collGifts), id)
}
