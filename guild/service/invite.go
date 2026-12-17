package service

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/guild/model"
	"github.com/zhenhuasu/mgame/guild/repo"
)

// Invite 邀请入会（会长/副会长；目标需不在任何公会）
func (m *GuildManager) Invite(ctx context.Context, rc RoleCtx, target int64) error {
	if target == rc.RoleID {
		return fmt.Errorf("%w: cannot invite yourself", repo.ErrInvalidArgument)
	}
	mb, err := m.mustMember(ctx, rc.RoleID)
	if err != nil {
		return err
	}
	if mb.Position != model.PositionLeader && mb.Position != model.PositionVice {
		return repo.ErrNoPermission
	}
	g, err := m.mustGuild(ctx, mb.GuildID)
	if err != nil {
		return err
	}
	if int(g.MemberCount) >= m.maxMembers {
		return repo.ErrGuildFull
	}
	if _, ok, err := m.repo.GetMember(ctx, target); err != nil {
		return err
	} else if ok {
		return repo.ErrAlreadyInGuild
	}
	if err := m.repo.UpsertInvite(ctx, &model.GuildInvite{
		GuildID:       g.ID,
		RoleID:        target,
		InvitedBy:     rc.RoleID,
		InvitedByName: rc.Name,
	}); err != nil {
		return err
	}
	if m.notifier != nil {
		m.notifier.Invite(target, g.ID, rc.RoleID, g.Name, rc.Name)
	}
	log.Infof("guild invite guild=%d role=%d by=%d", g.ID, target, rc.RoleID)
	return nil
}

// ListInvites 角色待处理邀请
func (m *GuildManager) ListInvites(ctx context.Context, roleID int64) ([]InviteView, error) {
	invs, err := m.repo.ListInvites(ctx, roleID)
	if err != nil {
		return nil, err
	}
	out := make([]InviteView, 0, len(invs))
	for _, inv := range invs {
		g, ok, err := m.repo.Get(ctx, inv.GuildID)
		if err != nil {
			return nil, err
		}
		if !ok {
			_, _ = m.repo.DeleteInvite(ctx, inv.GuildID, inv.RoleID)
			continue
		}
		out = append(out, InviteView{
			GuildID:       inv.GuildID,
			GuildName:     g.Name,
			InvitedBy:     inv.InvitedBy,
			InvitedByName: inv.InvitedByName,
			CreatedAt:     inv.CreatedAt,
		})
	}
	return out, nil
}

// RespondInvite 响应邀请：accept 时入会并清理该角色其他邀请
func (m *GuildManager) RespondInvite(ctx context.Context, rc RoleCtx, guildID int64, accept bool) (*model.Guild, error) {
	_, ok, err := m.repo.GetInvite(ctx, guildID, rc.RoleID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, repo.ErrInviteNotFound
	}
	if !accept {
		if _, err := m.repo.DeleteInvite(ctx, guildID, rc.RoleID); err != nil {
			return nil, err
		}
		return nil, nil
	}
	g, err := m.mustGuild(ctx, guildID)
	if err != nil {
		_, _ = m.repo.DeleteInvite(ctx, guildID, rc.RoleID)
		return nil, err
	}
	if err := m.repo.AddMember(ctx, g.ID, rc.RoleID, rc.Name, rc.Level, model.PositionMember, m.maxMembers); err != nil {
		if err == repo.ErrAlreadyInGuild {
			_, _ = m.repo.DeleteInvite(ctx, guildID, rc.RoleID)
		}
		return nil, err
	}
	_, _ = m.repo.DeleteInvite(ctx, guildID, rc.RoleID)
	_, _ = m.repo.DeleteInvitesByRole(ctx, rc.RoleID)
	g.MemberCount++
	m.notifyMembership(rc.RoleID, 0, g.ID, 0, g.MemberCount)
	log.Infof("guild invite accepted guild=%d role=%d", g.ID, rc.RoleID)
	return g, nil
}
