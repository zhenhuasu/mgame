package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/zhenhuasu/mgame/guild/model"
	"github.com/zhenhuasu/mgame/guild/repo"
)

// Invite 邀请入会（会长/副会长；目标需不在任何公会；目标与邀请人角色锁串行化）
func (m *GuildManager) Invite(ctx context.Context, rc RoleCtx, target int64) error {
	if target == rc.RoleID {
		return fmt.Errorf("%w: cannot invite yourself", repo.ErrInvalidArgument)
	}
	unlockRoles := m.locker.lockRoles(rc.RoleID, target)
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

	g, err := m.mustGuild(ctx, g0.ID)
	if err != nil {
		return err
	}
	if int(g.MemberCount) >= m.maxMembers {
		return repo.ErrGuildFull
	}
	if _, inGuild, err := m.repo.GetByRole(ctx, target); err != nil {
		return err
	} else if inGuild {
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

// ListInvites 角色待处理邀请：一次批量读取公会摘要（无 N+1），缺失公会邀请批量清理
func (m *GuildManager) ListInvites(ctx context.Context, roleID int64) ([]InviteView, error) {
	invs, err := m.repo.ListInvites(ctx, roleID, 0)
	if err != nil {
		return nil, err
	}
	if len(invs) == 0 {
		return []InviteView{}, nil
	}
	ids := make([]int64, 0, len(invs))
	seenID := make(map[int64]bool, len(invs))
	for _, inv := range invs {
		if !seenID[inv.GuildID] {
			seenID[inv.GuildID] = true
			ids = append(ids, inv.GuildID)
		}
	}
	guilds, err := m.repo.ListGuildsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]model.Guild, len(guilds))
	for _, g := range guilds {
		byID[g.ID] = g
	}
	stale := make([]int64, 0)
	for _, id := range ids {
		if _, ok := byID[id]; !ok {
			stale = append(stale, id)
		}
	}
	if len(stale) > 0 {
		if _, derr := m.repo.DeleteInvitesByRoleGuilds(ctx, roleID, stale); derr != nil {
			log.Warnf("cleanup stale invites role=%d guilds=%v: %v", roleID, stale, derr)
		}
	}
	out := make([]InviteView, 0, len(invs))
	for _, inv := range invs {
		g, ok := byID[inv.GuildID]
		if !ok {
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

// RespondInvite 响应邀请：拒绝删除邀请；接受时原子入会（不受 join_mode 限制）并清理该角色其他邀请
func (m *GuildManager) RespondInvite(ctx context.Context, rc RoleCtx, guildID int64, accept bool) (*model.Guild, error) {
	unlockRoles := m.locker.lockRoles(rc.RoleID)
	defer unlockRoles()
	if _, ok, err := m.repo.GetInvite(ctx, guildID, rc.RoleID); err != nil {
		return nil, err
	} else if !ok {
		return nil, repo.ErrInviteNotFound
	}
	if !accept {
		if _, err := m.repo.DeleteInvite(ctx, guildID, rc.RoleID); err != nil {
			return nil, err
		}
		return nil, nil
	}

	unlockGuild := m.locker.lockGuild(guildID)
	defer unlockGuild()
	g, err := m.repo.AcceptInvite(ctx, guildID, m.memberModel(rc), m.maxMembers)
	if err != nil {
		if errors.Is(err, repo.ErrGuildNotFound) || errors.Is(err, repo.ErrAlreadyInGuild) {
			if _, derr := m.repo.DeleteInvite(ctx, guildID, rc.RoleID); derr != nil {
				log.Warnf("cleanup invite after accept failure guild=%d role=%d: %v", guildID, rc.RoleID, derr)
			}
		}
		return nil, err
	}
	if _, derr := m.repo.DeleteInvite(ctx, guildID, rc.RoleID); derr != nil {
		log.Warnf("cleanup accepted invite guild=%d role=%d: %v", guildID, rc.RoleID, derr)
	}
	if _, derr := m.repo.DeleteInvitesByRole(ctx, rc.RoleID); derr != nil {
		log.Warnf("cleanup invites after accept role=%d: %v", rc.RoleID, derr)
	}
	m.notifyMembership(rc.RoleID, 0, g.ID, 0, g.MemberCount)
	log.Infof("guild invite accepted guild=%d role=%d members=%d", g.ID, rc.RoleID, g.MemberCount)
	return g, nil
}
