// Package service 公会业务逻辑：权限、容量、邀请与关键事件推送。
package service

import (
	"context"
	"time"

	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/guild/model"
	"github.com/zhenhuasu/mgame/guild/repo"
)

var log = logx.New("guild.service")

// RoleCtx 已由 game 校验的请求角色上下文（guild 不信任客户端直连）
type RoleCtx struct {
	RoleID int64
	Name   string
	Level  int32
}

// Notifier 公会推送（handler 实现：GuildInviteNtf / GuildEventNtf）
type Notifier interface {
	Invite(roleID int64, guildID, invitedBy int64, guildName, invitedByName string)
	Event(roleID int64, kind int32, guildID int64, guildName string, position int32, operatorRoleID int64)
	// Membership 公会成员变化（game 用于持久化 roles.guild_id 并同步聊天房间）
	Membership(roleID, oldGuildID, newGuildID int64, event, remaining int32)
}

// InviteView 邀请列表项（带公会名）
type InviteView struct {
	GuildID       int64
	GuildName     string
	InvitedBy     int64
	InvitedByName string
	CreatedAt     time.Time
}

// GuildManager 公会管理器
type GuildManager struct {
	repo         repo.GuildRepo
	idgen        *GuildIDGen
	maxMembers   int
	nameMaxLen   int
	noticeMaxLen int
	notifier     Notifier
}

// NewGuildManager 创建公会管理器（notifier 可后置 SetNotifier）
func NewGuildManager(r repo.GuildRepo, idgen *GuildIDGen, notifier Notifier, maxMembers, nameMaxLen, noticeMaxLen int) *GuildManager {
	return &GuildManager{
		repo:         r,
		idgen:        idgen,
		maxMembers:   maxMembers,
		nameMaxLen:   nameMaxLen,
		noticeMaxLen: noticeMaxLen,
		notifier:     notifier,
	}
}

// SetNotifier 绑定推送器（handler 构造完成后注入）
func (m *GuildManager) SetNotifier(n Notifier) { m.notifier = n }

func (m *GuildManager) notifyEvent(roleID int64, kind int32, g *model.Guild, position int32, operator int64) {
	if m.notifier != nil {
		m.notifier.Event(roleID, kind, g.ID, g.Name, position, operator)
	}
}

func (m *GuildManager) notifyMembership(roleID, oldGuildID, newGuildID int64, event, remaining int32) {
	if m.notifier != nil {
		m.notifier.Membership(roleID, oldGuildID, newGuildID, event, remaining)
	}
}

func (m *GuildManager) mustMember(ctx context.Context, roleID int64) (*model.GuildMember, error) {
	mb, ok, err := m.repo.GetMember(ctx, roleID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, repo.ErrNotInGuild
	}
	return mb, nil
}

func (m *GuildManager) mustGuild(ctx context.Context, guildID int64) (*model.Guild, error) {
	g, ok, err := m.repo.Get(ctx, guildID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, repo.ErrGuildNotFound
	}
	return g, nil
}

func (m *GuildManager) mustGuildByRole(ctx context.Context, roleID int64, want int32) (*model.Guild, error) {
	mb, err := m.mustMember(ctx, roleID)
	if err != nil {
		return nil, err
	}
	if mb.Position != want {
		return nil, repo.ErrNoPermission
	}
	return m.mustGuild(ctx, mb.GuildID)
}
