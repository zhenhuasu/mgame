package repo

import (
	"context"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/mail/model"
)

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
		return nil, fmt.Errorf("mail list.md limit must be > 0")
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
