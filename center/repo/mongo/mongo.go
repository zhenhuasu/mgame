package mongo

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/zhenhuasu/mgame/center/repo"
	coreMongo "github.com/zhenhuasu/mgame/core/mongo"
)

const (
	collAdmins        = "center_admins"
	collVersions      = "center_client_versions"
	collHotUpdates    = "center_hot_updates"
	collActivities    = "center_activities"
	collGifts         = "center_gifts"
	collOperationLogs = "center_operation_logs"
)

// Repo Mongo 实现。
type Repo struct {
	db *mongodrv.Database
}

var _ repo.Repo = (*Repo)(nil)

// New 创建 Mongo 仓储。
func New(db *mongodrv.Database) *Repo {
	return &Repo{db: db}
}

func (r *Repo) coll(name string) *mongodrv.Collection {
	return r.db.Collection(name)
}

func newID() string { return bson.NewObjectID().Hex() }

func wrapWriteErr(err error) error {
	if err == nil {
		return nil
	}
	if coreMongo.IsDuplicate(err) {
		return fmt.Errorf("%w: %v", repo.ErrConflict, err)
	}
	return err
}

func (r *Repo) replaceByID(ctx context.Context, coll *mongodrv.Collection, id string, doc any) error {
	res, err := coll.ReplaceOne(ctx, bson.M{"_id": id}, doc)
	if err != nil {
		return wrapWriteErr(fmt.Errorf("mongo %s: replace %s: %w", coll.Name(), id, err))
	}
	if res.MatchedCount == 0 {
		return repo.ErrNotFound
	}
	return nil
}

func (r *Repo) deleteByID(ctx context.Context, coll *mongodrv.Collection, id string) (bool, error) {
	n, err := coreMongo.DeleteOne(ctx, coll, bson.M{"_id": id})
	return n > 0, err
}
