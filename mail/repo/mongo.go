package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	coreredis "github.com/zhenhuasu/mgame/core/redis"
	"github.com/zhenhuasu/mgame/mail/model"
)

const (
	mailboxCollection = "mailboxes"
	jobCollection     = "mail_jobs"

	seqKey        = "mgame:mail:seq"
	unreadKeyFmt  = "mgame:mail:unread:%d"
	versionKeyFmt = "mgame:mail:ver:%d"
	listKeyFmt    = "mgame:mail:list:%d:%d:%d:%d:%t"
)

type roleIDDoc struct {
	RoleID int64 `bson:"role_id"`
}

// Repo Mongo + Redis 实现
type Repo struct {
	db              *mongodrv.Database
	boxes           *mongodrv.Collection
	jobs            *mongodrv.Collection
	roles           *mongodrv.Collection
	kv              *coreredis.Client
	cacheTTLSeconds int
}

// NewMongo 创建仓储
func NewMongo(db *mongodrv.Database, kv *coreredis.Client, cacheTTLSeconds int, rolesCollection string) *Repo {
	if rolesCollection == "" {
		rolesCollection = "roles"
	}
	return &Repo{
		db:              db,
		boxes:           db.Collection(mailboxCollection),
		jobs:            db.Collection(jobCollection),
		roles:           db.Collection(rolesCollection),
		kv:              kv,
		cacheTTLSeconds: cacheTTLSeconds,
	}
}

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

// NextMailID 全局邮件 ID
func (r *Repo) NextMailID(ctx context.Context) (int64, error) {
	id, err := r.kv.Incr(ctx, seqKey, 1)
	if err != nil {
		return 0, fmt.Errorf("mail seq: %w", err)
	}
	return id, nil
}

// InsertMails 批量写入；重复键幂等忽略
func (r *Repo) InsertMails(ctx context.Context, mails []model.Mail) (int, error) {
	inserted := 0
	roles := make([]int64, 0, len(mails))
	seen := make(map[int64]bool, len(mails))
	for i := range mails {
		err := dbmongo.Insert(ctx, r.boxes, mails[i])
		if err != nil {
			if dbmongo.IsDuplicate(err) {
				continue
			}
			return inserted, err
		}
		inserted++
		if !seen[mails[i].RoleID] {
			seen[mails[i].RoleID] = true
			roles = append(roles, mails[i].RoleID)
		}
	}
	if inserted > 0 {
		r.invalidate(ctx, roles)
	}
	return inserted, nil
}

func notExpired(now time.Time) bson.M {
	return bson.M{"$or": []bson.M{
		{"expire_at": bson.M{"$exists": false}},
		{"expire_at": bson.M{"$gt": now}},
	}}
}

// List 收件箱分页（列表缓存按角色版本失效）
func (r *Repo) List(ctx context.Context, roleID int64, in model.ListInput, now time.Time) (*model.ListResult, error) {
	if in.Limit <= 0 {
		return nil, fmt.Errorf("mail list limit must be > 0")
	}
	if in.Offset < 0 {
		in.Offset = 0
	}
	if r.cacheTTLSeconds > 0 {
		if res, ok := r.getListCache(ctx, roleID, in); ok {
			return res, nil
		}
	}

	filter := bson.M{"role_id": roleID, "$and": []bson.M{notExpired(now)}}
	if in.OnlyUnread {
		filter["read"] = false
	}
	total, err := dbmongo.Count(ctx, r.boxes, filter)
	if err != nil {
		return nil, err
	}
	docs, err := dbmongo.Find[model.Mail](ctx, r.boxes, filter,
		options.Find().
			SetSort(bson.D{{Key: "mail_id", Value: -1}}).
			SetSkip(int64(in.Offset)).
			SetLimit(int64(in.Limit)))
	if err != nil {
		return nil, err
	}
	unread, err := r.UnreadCount(ctx, roleID, now)
	if err != nil {
		return nil, err
	}
	res := &model.ListResult{Mails: docs, Total: total, Unread: unread}
	if r.cacheTTLSeconds > 0 {
		r.setListCache(ctx, roleID, in, res)
	}
	return res, nil
}

// Get 读取邮件（不修改已读状态）
func (r *Repo) Get(ctx context.Context, roleID, mailID int64, now time.Time) (*model.Mail, error) {
	doc, ok, err := dbmongo.Get[model.Mail](ctx, r.boxes, bson.M{
		"role_id": roleID, "mail_id": mailID, "$and": []bson.M{notExpired(now)},
	})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrMailNotFound
	}
	return &doc, nil
}

// MarkRead 标记已读；已读时原样返回
func (r *Repo) MarkRead(ctx context.Context, roleID, mailID int64, now time.Time) (*model.Mail, error) {
	var doc model.Mail
	err := r.boxes.FindOneAndUpdate(ctx, bson.M{
		"role_id": roleID, "mail_id": mailID, "read": false, "$and": []bson.M{notExpired(now)},
	}, bson.M{"$set": bson.M{"read": true}}, options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&doc)
	if err == nil {
		r.invalidate(ctx, []int64{roleID})
		return &doc, nil
	}
	if err != mongodrv.ErrNoDocuments {
		return nil, fmt.Errorf("mail mark read role=%d mail=%d: %w", roleID, mailID, err)
	}
	return r.Get(ctx, roleID, mailID, now)
}

// Claim 原子领取：返回附件与 claim_token；重复领取返回 ErrMailClaimed
func (r *Repo) Claim(ctx context.Context, roleID, mailID int64, token string, now time.Time) (*model.Mail, error) {
	var doc model.Mail
	err := r.boxes.FindOneAndUpdate(ctx, bson.M{
		"role_id": roleID, "mail_id": mailID, "claimed": false,
		"$and": []bson.M{notExpired(now)},
	}, bson.M{"$set": bson.M{
		"claimed": true, "claimed_at": now, "claim_token": token, "read": true,
	}}, options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&doc)
	if err == nil {
		r.invalidate(ctx, []int64{roleID})
		return &doc, nil
	}
	if err != mongodrv.ErrNoDocuments {
		return nil, fmt.Errorf("mail claim role=%d mail=%d: %w", roleID, mailID, err)
	}
	cur, gerr := r.Get(ctx, roleID, mailID, now)
	if gerr != nil {
		return nil, gerr
	}
	if cur.Claimed {
		return nil, ErrMailClaimed
	}
	return nil, ErrMailNotFound
}

// Unclaim 按 token 恢复未领取
func (r *Repo) Unclaim(ctx context.Context, roleID, mailID int64, token string, now time.Time) (bool, error) {
	res, err := dbmongo.UpdateOne(ctx, r.boxes, bson.M{
		"role_id": roleID, "mail_id": mailID, "claimed": true, "claim_token": token,
	}, bson.M{
		"$set":   bson.M{"claimed": false},
		"$unset": bson.M{"claimed_at": "", "claim_token": ""},
	})
	if err != nil {
		return false, err
	}
	if res.MatchedCount == 0 {
		return false, nil
	}
	r.invalidate(ctx, []int64{roleID})
	return true, nil
}

// UnreadCount 未读数（Redis 缓存，错误时回源 Mongo）
func (r *Repo) UnreadCount(ctx context.Context, roleID int64, now time.Time) (int64, error) {
	key := fmt.Sprintf(unreadKeyFmt, roleID)
	if r.cacheTTLSeconds > 0 {
		v, err := r.kv.Raw().Get(ctx, key).Int64()
		if err == nil {
			return v, nil
		}
		if err != goredis.Nil {
			// 缓存故障不阻断业务，回源
		}
	}
	n, err := dbmongo.Count(ctx, r.boxes, bson.M{
		"role_id": roleID, "read": false, "$and": []bson.M{notExpired(now)},
	})
	if err != nil {
		return 0, err
	}
	if r.cacheTTLSeconds > 0 {
		_ = r.kv.Raw().Set(ctx, key, n, time.Duration(r.cacheTTLSeconds)*time.Second).Err()
	}
	return n, nil
}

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

func (r *Repo) invalidate(ctx context.Context, roleIDs []int64) {
	if r.cacheTTLSeconds <= 0 || len(roleIDs) == 0 {
		return
	}
	pipe := r.kv.Raw().Pipeline()
	for _, roleID := range roleIDs {
		pipe.Incr(ctx, fmt.Sprintf(versionKeyFmt, roleID))
		pipe.Del(ctx, fmt.Sprintf(unreadKeyFmt, roleID))
	}
	_, _ = pipe.Exec(ctx)
}

func (r *Repo) getListCache(ctx context.Context, roleID int64, in model.ListInput) (*model.ListResult, bool) {
	ver, ok := r.version(ctx, roleID)
	if !ok {
		return nil, false
	}
	key := fmt.Sprintf(listKeyFmt, roleID, ver, in.Offset, in.Limit, in.OnlyUnread)
	raw, err := r.kv.Raw().Get(ctx, key).Bytes()
	if err != nil {
		return nil, false
	}
	var res model.ListResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, false
	}
	return &res, true
}

func (r *Repo) setListCache(ctx context.Context, roleID int64, in model.ListInput, res *model.ListResult) {
	ver, ok := r.version(ctx, roleID)
	if !ok {
		return
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return
	}
	key := fmt.Sprintf(listKeyFmt, roleID, ver, in.Offset, in.Limit, in.OnlyUnread)
	_ = r.kv.Raw().Set(ctx, key, raw, time.Duration(r.cacheTTLSeconds)*time.Second).Err()
}

func (r *Repo) version(ctx context.Context, roleID int64) (int64, bool) {
	v, err := r.kv.Raw().Get(ctx, fmt.Sprintf(versionKeyFmt, roleID)).Result()
	if err == goredis.Nil {
		return 0, true
	}
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

var _ MailRepo = (*Repo)(nil)
