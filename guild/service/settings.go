package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/zhenhuasu/mgame/guild/model"
	"github.com/zhenhuasu/mgame/guild/repo"
)

// SetNotice 修改公告（会长/副会长）
func (m *GuildManager) SetNotice(ctx context.Context, rc RoleCtx, notice string) error {
	notice = strings.TrimSpace(notice)
	if utf8.RuneCountInString(notice) > m.noticeMaxLen {
		return fmt.Errorf("%w: notice too long (max %d)", repo.ErrInvalidArgument, m.noticeMaxLen)
	}
	unlockRoles := m.locker.lockRoles(rc.RoleID)
	defer unlockRoles()
	g0, op, err := m.actorGuild(ctx, rc.RoleID)
	if err != nil {
		return err
	}
	if op.Position != model.PositionLeader && op.Position != model.PositionVice {
		return repo.ErrNoPermission
	}
	unlockGuild := m.locker.lockGuild(g0.ID)
	defer unlockGuild()
	return m.repo.SetNotice(ctx, g0.ID, rc.RoleID, notice)
}

// SetJoinMode 设置加入方式（仅会长）
func (m *GuildManager) SetJoinMode(ctx context.Context, rc RoleCtx, mode int32) error {
	if mode != model.JoinOpen && mode != model.JoinInviteOnly {
		return fmt.Errorf("%w: bad join mode", repo.ErrInvalidArgument)
	}
	unlockRoles := m.locker.lockRoles(rc.RoleID)
	defer unlockRoles()
	g0, op, err := m.actorGuild(ctx, rc.RoleID)
	if err != nil {
		return err
	}
	if op.Position != model.PositionLeader {
		return repo.ErrNoPermission
	}
	unlockGuild := m.locker.lockGuild(g0.ID)
	defer unlockGuild()
	return m.repo.SetJoinMode(ctx, g0.ID, rc.RoleID, mode)
}

// SetPosition 任免副会长/撤销（仅会长；目标不能是会长；无变化不推送）
func (m *GuildManager) SetPosition(ctx context.Context, rc RoleCtx, target int64, position int32) error {
	if position != model.PositionVice && position != model.PositionMember {
		return fmt.Errorf("%w: position must be vice or member", repo.ErrInvalidArgument)
	}
	unlockRoles := m.locker.lockRoles(rc.RoleID, target)
	defer unlockRoles()
	g0, op, err := m.actorGuild(ctx, rc.RoleID)
	if err != nil {
		return err
	}
	if op.Position != model.PositionLeader {
		return repo.ErrNoPermission
	}
	if target == rc.RoleID {
		return fmt.Errorf("%w: cannot change leader position", repo.ErrInvalidArgument)
	}
	unlockGuild := m.locker.lockGuild(g0.ID)
	defer unlockGuild()
	g, changed, err := m.repo.SetPosition(ctx, g0.ID, rc.RoleID, target, position)
	if err != nil {
		return err
	}
	if changed {
		m.notifyEvent(target, model.EventPosition, g, position, rc.RoleID)
	}
	return nil
}

// Info 公会信息 + 成员列表；guildID=0 表示自己所在公会
func (m *GuildManager) Info(ctx context.Context, roleID, guildID int64) (*model.Guild, []model.GuildMember, error) {
	if guildID == 0 {
		g, ok, err := m.repo.GetByRole(ctx, roleID)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			return nil, nil, repo.ErrNotInGuild
		}
		return g, g.Members, nil
	}
	g, ok, err := m.repo.Get(ctx, guildID)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, repo.ErrGuildNotFound
	}
	return g, g.Members, nil
}

// List 公会列表
func (m *GuildManager) List(ctx context.Context) ([]model.Guild, error) {
	return m.repo.List(ctx, 0)
}
