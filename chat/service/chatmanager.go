// Package service 聊天业务逻辑：频道校验、消息落库、公会房间与已读索引。
package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/chat/model"
	"github.com/zhenhuasu/mgame/chat/repo"
)

var log = logx.New("chat.service")

var (
	ErrInvalidChannel = errors.New("invalid chat channel")
	ErrContentEmpty   = errors.New("chat content required")
	ErrContentTooLong = errors.New("chat content too long")
	ErrPrivateTarget  = errors.New("invalid private chat target")
	ErrNotInGuild     = errors.New("not in guild")
)

// Notifier 聊天推送（handler 实现）
type Notifier interface {
	Push(msg *model.Message, d model.Delivery)
}

// ChatManager 聊天管理器（依赖仓储，不直接接触网络）
type ChatManager struct {
	repo           repo.ChatRepo
	maxContentLen  int
	defaultHistory int
	maxHistory     int
	notifier       Notifier
}

// NewChatManager 创建聊天管理器
func NewChatManager(r repo.ChatRepo, maxContentLen, defaultHistory, maxHistory int) *ChatManager {
	return &ChatManager{
		repo:           r,
		maxContentLen:  maxContentLen,
		defaultHistory: defaultHistory,
		maxHistory:     maxHistory,
	}
}

// SetNotifier 注入推送器
func (m *ChatManager) SetNotifier(n Notifier) { m.notifier = n }

// Send 发送消息：校验 → 幂等检查 → 分配序号 → 落库 → 推送。
// 带 request_id 的重复请求直接返回已有消息，不重复分配 seq/落库/推送。
func (m *ChatManager) Send(ctx context.Context, in model.SendInput) (*model.Message, error) {
	requestID := strings.TrimSpace(in.RequestID)
	if requestID != "" && in.FromRoleID > 0 {
		if existing, ok, err := m.repo.FindByRequestID(ctx, in.FromRoleID, requestID); err != nil {
			return nil, err
		} else if ok {
			return existing, nil
		}
	}
	content := strings.TrimSpace(in.Content)
	if content == "" {
		return nil, ErrContentEmpty
	}
	if utf8.RuneCountInString(content) > m.maxContentLen {
		return nil, ErrContentTooLong
	}
	if in.FromRoleID <= 0 {
		return nil, fmt.Errorf("sender role required")
	}

	msg := &model.Message{
		Channel:    in.Channel,
		FromRoleID: in.FromRoleID,
		FromName:   in.FromName,
		FromLevel:  in.FromLevel,
		Content:    content,
		RequestID:  requestID,
		CreatedAt:  time.Now(),
	}
	delivery := model.Delivery{Exclude: in.FromRoleID}

	switch in.Channel {
	case model.ChannelWorld:
		delivery.All = true
	case model.ChannelGuild:
		guildID, err := m.repo.GuildOf(ctx, in.FromRoleID)
		if err != nil {
			return nil, err
		}
		if guildID == 0 {
			return nil, ErrNotInGuild
		}
		msg.GuildID = guildID
		members, err := m.repo.RoomMembers(ctx, guildID)
		if err != nil {
			return nil, err
		}
		delivery.RoleIDs = excludeRole(members, in.FromRoleID)
	case model.ChannelPrivate:
		if in.ToRoleID <= 0 || in.ToRoleID == in.FromRoleID {
			return nil, ErrPrivateTarget
		}
		msg.ToRoleID = in.ToRoleID
		msg.ConvID = convID(in.FromRoleID, in.ToRoleID)
		delivery.RoleIDs = []int64{in.ToRoleID}
	default:
		return nil, ErrInvalidChannel
	}

	seq, err := m.repo.NextSeq(ctx)
	if err != nil {
		return nil, err
	}
	msg.Seq = seq
	if err := m.repo.Append(ctx, msg); err != nil {
		// 并发同 request_id：唯一索引冲突后回读先写成功的消息，避免重复推送。
		if errors.Is(err, repo.ErrDuplicateRequest) && requestID != "" {
			if existing, ok, ferr := m.repo.FindByRequestID(ctx, in.FromRoleID, requestID); ferr == nil && ok {
				return existing, nil
			}
		}
		return nil, err
	}
	if m.notifier != nil {
		m.notifier.Push(msg, delivery)
	}
	log.Infof("chat send seq=%d channel=%d from=%d guild=%d to=%d",
		msg.Seq, msg.Channel, msg.FromRoleID, msg.GuildID, msg.ToRoleID)
	return msg, nil
}

// History 拉取历史并推进已读索引
func (m *ChatManager) History(ctx context.Context, roleID int64, in model.HistoryInput) (*model.HistoryResult, error) {
	guildID, conv, channelID, err := m.channelScope(ctx, roleID, in.Channel, in.PeerRoleID)
	if err != nil {
		return nil, err
	}
	read, err := m.repo.ReadSeq(ctx, roleID, in.Channel, channelID)
	if err != nil {
		return nil, err
	}
	limit := in.Limit
	if limit <= 0 {
		limit = m.defaultHistory
	}
	if limit > m.maxHistory {
		limit = m.maxHistory
	}
	after := in.AfterSeq
	if after < 0 {
		after = 0
	}
	msgs, err := m.repo.History(ctx, in.Channel, guildID, conv, after, limit)
	if err != nil {
		return nil, err
	}
	if len(msgs) > 0 {
		last := msgs[len(msgs)-1].Seq
		if last > read {
			if err := m.repo.AdvanceRead(ctx, roleID, in.Channel, channelID, last); err != nil {
				return nil, err
			}
			read = last
		}
	}
	return &model.HistoryResult{Messages: msgs, ReadSeq: read}, nil
}

// Read 显式推进已读索引（不回退）
func (m *ChatManager) Read(ctx context.Context, roleID int64, channel model.Channel, peerRoleID, seq int64) (int64, error) {
	_, _, channelID, err := m.channelScope(ctx, roleID, channel, peerRoleID)
	if err != nil {
		return 0, err
	}
	if seq < 0 {
		return 0, fmt.Errorf("chat read seq must be >= 0")
	}
	if err := m.repo.AdvanceRead(ctx, roleID, channel, channelID, seq); err != nil {
		return 0, err
	}
	return m.repo.ReadSeq(ctx, roleID, channel, channelID)
}

// SyncGuild 同步角色公会房间；version 驱动幂等，旧版本返回 applied=false
func (m *ChatManager) SyncGuild(ctx context.Context, roleID, oldGuildID, newGuildID int64, version uint64) (bool, error) {
	if roleID <= 0 {
		return false, fmt.Errorf("role_id required")
	}
	// old=0 常见于登录/chat 重连补同步：以 chat 已知归属作为旧房间清理依据，
	// 这样 new=0（已退会）也能清掉 chat 侧的陈旧房间成员。
	if oldGuildID == 0 {
		cur, err := m.repo.GuildOf(ctx, roleID)
		if err != nil {
			return false, err
		}
		if cur != 0 && cur != newGuildID {
			oldGuildID = cur
		}
	}
	return m.repo.SyncGuild(ctx, roleID, oldGuildID, newGuildID, version)
}

// channelScope 解析频道作用域：guildID / 私聊 conv / 读索引 channel_id
func (m *ChatManager) channelScope(ctx context.Context, roleID int64, channel model.Channel, peerRoleID int64) (int64, string, int64, error) {
	switch channel {
	case model.ChannelWorld:
		return 0, "", 0, nil
	case model.ChannelGuild:
		guildID, err := m.repo.GuildOf(ctx, roleID)
		if err != nil {
			return 0, "", 0, err
		}
		if guildID == 0 {
			return 0, "", 0, ErrNotInGuild
		}
		return guildID, "", guildID, nil
	case model.ChannelPrivate:
		if peerRoleID <= 0 || peerRoleID == roleID {
			return 0, "", 0, ErrPrivateTarget
		}
		return 0, convID(roleID, peerRoleID), peerRoleID, nil
	default:
		return 0, "", 0, ErrInvalidChannel
	}
}

func convID(a, b int64) string {
	if a > b {
		a, b = b, a
	}
	return fmt.Sprintf("%d:%d", a, b)
}

func excludeRole(ids []int64, roleID int64) []int64 {
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id != roleID {
			out = append(out, id)
		}
	}
	return out
}
