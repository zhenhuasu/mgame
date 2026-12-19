package service

import (
	"context"
	"fmt"

	cellnet "github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/game/model"
)

// Login 加载/创建账号并刷新登录信息，登记在线。
// 有角色时再取角色基本信息一并返回（登录回包用）。
func (m *UserManager) Login(ctx context.Context, ses cellnet.Session, uid int64, account, ip, version string) (*model.User, []model.Role, error) {
	u, roles, err := m.repos.Users.LoginWithRoles(ctx, account, uid, ip, version)
	if err != nil {
		return nil, nil, err
	}
	m.online.Put(&OnlineUser{UID: uid, Account: account, User: u, Session: ses})
	setOnlineUsers(m.online.Len())
	return u, roles, nil
}

// MarkOnline gate 重连/断线恢复后补登记；内存缺失时从仓储恢复（RoleIDs 由 roles 派生，
// OnlineRole 不落库故为 nil，需客户端重新 EnterGame）
func (m *UserManager) MarkOnline(ctx context.Context, uid int64, account string, ses cellnet.Session) error {
	if ou, ok := m.online.Get(uid); ok {
		m.online.SetSession(ou, ses)
		return nil
	}
	u, ok, err := m.repos.Users.Load(ctx, account)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("user %q not found", account)
	}
	m.online.Put(&OnlineUser{UID: uid, Account: account, User: u, Session: ses})
	setOnlineUsers(m.online.Len())
	return nil
}

// Offline 下线：仅清理内存与在线记录（在线角色不落库，无需写库）
func (m *UserManager) Offline(uid int64) {
	if m.online.Remove(uid) != nil {
		setOnlineUsers(m.online.Len())
	}
}

// RemoveBySession gate 连接断开：仅摘除在线记录（不清在线角色，gate 重连会补登记）
func (m *UserManager) RemoveBySession(sessionID int64) []int64 {
	removed := m.online.RemoveBySession(sessionID)
	if len(removed) > 0 {
		setOnlineUsers(m.online.Len())
	}
	return removed
}

// Get 取在线用户
func (m *UserManager) Get(uid int64) (*OnlineUser, bool) {
	return m.online.Get(uid)
}

// OnlineRole 取用户当前在线角色（未 EnterGame 返回 false）
func (m *UserManager) OnlineRole(uid int64) (*model.Role, bool) {
	return m.online.OnlineRole(uid)
}

// RoleByName 按角色名（全局唯一）查角色
func (m *UserManager) RoleByName(ctx context.Context, name string) (*model.Role, bool, error) {
	return m.repos.Roles.LoadRoleByName(ctx, name)
}

// FindOnlineByRole 按在线角色 ID 查所属 uid（公会推送命中）
func (m *UserManager) FindOnlineByRole(roleID int64) (int64, bool) {
	return m.online.FindByRole(roleID)
}

// OnlineUsers 返回当前进程在线用户快照（聊天世界频道广播用）
func (m *UserManager) OnlineUsers() []*OnlineUser {
	return m.online.Users()
}

// UpdateRoleGuild 持久化角色公会 ID 并递增成员版本；在线角色同时更新内存。返回是否在线与版本。
func (m *UserManager) UpdateRoleGuild(ctx context.Context, roleID, guildID int64) (bool, uint64, error) {
	version, err := m.repos.Guild.UpdateRoleGuild(ctx, roleID, guildID)
	if err != nil {
		return false, 0, err
	}
	uid, ok := m.online.FindByRole(roleID)
	if !ok {
		return false, version, nil
	}
	if ou, ok := m.online.Get(uid); ok && ou.User.OnlineRole != nil {
		ou.User.OnlineRole.GuildID = guildID
		ou.User.OnlineRole.GuildVersion = version
	}
	return true, version, nil
}
