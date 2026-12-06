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
	mb, err := m.mustMember(ctx, rc.RoleID)
	if err != nil {
		return err
	}
	if mb.Position != model.PositionLeader && mb.Position != model.PositionVice {
		return repo.ErrNoPermission
	}
	return m.repo.SetNotice(ctx, mb.GuildID, notice)
}

// SetJoinMode 设置加入方式（仅会长）
func (m *GuildManager) SetJoinMode(ctx context.Context, rc RoleCtx, mode int32) error {
	if mode != model.JoinOpen && mode != model.JoinInviteOnly {
		return fmt.Errorf("%w: bad join mode", repo.ErrInvalidArgument)
	}
	mb, err := m.mustMember(ctx, rc.RoleID)
	if err != nil {
		return err
	}
	if mb.Position != model.PositionLeader {
		return repo.ErrNoPermission
	}
	return m.repo.SetJoinMode(ctx, mb.GuildID, mode)
}

// SetPosition 任免副会长/撤销（仅会长；目标不能是会长）
func (m *GuildManager) SetPosition(ctx context.Context, rc RoleCtx, target int64, position int32) error {
	if position != model.PositionVice && position != model.PositionMember {
		return fmt.Errorf("%w: position must be vice or member", repo.ErrInvalidArgument)
	}
	g, err := m.mustGuildByRole(ctx, rc.RoleID, model.PositionLeader)
	if err != nil {
		return err
	}
	if target == rc.RoleID {
		return fmt.Errorf("%w: cannot change leader position", repo.ErrInvalidArgument)
	}
	tgt, ok, err := m.repo.GetGuildMember(ctx, g.ID, target)
	if err != nil {
		return err
	}
	if !ok {
		return repo.ErrNotInGuild
	}
	if tgt.Position == model.PositionLeader {
		return fmt.Errorf("%w: cannot change leader position", repo.ErrInvalidArgument)
	}
	if tgt.Position == position {
		return nil
	}
	if err := m.repo.SetMemberPosition(ctx, g.ID, target, position); err != nil {
		return err
	}
	m.notifyEvent(target, model.EventPosition, g, position, rc.RoleID)
	return nil
}

// Info 公会信息 + 成员列表；guildID=0 表示自己所在公会
func (m *GuildManager) Info(ctx context.Context, roleID, guildID int64) (*model.Guild, []model.GuildMember, error) {
	if guildID == 0 {
		mb, err := m.mustMember(ctx, roleID)
		if err != nil {
			return nil, nil, err
		}
		guildID = mb.GuildID
	}
	g, err := m.mustGuild(ctx, guildID)
	if err != nil {
		return nil, nil, err
	}
	members, err := m.repo.ListMembers(ctx, guildID)
	if err != nil {
		return nil, nil, err
	}
	return g, members, nil
}

// List 公会列表
func (m *GuildManager) List(ctx context.Context) ([]model.Guild, error) {
	return m.repo.List(ctx, 0)
}
