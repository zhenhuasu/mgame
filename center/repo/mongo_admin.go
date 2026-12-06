package repo

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/zhenhuasu/mgame/center/model"
	coreMongo "github.com/zhenhuasu/mgame/core/mongo"
)

func (r *MongoRepo) CountAdmins(ctx context.Context) (int64, error) {
	return coreMongo.Count(ctx, r.coll(collAdmins), bson.M{})
}

func (r *MongoRepo) CreateAdmin(ctx context.Context, a *model.Admin) error {
	if a.ID == "" {
		a.ID = newID()
	}
	return wrapWriteErr(coreMongo.Insert(ctx, r.coll(collAdmins), a))
}

func (r *MongoRepo) AdminByUsername(ctx context.Context, username string) (*model.Admin, bool, error) {
	a, ok, err := coreMongo.Get[model.Admin](ctx, r.coll(collAdmins), bson.M{"username": username})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &a, true, nil
}

func (r *MongoRepo) AdminByID(ctx context.Context, id string) (*model.Admin, bool, error) {
	a, ok, err := coreMongo.Get[model.Admin](ctx, r.coll(collAdmins), bson.M{"_id": id})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &a, true, nil
}

func (r *MongoRepo) TouchAdminLogin(ctx context.Context, id string, at time.Time) error {
	_, err := coreMongo.UpdateOne(ctx, r.coll(collAdmins), bson.M{"_id": id}, bson.M{
		"$set": bson.M{"last_login_at": at, "updated_at": at},
	})
	return err
}
