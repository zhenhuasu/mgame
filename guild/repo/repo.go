// Package repo 公会持久化：Mongo 为唯一持久层（guilds 聚合内嵌成员 + invites 邀请集合）。
package repo

import (
	"context"
	"errors"

	"github.com/zhenhuasu/mgame/guild/model"
)

// 仓储层/业务错误（handler 转 code=1 reason）
var (
	ErrGuildNameExists   = errors.New("guild name already exists")
	ErrGuildNotFound     = errors.New("guild not found")
	ErrAlreadyInGuild    = errors.New("already in guild")
	ErrNotInGuild        = errors.New("not in guild")
	ErrGuildFull         = errors.New("guild is full")
	ErrNoPermission      = errors.New("permission denied")
	ErrLeaderCannotLeave = errors.New("leader cannot leave")
	ErrInviteNotFound    = errors.New("invite not found")
	ErrJoinClosed        = errors.New("join closed (invite only)")
	ErrInvalidArgument   = errors.New("invalid argument")
)

// GuildRepo 公会仓储：成员操作以单文档条件更新原子完成，避免跨集合读改写竞态。
type GuildRepo interface {
	// MigrateLegacy 把旧 guild_members 集合幂等合并进 guilds.members 并重算计数；
	// 校验全部成功后才删除旧集合，失败保留旧数据以便重试。
	MigrateLegacy(ctx context.Context) error
	// EnsureIndexes 创建唯一/排序索引（启动时在迁移之后调用一次）
	EnsureIndexes(ctx context.Context) error

	// Create 插入公会聚合（内嵌会长成员、member_count=1）；
	// 重名返回 ErrGuildNameExists，会长已在其他公会返回 ErrAlreadyInGuild。
	Create(ctx context.Context, g *model.Guild, leader model.GuildMember) error
	// Get 按 guild_id 读取公会及成员；不存在返回 (nil,false,nil)
	Get(ctx context.Context, guildID int64) (*model.Guild, bool, error)
	// GetByRole 按 role_id 查找所在公会及成员；不在任何公会返回 (nil,false,nil)
	GetByRole(ctx context.Context, roleID int64) (*model.Guild, bool, error)
	// List 读公会摘要列表（不加载成员，按 guild_id 升序，最多 limit 条）
	List(ctx context.Context, limit int64) ([]model.Guild, error)
	// ListGuildsByIDs 批量读取公会摘要（不加载成员，用于邀请列表一次取全）
	ListGuildsByIDs(ctx context.Context, ids []int64) ([]model.Guild, error)

	// Join 直接加入（仅 open 模式）：容量/模式/一角色一公会条件与写入在同一文档原子完成
	Join(ctx context.Context, guildID int64, member model.GuildMember, maxMembers int) (*model.Guild, error)
	// AcceptInvite 接受邀请入会（不受 join_mode 限制），其余条件与 Join 一致
	AcceptInvite(ctx context.Context, guildID int64, member model.GuildMember, maxMembers int) (*model.Guild, error)
	// Leave 退出公会并原子递减人数；会长不可退出
	Leave(ctx context.Context, guildID, roleID int64) (*model.Guild, error)
	// Kick 踢出成员：原子校验操作者/目标职位并移除
	Kick(ctx context.Context, guildID, actorRoleID, targetRoleID int64) (*model.Guild, error)
	// Transfer 原子转让会长：同时更新 leader_role_id 与双方职位
	Transfer(ctx context.Context, guildID, fromRoleID, toRoleID int64) (*model.Guild, error)
	// Disband 原子删除公会文档并返回删除前快照（含成员，用于后续通知）
	Disband(ctx context.Context, guildID, actorRoleID int64) (*model.Guild, error)

	// SetNotice 修改公告（操作者须为会长/副会长，条件写入）
	SetNotice(ctx context.Context, guildID, actorRoleID int64, notice string) error
	// SetJoinMode 修改加入方式（仅会长，条件写入）
	SetJoinMode(ctx context.Context, guildID, actorRoleID int64, mode int32) error
	// SetPosition 任免副会长/成员（仅会长；changed=false 表示目标已是该职位）
	SetPosition(ctx context.Context, guildID, actorRoleID, targetRoleID int64, position int32) (*model.Guild, bool, error)

	// UpsertInvite 写入邀请（已存在则刷新邀请人信息）
	UpsertInvite(ctx context.Context, inv *model.GuildInvite) error
	// GetInvite 读取邀请；不存在返回 (nil,false,nil)
	GetInvite(ctx context.Context, guildID, roleID int64) (*model.GuildInvite, bool, error)
	// ListInvites 列出某角色的待处理邀请（按 created_at 降序，最多 limit 条）
	ListInvites(ctx context.Context, roleID int64, limit int64) ([]model.GuildInvite, error)
	// DeleteInvite 删除单条邀请；不存在返回 (false,nil)
	DeleteInvite(ctx context.Context, guildID, roleID int64) (bool, error)
	// DeleteInvitesByRole 删除某角色的全部邀请，返回删除数量
	DeleteInvitesByRole(ctx context.Context, roleID int64) (int64, error)
	// DeleteInvitesByGuild 删除某公会的全部邀请，返回删除数量
	DeleteInvitesByGuild(ctx context.Context, guildID int64) (int64, error)
	// DeleteInvitesByRoleGuilds 批量删除某角色在指定公会的过期邀请
	DeleteInvitesByRoleGuilds(ctx context.Context, roleID int64, guildIDs []int64) (int64, error)
}
