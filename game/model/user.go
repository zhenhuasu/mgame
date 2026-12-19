// Package model 领域数据结构（进程内 + 持久化共用）
package model

// User 账号级用户数据，以 Account 为唯一键（Mongo users 集合）。
// users 文档只存账号信息，角色归属由 roles.account 反查派生。
type User struct {
	Account string `json:"account"` // 唯一键
	UID     int64  `json:"uid"`     // 最近登录 uid（token 校验结果）
	IP      string `json:"ip"`      // 最近登录出口 IP
	Version string `json:"version"` // 最近登录客户端版本号
	// RoleIDs 由 roles 集合派生（不落库），仅进程内使用
	RoleIDs []int64 `json:"role_ids"`
	// OnlineRole 当前在线角色；仅内存，不落库（game 重启后需重新 EnterGame）
	OnlineRole *Role `json:"online_role,omitempty"`
}

// Role 角色（Mongo roles 集合，role_id 全局唯一、同账号内 name 唯一）
type Role struct {
	ID      int64  `json:"id"`
	Account string `json:"account"` // 所属账号
	Name    string `json:"name"`
	Level   int32  `json:"level"`
	Avatar  string `json:"avatar"`
	Exp     int64  `json:"exp"`
	Power   int64  `json:"power"`
	// GuildID 所属公会（guild 成员变化时由 GuildMembershipNotify 实时更新；0=无公会）
	GuildID int64 `json:"guild_id"`
	// GuildVersion 公会成员版本（Mongo $inc 单调递增；驱动 chat 房间同步幂等/防乱序）
	GuildVersion uint64 `json:"guild_version,omitempty"`
	// Tasks 角色任务进度（内嵌 roles 文档，仅 LoadRole 加载；登录列表不加载）
	Tasks []RoleTask `json:"tasks,omitempty"`
	// Items 角色道具（内嵌 roles 文档，仅 LoadRole 加载）
	Items []RoleItem `json:"items,omitempty"`
	// Currencies 角色货币钱包（内嵌 roles 文档，仅 LoadRole 加载）
	Currencies []RoleCurrency `json:"currencies,omitempty"`
	// Activities 角色活动进度（内嵌 roles 文档，仅 LoadRole 加载）
	Activities []RoleActivity `json:"activities,omitempty"`
	// PayOrders 已发货支付订单号（幂等去重，内嵌 roles 文档）
	PayOrders []string `json:"pay_orders,omitempty"`
	// WorldUnits 世界部队（内嵌 roles.world_units）
	WorldUnits []RoleWorldUnit `json:"world_units,omitempty"`
	// WorldLocks 出征锁定记录（内嵌 roles.world_locks）
	WorldLocks []RoleWorldLock `json:"world_locks,omitempty"`
	// WorldEvents 最近已结算 world 事件 ID（幂等去重，内嵌 roles.world_events）
	WorldEvents []int64 `json:"world_events,omitempty"`
	// WorldKills 大地图累计击杀数（内嵌 roles.world_kills）
	WorldKills int64 `json:"world_kills,omitempty"`
}
