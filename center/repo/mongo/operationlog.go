package mongo

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/zhenhuasu/mgame/center/model"
	coreMongo "github.com/zhenhuasu/mgame/core/mongo"
)

func (r *Repo) CreateOperationLog(ctx context.Context, l *model.OperationLog) error {
	if l.ID == "" {
		l.ID = newID()
	}
	if l.CreatedAt.IsZero() {
		l.CreatedAt = time.Now().UTC()
	}
	return coreMongo.Insert(ctx, r.coll(collOperationLogs), l)
}

func (r *Repo) ListOperationLogs(ctx context.Context, q model.OperationLogQuery) (model.OperationLogPage, error) {
	filter := bson.M{}
	if q.Username != "" {
		filter["username"] = q.Username
	}
	if q.Action != "" {
		filter["action"] = q.Action
	}
	if q.Success != nil {
		filter["success"] = *q.Success
	}
	if q.From != nil || q.To != nil {
		rangeFilter := bson.M{}
		if q.From != nil {
			rangeFilter["$gte"] = *q.From
		}
		if q.To != nil {
			rangeFilter["$lte"] = *q.To
		}
		filter["created_at"] = rangeFilter
	}

	coll := r.coll(collOperationLogs)
	total, err := coreMongo.Count(ctx, coll, filter)
	if err != nil {
		return model.OperationLogPage{}, err
	}
	items, err := coreMongo.Find[model.OperationLog](ctx, coll, filter,
		options.Find().
			SetSort(bson.D{{Key: "created_at", Value: -1}}).
			SetSkip(int64((q.Page-1)*q.PageSize)).
			SetLimit(int64(q.PageSize)))
	if err != nil {
		return model.OperationLogPage{}, err
	}
	return model.OperationLogPage{Items: items, Total: total, Page: q.Page, PageSize: q.PageSize}, nil
}
