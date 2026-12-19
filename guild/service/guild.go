package service

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zhenhuasu/mgame/guild/model"
	"github.com/zhenhuasu/mgame/guild/repo"
)

// Create 创建公会（名称全局唯一，会长自动入会；成员唯一键与公会名唯一键在单次插入中原子校验）
func (m *GuildManager) Create(ctx context.Context, rc RoleCtx, name string) (*model.Guild, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n == 0 || n > m.nameMaxLen {
		return nil, fmt.Errorf("%w: guild name length must be 1-%d", repo.ErrInvalidArgument, m.nameMaxLen)
	}
	unlockRoles := m.locker.lockRoles(rc.RoleID)
	defer unlockRoles()

	id, err := m.idgen.Next(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	member := m.memberModel(rc)
	member.JoinedAt = now
	g := &model.Guild{
		ID:           id,
		Name:         name,
		LeaderRoleID: rc.RoleID,
		Level:        model.DefaultLevel,
		JoinMode:     model.JoinOpen,
		MemberCount:  1,
		CreatedAt:    now,
	}
	if err := m.repo.Create(ctx, g, member); err != nil {
		return nil, err
	}
	m.notifyMembership(rc.RoleID, 0, g.ID, 0, g.MemberCount)
	log.Infof("guild created id=%d name=%q leader=%d", g.ID, g.Name, rc.RoleID)
	return g, nil
}

// Join 直接加入（模式/容量/唯一归属在公会文档内原子校验，人数取返回值）
func (m *GuildManager) Join(ctx context.Context, rc RoleCtx, guildID int64) (*model.Guild, error) {
	unlockRoles := m.locker.lockRoles(rc.RoleID)
	defer unlockRoles()
	unlockGuild := m.locker.lockGuild(guildID)
	defer unlockGuild()

	g, err := m.repo.Join(ctx, guildID, m.memberModel(rc), m.maxMembers)
	if err != nil {
		return nil, err
	}
	if _, derr := m.repo.DeleteInvitesByRole(ctx, rc.RoleID); derr != nil {
		log.Warnf("cleanup invites after join guild=%d role=%d: %v", guildID, rc.RoleID, derr)
	}
	m.notifyMembership(rc.RoleID, 0, guildID, 0, g.MemberCount)
	log.Infof("guild join guild=%d role=%d members=%d", guildID, rc.RoleID, g.MemberCount)
	return g, nil
}

// Leave 退出公会（会长必须转让或解散；人数取原子更新后的权威值）
func (m *GuildManager) Leave(ctx context.Context, rc RoleCtx) error {
	unlockRoles := m.locker.lockRoles(rc.RoleID)
	defer unlockRoles()
	g0, _, err := m.actorGuild(ctx, rc.RoleID)
	if err != nil {
		return err
	}
	unlockGuild := m.locker.lockGuild(g0.ID)
	defer unlockGuild()

	g, err := m.repo.Leave(ctx, g0.ID, rc.RoleID)
	if err != nil {
		return err
	}
	m.notifyMembership(rc.RoleID, g.ID, 0, 0, g.MemberCount)
	log.Infof("guild leave guild=%d role=%d members=%d", g.ID, rc.RoleID, g.MemberCount)
	return nil
}

// Kick 踢人：会长可踢除自己外的任何人，副会长仅能踢普通成员
func (m *GuildManager) Kick(ctx context.Context, rc RoleCtx, target int64) error {
	unlockRoles := m.locker.lockRoles(rc.RoleID, target)
	defer unlockRoles()
	g0, op, err := m.actorGuild(ctx, rc.RoleID)
	if err != nil {
		return err
	}
	if op.Position != model.PositionLeader && op.Position != model.PositionVice {
		return repo.ErrNoPermission
	}
	if target == rc.RoleID {
		return fmt.Errorf("%w: cannot kick yourself", repo.ErrInvalidArgument)
	}
	unlockGuild := m.locker.lockGuild(g0.ID)
	defer unlockGuild()

	g, err := m.repo.Kick(ctx, g0.ID, rc.RoleID, target)
	if err != nil {
		return err
	}
	m.notifyEvent(target, model.EventKicked, g, 0, rc.RoleID)
	m.notifyMembership(target, g.ID, 0, 1, g.MemberCount)
	log.Infof("guild kick guild=%d role=%d by=%d members=%d", g.ID, target, rc.RoleID, g.MemberCount)
	return nil
}

// Transfer 转让会长：旧会长降为普通成员，职位与 leader_role_id 一次原子更新
func (m *GuildManager) Transfer(ctx context.Context, rc RoleCtx, target int64) error {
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
		return fmt.Errorf("%w: cannot transfer to yourself", repo.ErrInvalidArgument)
	}
	unlockGuild := m.locker.lockGuild(g0.ID)
	defer unlockGuild()

	g, err := m.repo.Transfer(ctx, g0.ID, rc.RoleID, target)
	if err != nil {
		return err
	}
	m.notifyEvent(target, model.EventTransfer, g, model.PositionLeader, rc.RoleID)
	m.notifyEvent(rc.RoleID, model.EventTransfer, g, model.PositionMember, rc.RoleID)
	log.Infof("guild transfer guild=%d from=%d to=%d", g.ID, rc.RoleID, target)
	return nil
}

// Disband 解散公会：原子删除公会与内嵌成员，删除成功后按成员快照推送事件
func (m *GuildManager) Disband(ctx context.Context, rc RoleCtx) error {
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

	g, err := m.repo.Disband(ctx, g0.ID, rc.RoleID)
	if err != nil {
		return err
	}
	if _, derr := m.repo.DeleteInvitesByGuild(ctx, g.ID); derr != nil {
		log.Warnf("cleanup invites after disband guild=%d: %v", g.ID, derr)
	}
	for _, mb := range g.Members {
		m.notifyEvent(mb.RoleID, model.EventDisbanded, g, 0, rc.RoleID)
		m.notifyMembership(mb.RoleID, g.ID, 0, 2, 0)
	}
	log.Infof("guild disbanded id=%d name=%q leader=%d", g.ID, g.Name, rc.RoleID)
	return nil
}
