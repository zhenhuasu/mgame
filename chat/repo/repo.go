// Package repo 聊天持久化：Mongo 存消息/已读索引，Redis 存全局序号与公会房间。
package repo

import (
	"context"
	"errors"

	"github.com/zhenhuasu/mgame/chat/model"
)

// ErrDuplicateRequest 幂等请求已由并发请求写入（Mongo 唯一索引拦截）。
var ErrDuplicateRequest = errors.New("duplicate chat request")

// ChatRepo 聊天仓储
type ChatRepo interface {
	// EnsureIndexes 创建唯一索引与按天 TTL 索引
	EnsureIndexes(ctx context.Context) error
	// NextSeq 全局消息序号（Redis INCR）
	NextSeq(ctx context.Context) (int64, error)
	// Append 写入消息；带 RequestID 的重复请求返回 ErrDuplicateRequest
	Append(ctx context.Context, msg *model.Message) error
	// FindByRequestID 按发送者+幂等键查已有消息
	FindByRequestID(ctx context.Context, roleID int64, requestID string) (*model.Message, bool, error)
	// History 查询历史：AfterSeq>0 取之后；否则取最近 limit 条
	History(ctx context.Context, channel model.Channel, guildID int64, convID string, afterSeq int64, limit int) ([]model.Message, error)
	// ReadSeq 读已读最大索引（不存在返回 0）
	ReadSeq(ctx context.Context, roleID int64, channel model.Channel, channelID int64) (int64, error)
	// AdvanceRead 仅向前推进已读索引
	AdvanceRead(ctx context.Context, roleID int64, channel model.Channel, channelID, seq int64) error
	// SyncGuild 按成员版本原子同步角色公会房间；旧版本返回 applied=false
	SyncGuild(ctx context.Context, roleID, oldGuildID, newGuildID int64, version uint64) (applied bool, err error)
	// GuildOf 角色当前所属公会（0=无）
	GuildOf(ctx context.Context, roleID int64) (int64, error)
	// RoomMembers 公会房间成员
	RoomMembers(ctx context.Context, guildID int64) ([]int64, error)
}
