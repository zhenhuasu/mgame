package repo

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/mail/model"
)

// EnumerateRoles 读取共享 roles 集合的角色 ID
func (r *Repo) EnumerateRoles(ctx context.Context, afterRoleID int64, limit int) ([]int64, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("mail role batch limit must be > 0")
	}
	docs, err := dbmongo.Find[roleIDDoc](ctx, r.roles, bson.M{"role_id": bson.M{"$gt": afterRoleID}},
		options.Find().
			SetProjection(bson.M{"role_id": 1}).
			SetSort(bson.D{{Key: "role_id", Value: 1}}).
			SetLimit(int64(limit)))
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(docs))
	for _, d := range docs {
		if d.RoleID > 0 {
			out = append(out, d.RoleID)
		}
	}
	return out, nil
}

// CreateJob 创建全服分发任务
func (r *Repo) CreateJob(ctx context.Context, job *model.Job) error {
	return dbmongo.Insert(ctx, r.jobs, job)
}

// PendingJobs 未完成任务
func (r *Repo) PendingJobs(ctx context.Context) ([]model.Job, error) {
	return dbmongo.Find[model.Job](ctx, r.jobs,
		bson.M{"status": bson.M{"$ne": int32(model.JobDone)}},
		options.Find().SetSort(bson.D{{Key: "updated_at", Value: 1}}).SetLimit(100))
}

// UpdateJobProgress 更新任务游标
func (r *Repo) UpdateJobProgress(ctx context.Context, jobID string, lastRoleID, recipients int64) error {
	_, err := dbmongo.UpdateOne(ctx, r.jobs, bson.M{"_id": jobID}, bson.M{"$set": bson.M{
		"status":       int32(model.JobRunning),
		"last_role_id": lastRoleID,
		"recipients":   recipients,
		"last_error":   "",
		"updated_at":   time.Now(),
	}})
	return err
}

// FinishJob 标记任务完成
func (r *Repo) FinishJob(ctx context.Context, jobID string) error {
	_, err := dbmongo.UpdateOne(ctx, r.jobs, bson.M{"_id": jobID}, bson.M{"$set": bson.M{
		"status": int32(model.JobDone), "last_error": "", "updated_at": time.Now(),
	}})
	return err
}

// FailJob 标记任务失败
func (r *Repo) FailJob(ctx context.Context, jobID, reason string) error {
	_, err := dbmongo.UpdateOne(ctx, r.jobs, bson.M{"_id": jobID}, bson.M{"$set": bson.M{
		"status": int32(model.JobFailed), "last_error": reason, "updated_at": time.Now(),
	}})
	return err
}
