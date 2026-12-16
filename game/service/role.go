package service

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/repo"
)

// CreateRole 创建角色：全局 ID（Redis INCR）→ 仓储插入 → 回填内存 RoleIDs。
// name 为空回退账号名（同账号内唯一，由 Mongo 唯一索引兜底）。
func (m *UserManager) CreateRole(ctx context.Context, uid int64, name string) (*model.Role, error) {
	ou, ok := m.online.Get(uid)
	if !ok {
		return nil, repo.ErrNotOnline
	}
	if name == "" {
		name = ou.Account
	}
	id, err := m.idgen.Next(ctx)
	if err != nil {
		return nil, fmt.Errorf("role id: %w", err)
	}
	r := &model.Role{ID: id, Account: ou.Account, Name: name, Level: 1, WorldUnits: cloneWorldUnits(m.rules.StartingUnits)}
	if err := m.repos.RoleCreator.CreateRole(ctx, r); err != nil {
		return nil, err
	}
	ou.User.RoleIDs = append(ou.User.RoleIDs, r.ID)
	return r, nil
}

// EnterGame 进入游戏：加载角色完整数据并置为在线角色（仅内存）。
// roleID=0 仅当开关开启且账号尚无角色时自动创建默认角色。
func (m *UserManager) EnterGame(ctx context.Context, uid int64, roleID int64) (*model.Role, error) {
	ou, ok := m.online.Get(uid)
	if !ok {
		return nil, repo.ErrNotOnline
	}
	if roleID == 0 {
		if !m.autoCreateRole {
			return nil, fmt.Errorf("role_id required")
		}
		if len(ou.User.RoleIDs) > 0 {
			return nil, fmt.Errorf("role_id required")
		}
		role, err := m.CreateRole(ctx, uid, ou.Account)
		if err != nil {
			return nil, err
		}
		m.online.SetRole(ou, role)
		if err := m.ensureWorldUnits(ctx, role); err != nil {
			log.Warnf("ensure world units uid=%d role=%d: %v", uid, role.ID, err)
		}
		if err := m.syncTasks(ctx, uid, role, false); err != nil {
			log.Warnf("sync tasks uid=%d role=%d: %v", uid, role.ID, err)
		}
		if err := m.syncActivities(ctx, uid, role, true); err != nil {
			log.Warnf("sync activities uid=%d role=%d: %v", uid, role.ID, err)
		}
		m.notifyProgress(uid, role, 0)
		return role, nil
	}

	// 按 account 限定归属，加载完整角色数据
	role, ok, err := m.repos.Roles.LoadRole(ctx, ou.Account, roleID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("role %d not found", roleID)
	}
	m.online.SetRole(ou, role)
	if err := m.ensureWorldUnits(ctx, role); err != nil {
		log.Warnf("ensure world units uid=%d role=%d: %v", uid, role.ID, err)
	}
	if err := m.syncTasks(ctx, uid, role, false); err != nil {
		log.Warnf("sync tasks uid=%d role=%d: %v", uid, role.ID, err)
	}
	if err := m.syncActivities(ctx, uid, role, true); err != nil {
		log.Warnf("sync activities uid=%d role=%d: %v", uid, role.ID, err)
	}
	m.notifyProgress(uid, role, 0)
	return role, nil
}
