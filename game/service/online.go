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
	u, err := m.repo.Login(ctx, account, uid, ip, version)
	if err != nil {
		return nil, nil, err
	}
	var roles []model.Role
	if len(u.RoleIDs) > 0 {
		roles, err = m.repo.LoadRoles(ctx, account)
		if err != nil {
			return nil, nil, err
		}
	}
	m.users[uid] = &OnlineUser{UID: uid, Account: account, User: u, Session: ses}
	setOnlineUsers(len(m.users))
	return u, roles, nil
}

// MarkOnline gate 重连/断线恢复后补登记；内存缺失时从仓储恢复（RoleIDs 由 roles 派生，
// OnlineRole 不落库故为 nil，需客户端重新 EnterGame）
func (m *UserManager) MarkOnline(ctx context.Context, uid int64, account string, ses cellnet.Session) error {
	if ou, ok := m.users[uid]; ok {
		ou.Session = ses
		return nil
	}
	u, ok, err := m.repo.Load(ctx, account)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("user %q not found", account)
	}
	m.users[uid] = &OnlineUser{UID: uid, Account: account, User: u, Session: ses}
	setOnlineUsers(len(m.users))
	return nil
}

// Offline 下线：仅清理内存与在线记录（在线角色不落库，无需写库）
func (m *UserManager) Offline(uid int64) {
	ou, ok := m.users[uid]
	if !ok {
		return
	}
	delete(m.users, uid)
	ou.User.OnlineRole = nil
	setOnlineUsers(len(m.users))
}

// RemoveBySession gate 连接断开：仅摘除在线记录（不清在线角色，gate 重连会补登记）
func (m *UserManager) RemoveBySession(sessionID int64) []int64 {
	var removed []int64
	for uid, ou := range m.users {
		if ou.Session != nil && ou.Session.ID() == sessionID {
			delete(m.users, uid)
			removed = append(removed, uid)
		}
	}
	setOnlineUsers(len(m.users))
	return removed
}

// Get 取在线用户
func (m *UserManager) Get(uid int64) (*OnlineUser, bool) {
	ou, ok := m.users[uid]
	return ou, ok
}

// OnlineRole 取用户当前在线角色（未 EnterGame 返回 false）
func (m *UserManager) OnlineRole(uid int64) (*model.Role, bool) {
	ou, ok := m.users[uid]
	if !ok || ou.User.OnlineRole == nil {
		return nil, false
	}
	return ou.User.OnlineRole, true
}

// RoleByName 按角色名（全局唯一）查角色
func (m *UserManager) RoleByName(ctx context.Context, name string) (*model.Role, bool, error) {
	return m.repo.LoadRoleByName(ctx, name)
}

// FindOnlineByRole 按在线角色 ID 查所属 uid（公会推送命中）
func (m *UserManager) FindOnlineByRole(roleID int64) (int64, bool) {
	for uid, ou := range m.users {
		if ou.User.OnlineRole != nil && ou.User.OnlineRole.ID == roleID {
			return uid, true
		}
	}
	return 0, false
}

// OnlineUsers 返回当前进程在线用户快照（聊天世界频道广播用）
func (m *UserManager) OnlineUsers() []*OnlineUser {
	out := make([]*OnlineUser, 0, len(m.users))
	for _, ou := range m.users {
		out = append(out, ou)
	}
	return out
}

// UpdateRoleGuild 持久化角色公会 ID；在线角色同时更新内存。返回是否在线。
func (m *UserManager) UpdateRoleGuild(ctx context.Context, roleID, guildID int64) (bool, error) {
	if err := m.repo.UpdateRoleGuild(ctx, roleID, guildID); err != nil {
		return false, err
	}
	uid, ok := m.FindOnlineByRole(roleID)
	if !ok {
		return false, nil
	}
	if ou := m.users[uid]; ou != nil && ou.User.OnlineRole != nil {
		ou.User.OnlineRole.GuildID = guildID
	}
	return true, nil
}
