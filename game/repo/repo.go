// Package repo 用户/角色持久化：Mongo 为唯一持久层（users/roles 两集合），
// Redis 只做读缓存（cache.go 装饰器）。
package repo

import (
	"context"
	"errors"

	"github.com/zhenhuasu/mgame/game/model"
)

// 仓储层错误（handler 转为协议回包）
var (
	// ErrNotOnline 用户不在本实例在线表
	ErrNotOnline = errors.New("not online")
	// ErrRoleNameExists 角色名全局重复（Mongo 唯一索引 name 拦截）
	ErrRoleNameExists = errors.New("role name already exists")
)

// UserReader 账号读接口：登录与按账号加载用户
type UserReader interface {
	// LoginWithRoles 确保账号文档存在并返回用户与账号下角色基本信息
	LoginWithRoles(ctx context.Context, account string, uid int64, ip, version string) (*model.User, []model.Role, error)
	// Load 读取用户；不存在返回 (nil, false, nil)
	Load(ctx context.Context, account string) (*model.User, bool, error)
}

// RoleReader 角色读接口
type RoleReader interface {
	// LoadRoles 读取账号下角色基本信息（role_id/account/name/level，按 role_id 升序），供登录回包
	LoadRoles(ctx context.Context, account string) ([]model.Role, error)
	// LoadRole 读取单个角色完整数据（按 account 限定归属）；不存在返回 (nil, false, nil)
	LoadRole(ctx context.Context, account string, roleID int64) (*model.Role, bool, error)
	// LoadRoleByName 按角色名（全局唯一）读取角色；不存在返回 (nil, false, nil)
	LoadRoleByName(ctx context.Context, name string) (*model.Role, bool, error)
	// LoadRoleByID 按全局 role_id 读取角色完整数据（跨账号，供 world 离线结算/战报）
	LoadRoleByID(ctx context.Context, roleID int64) (*model.Role, bool, error)
}

// RoleCreator 创建角色
type RoleCreator interface {
	// CreateRole 插入角色（role.Account 为归属账号，role.ID 由调用方生成）；
	// 重名返回 ErrRoleNameExists
	CreateRole(ctx context.Context, role *model.Role) error
}

// RoleUpdater 角色成长字段更新
type RoleUpdater interface {
	// UpdateRole 更新角色成长字段（按 role_id + account 限定归属）
	UpdateRole(ctx context.Context, role *model.Role) error
}

// TaskStore 任务进度存储
type TaskStore interface {
	// UpdateRoleTasks 仅更新角色任务进度（内嵌 roles.tasks，按 role_id + account 限定归属）
	UpdateRoleTasks(ctx context.Context, role *model.Role) error
}

// InventoryStore 道具/货币存储
type InventoryStore interface {
	// UpdateRoleInventory 仅更新角色道具与货币（内嵌 roles.items/currencies）
	UpdateRoleInventory(ctx context.Context, role *model.Role) error
}

// ActivityStore 活动进度存储
type ActivityStore interface {
	// UpdateRoleActivities 仅更新角色活动进度（内嵌 roles.activities）
	UpdateRoleActivities(ctx context.Context, role *model.Role) error
}

// WorldStore 世界部队与出征锁存储
type WorldStore interface {
	// UpdateRoleWorld 仅更新 world_units / world_locks（内嵌 roles）
	UpdateRoleWorld(ctx context.Context, role *model.Role) error
}

// GuildStore 角色公会归属存储
type GuildStore interface {
	// UpdateRoleGuild 仅更新角色公会 ID 并原子递增成员版本（按 role_id，离线角色也可更新）
	UpdateRoleGuild(ctx context.Context, roleID, guildID int64) (uint64, error)
}

// RoleWriter 角色写接口组合
type RoleWriter interface {
	RoleCreator
	RoleUpdater
	TaskStore
	InventoryStore
	ActivityStore
	WorldStore
	GuildStore
}

// UserRepo 用户/角色仓储完整接口
type UserRepo interface {
	UserReader
	RoleReader
	RoleWriter
	// EnsureIndexes 创建唯一索引，失败返回 error（启动时调用一次）
	EnsureIndexes(ctx context.Context) error
}
