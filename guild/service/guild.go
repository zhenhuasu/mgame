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

// Create 创建公会（名称全局唯一，会长自动入会）
func (m *GuildManager) Create(ctx context.Context, rc RoleCtx, name string) (*model.Guild, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n == 0 || n > m.nameMaxLen {
		return nil, fmt.Errorf("%w: guild name length must be 1-%d", repo.ErrInvalidArgument, m.nameMaxLen)
	}
	if _, ok, err := m.repo.GetMember(ctx, rc.RoleID); err != nil {
		return nil, err
	} else if ok {
		return nil, repo.ErrAlreadyInGuild
	}
	id, err := m.idgen.Next(ctx)
	if err != nil {
		return nil, err
	}
	g := &model.Guild{
		ID:           id,
		Name:         name,
		LeaderRoleID: rc.RoleID,
		Level:        model.DefaultLevel,
		JoinMode:     model.JoinOpen,
		MemberCount:  1,
		CreatedAt:    time.Now(),
	}
	if err := m.repo.Create(ctx, g, rc.Name, rc.Level, m.maxMembers); err != nil {
		return nil, err
	}
	m.notifyMembership(rc.RoleID, 0, g.ID, 0, g.MemberCount)
	log.Infof("guild created id=%d name=%q leader=%d", g.ID, g.Name, rc.RoleID)
	return g, nil
}

// Join 直接加入（受 join_mode 控制；role_id 唯一索引防重复入会）
func (m *GuildManager) Join(ctx context.Context, rc RoleCtx, guildID int64) (*model.Guild, error) {
	g, err := m.mustGuild(ctx, guildID)
	if err != nil {
		return nil, err
	}
	if g.JoinMode != model.JoinOpen {
		return nil, repo.ErrJoinClosed
	}
	if err := m.repo.AddMember(ctx, guildID, rc.RoleID, rc.Name, rc.Level, model.PositionMember, m.maxMembers); err != nil {
		return nil, err
	}
	_, _ = m.repo.DeleteInvitesByRole(ctx, rc.RoleID)
	g.MemberCount++
	m.notifyMembership(rc.RoleID, 0, guildID, 0, g.MemberCount)
	log.Infof("guild join guild=%d role=%d", guildID, rc.RoleID)
	return g, nil
}

// Leave 退出公会（会长必须转让或解散）
func (m *GuildManager) Leave(ctx context.Context, rc RoleCtx) error {
	mb, err := m.mustMember(ctx, rc.RoleID)
	if err != nil {
		return err
	}
	if mb.Position == model.PositionLeader {
		return repo.ErrLeaderCannotLeave
	}
	removed, err := m.repo.RemoveMember(ctx, mb.GuildID, rc.RoleID)
	if err != nil {
		return err
	}
	if !removed {
		return repo.ErrNotInGuild
	}
	remaining := int32(-1)
	if g, err := m.mustGuild(ctx, mb.GuildID); err == nil {
		remaining = g.MemberCount
	}
	m.notifyMembership(rc.RoleID, mb.GuildID, 0, 0, remaining)
	log.Infof("guild leave guild=%d role=%d", mb.GuildID, rc.RoleID)
	return nil
}

// Kick 踢人：会长可踢除自己外的任何人；副会长仅能踢普通成员
func (m *GuildManager) Kick(ctx context.Context, rc RoleCtx, target int64) error {
	op, err := m.mustMember(ctx, rc.RoleID)
	if err != nil {
		return err
	}
	if op.Position != model.PositionLeader && op.Position != model.PositionVice {
		return repo.ErrNoPermission
	}
	if target == rc.RoleID {
		return fmt.Errorf("%w: cannot kick yourself", repo.ErrInvalidArgument)
	}
	tgt, ok, err := m.repo.GetGuildMember(ctx, op.GuildID, target)
	if err != nil {
		return err
	}
	if !ok {
		return repo.ErrNotInGuild
	}
	if tgt.Position == model.PositionLeader {
		return repo.ErrNoPermission
	}
	if op.Position == model.PositionVice && tgt.Position != model.PositionMember {
		return repo.ErrNoPermission
	}
	removed, err := m.repo.RemoveMember(ctx, op.GuildID, target)
	if err != nil {
		return err
	}
	if !removed {
		return repo.ErrNotInGuild
	}
	g, err := m.mustGuild(ctx, op.GuildID)
	if err != nil {
		return err
	}
	m.notifyEvent(target, model.EventKicked, g, 0, rc.RoleID)
	m.notifyMembership(target, op.GuildID, 0, 1, g.MemberCount)
	log.Infof("guild kick guild=%d role=%d by=%d", op.GuildID, target, rc.RoleID)
	return nil
}

// Transfer 转让会长：旧会长降为普通成员
func (m *GuildManager) Transfer(ctx context.Context, rc RoleCtx, target int64) error {
	g, err := m.mustGuildByRole(ctx, rc.RoleID, model.PositionLeader)
	if err != nil {
		return err
	}
	if target == rc.RoleID {
		return fmt.Errorf("%w: cannot transfer to yourself", repo.ErrInvalidArgument)
	}
	if _, ok, err := m.repo.GetGuildMember(ctx, g.ID, target); err != nil {
		return err
	} else if !ok {
		return repo.ErrNotInGuild
	}
	if err := m.repo.SetLeader(ctx, g.ID, target); err != nil {
		return err
	}
	if err := m.repo.SetMemberPosition(ctx, g.ID, target, model.PositionLeader); err != nil {
		return err
	}
	if err := m.repo.SetMemberPosition(ctx, g.ID, rc.RoleID, model.PositionMember); err != nil {
		return err
	}
	m.notifyEvent(target, model.EventTransfer, g, model.PositionLeader, rc.RoleID)
	m.notifyEvent(rc.RoleID, model.EventTransfer, g, model.PositionMember, rc.RoleID)
	log.Infof("guild transfer guild=%d from=%d to=%d", g.ID, rc.RoleID, target)
	return nil
}

// Disband 解散公会（仅会长；先发事件再删数据）
func (m *GuildManager) Disband(ctx context.Context, rc RoleCtx) error {
	g, err := m.mustGuildByRole(ctx, rc.RoleID, model.PositionLeader)
	if err != nil {
		return err
	}
	members, err := m.repo.ListMembers(ctx, g.ID)
	if err != nil {
		return err
	}
	for _, mb := range members {
		m.notifyEvent(mb.RoleID, model.EventDisbanded, g, 0, rc.RoleID)
		m.notifyMembership(mb.RoleID, g.ID, 0, 2, 0)
	}
	if _, err := m.repo.DeleteInvitesByGuild(ctx, g.ID); err != nil {
		return err
	}
	if _, err := m.repo.DeleteMembers(ctx, g.ID); err != nil {
		return err
	}
	if err := m.repo.Delete(ctx, g.ID); err != nil {
		return err
	}
	log.Infof("guild disbanded id=%d name=%q leader=%d", g.ID, g.Name, rc.RoleID)
	return nil
}
