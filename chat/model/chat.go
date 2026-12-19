// Package model 聊天领域数据结构（Mongo 文档 + 进程内传递共用）。
package model

import "time"

// Channel 聊天频道
type Channel int32

const (
	ChannelWorld   Channel = 0 // 世界
	ChannelGuild   Channel = 1 // 联盟（公会）
	ChannelPrivate Channel = 2 // 私聊
)

// Message 一条聊天消息（chat_messages 集合）
type Message struct {
	Seq        int64     `bson:"seq"`
	Channel    Channel   `bson:"channel"`
	GuildID    int64     `bson:"guild_id,omitempty"`
	FromRoleID int64     `bson:"from_role_id"`
	FromName   string    `bson:"from_name"`
	FromLevel  int32     `bson:"from_level"`
	ToRoleID   int64     `bson:"to_role_id,omitempty"`
	ConvID     string    `bson:"conv_id,omitempty"` // 私聊会话 min:max
	Content    string    `bson:"content"`
	RequestID  string    `bson:"request_id,omitempty"` // 发送幂等键（同角色内唯一）
	CreatedAt  time.Time `bson:"created_at"`
}

// SendInput 发送请求（handler 从 TransmitContext + proto 组装）
type SendInput struct {
	Channel    Channel
	ToRoleID   int64
	Content    string
	FromRoleID int64
	FromName   string
	FromLevel  int32
	RequestID  string
}

// HistoryInput 历史查询
type HistoryInput struct {
	Channel    Channel
	PeerRoleID int64 // 私聊对端
	AfterSeq   int64 // >0 取该序号之后；<=0 取最近 limit 条
	Limit      int
}

// HistoryResult 历史结果
type HistoryResult struct {
	Messages []Message
	ReadSeq  int64
}

// Delivery 推送目标
type Delivery struct {
	All     bool
	RoleIDs []int64
	Exclude int64
}
