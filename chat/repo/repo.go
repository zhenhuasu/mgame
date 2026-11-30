// Package repo 聊天持久化：Mongo 存消息/已读索引，Redis 存全局序号与公会房间。
package repo

import (
	"context"

	"github.com/zhenhuasu/mgame/chat/model"
)

// ChatRepo 聊天仓储
type ChatRepo interface {
	// EnsureIndexes 创建唯一索引与按天 TTL 索引
	EnsureIndexes(ctx context.Context) error
	// NextSeq 全局消息序号（Redis INCR）
	NextSeq(ctx context.Context) (int64, error)
	// Append 写入消息
	Append(ctx context.Context, msg *model.Message) error
	// History 查询历史：AfterSeq>0 取之后；否则取最近 limit 条
	History(ctx context.Context, channel model.Channel, guildID int64, convID string, afterSeq int64, limit int) ([]model.Message, error)
	// ReadSeq 读已读最大索引（不存在返回 0）
	ReadSeq(ctx context.Context, roleID int64, channel model.Channel, channelID int64) (int64, error)
	// AdvanceRead 仅向前推进已读索引
	AdvanceRead(ctx context.Context, roleID int64, channel model.Channel, channelID, seq int64) error
	// SyncGuild 同步角色公会房间：old!=0 退出，new!=0 加入
	SyncGuild(ctx context.Context, roleID, oldGuildID, newGuildID int64) error
	// GuildOf 角色当前所属公会（0=无）
	GuildOf(ctx context.Context, roleID int64) (int64, error)
	// RoomMembers 公会房间成员
	RoomMembers(ctx context.Context, guildID int64) ([]int64, error)
}
