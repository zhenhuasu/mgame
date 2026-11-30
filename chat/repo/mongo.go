package repo

import (
	"context"
	"fmt"
	"strconv"

	goredis "github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/zhenhuasu/mgame/chat/model"
	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	coreredis "github.com/zhenhuasu/mgame/core/redis"
)

const (
	msgCollection  = "chat_messages"
	readCollection = "chat_reads"

	seqKey       = "mgame:chat:seq"
	roleGuildKey = "mgame:chat:role_guild"
	roomKeyFmt   = "mgame:chat:room:guild:%d"
)

// Repo Mongo + Redis 实现
type Repo struct {
	db            *mongodrv.Database
	msgs          *mongodrv.Collection
	reads         *mongodrv.Collection
	kv            *coreredis.Client
	retentionDays int
}

// NewMongo 创建仓储；retentionDays>0 时对 created_at 建 TTL 索引
func NewMongo(db *mongodrv.Database, kv *coreredis.Client, retentionDays int) *Repo {
	return &Repo{
		db:            db,
		msgs:          db.Collection(msgCollection),
		reads:         db.Collection(readCollection),
		kv:            kv,
		retentionDays: retentionDays,
	}
}

// EnsureIndexes 创建消息/已读索引
func (r *Repo) EnsureIndexes(ctx context.Context) error {
	if r.retentionDays == 0 {
		// 显式关闭保留期：清理历史配置留下的 TTL 索引
		if err := dbmongo.DropIfExists(ctx, r.msgs, "chat_ttl"); err != nil {
			return err
		}
	}
	msgModels := []mongodrv.IndexModel{
		{
			Keys:    bson.D{{Key: "seq", Value: 1}},
			Options: options.Index().SetName("chat_seq_uq").SetUnique(true),
		},
		{
			Keys:    bson.D{{Key: "channel", Value: 1}, {Key: "guild_id", Value: 1}, {Key: "seq", Value: 1}},
			Options: options.Index().SetName("chat_guild_seq"),
		},
		{
			Keys:    bson.D{{Key: "channel", Value: 1}, {Key: "conv_id", Value: 1}, {Key: "seq", Value: 1}},
			Options: options.Index().SetName("chat_conv_seq"),
		},
	}
	if r.retentionDays > 0 {
		msgModels = append(msgModels, mongodrv.IndexModel{
			Keys:    bson.D{{Key: "created_at", Value: 1}},
			Options: options.Index().SetName("chat_ttl").SetExpireAfterSeconds(int32(r.retentionDays * 86400)),
		})
	}
	if err := dbmongo.Ensure(ctx, r.msgs, msgModels...); err != nil {
		return err
	}
	return dbmongo.Ensure(ctx, r.reads, mongodrv.IndexModel{
		Keys: bson.D{
			{Key: "role_id", Value: 1},
			{Key: "channel", Value: 1},
			{Key: "channel_id", Value: 1},
		},
		Options: options.Index().SetName("chat_read_uq").SetUnique(true),
	})
}

// NextSeq 全局序号
func (r *Repo) NextSeq(ctx context.Context) (int64, error) {
	seq, err := r.kv.Incr(ctx, seqKey, 1)
	if err != nil {
		return 0, fmt.Errorf("chat seq: %w", err)
	}
	return seq, nil
}

// Append 写入消息
func (r *Repo) Append(ctx context.Context, msg *model.Message) error {
	if err := dbmongo.Insert(ctx, r.msgs, msg); err != nil {
		return err
	}
	return nil
}

// History 查询历史
func (r *Repo) History(ctx context.Context, channel model.Channel, guildID int64, convID string,
	afterSeq int64, limit int) ([]model.Message, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("chat history limit must be > 0")
	}
	filter := bson.M{"channel": int32(channel)}
	if guildID != 0 {
		filter["guild_id"] = guildID
	}
	if convID != "" {
		filter["conv_id"] = convID
	}
	if afterSeq > 0 {
		filter["seq"] = bson.M{"$gt": afterSeq}
		docs, err := dbmongo.Find[model.Message](ctx, r.msgs, filter,
			options.Find().SetSort(bson.D{{Key: "seq", Value: 1}}).SetLimit(int64(limit)))
		if err != nil {
			return nil, err
		}
		return docs, nil
	}
	docs, err := dbmongo.Find[model.Message](ctx, r.msgs, filter,
		options.Find().SetSort(bson.D{{Key: "seq", Value: -1}}).SetLimit(int64(limit)))
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(docs)-1; i < j; i, j = i+1, j-1 {
		docs[i], docs[j] = docs[j], docs[i]
	}
	return docs, nil
}

type readDoc struct {
	RoleID    int64 `bson:"role_id"`
	Channel   int32 `bson:"channel"`
	ChannelID int64 `bson:"channel_id"`
	Seq       int64 `bson:"seq"`
}

// ReadSeq 已读最大索引
func (r *Repo) ReadSeq(ctx context.Context, roleID int64, channel model.Channel, channelID int64) (int64, error) {
	doc, ok, err := dbmongo.Get[readDoc](ctx, r.reads, bson.M{
		"role_id": roleID, "channel": int32(channel), "channel_id": channelID,
	})
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	return doc.Seq, nil
}

// AdvanceRead 仅向前推进
func (r *Repo) AdvanceRead(ctx context.Context, roleID int64, channel model.Channel, channelID, seq int64) error {
	if seq < 0 {
		return fmt.Errorf("chat read seq must be >= 0")
	}
	_, err := dbmongo.Upsert(ctx, r.reads, bson.M{
		"role_id": roleID, "channel": int32(channel), "channel_id": channelID,
	}, bson.M{
		"$max": bson.M{"seq": seq},
		"$setOnInsert": bson.M{
			"role_id": roleID, "channel": int32(channel), "channel_id": channelID,
		},
	})
	return err
}

// SyncGuild 同步公会房间与 role→guild 映射
func (r *Repo) SyncGuild(ctx context.Context, roleID, oldGuildID, newGuildID int64) error {
	pipe := r.kv.Raw().TxPipeline()
	if oldGuildID != 0 {
		pipe.SRem(ctx, fmt.Sprintf(roomKeyFmt, oldGuildID), roleID)
	}
	if newGuildID != 0 {
		pipe.SAdd(ctx, fmt.Sprintf(roomKeyFmt, newGuildID), roleID)
		pipe.HSet(ctx, roleGuildKey, strconv.FormatInt(roleID, 10), newGuildID)
	} else {
		pipe.HDel(ctx, roleGuildKey, strconv.FormatInt(roleID, 10))
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("chat guild sync role=%d old=%d new=%d: %w", roleID, oldGuildID, newGuildID, err)
	}
	return nil
}

// GuildOf 角色当前公会
func (r *Repo) GuildOf(ctx context.Context, roleID int64) (int64, error) {
	v, err := r.kv.Raw().HGet(ctx, roleGuildKey, strconv.FormatInt(roleID, 10)).Int64()
	if err == goredis.Nil {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("chat guild of role=%d: %w", roleID, err)
	}
	return v, nil
}

// RoomMembers 公会房间成员
func (r *Repo) RoomMembers(ctx context.Context, guildID int64) ([]int64, error) {
	vals, err := r.kv.Raw().SMembers(ctx, fmt.Sprintf(roomKeyFmt, guildID)).Result()
	if err != nil {
		return nil, fmt.Errorf("chat room guild=%d: %w", guildID, err)
	}
	out := make([]int64, 0, len(vals))
	for _, v := range vals {
		id, perr := strconv.ParseInt(v, 10, 64)
		if perr != nil {
			continue
		}
		out = append(out, id)
	}
	return out, nil
}

var _ ChatRepo = (*Repo)(nil)
