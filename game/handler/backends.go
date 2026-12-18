package handler

import (
	"context"
	"fmt"

	activityclient "github.com/zhenhuasu/mgame/game/client/activity"
	"github.com/zhenhuasu/mgame/game/client/chat"
	"github.com/zhenhuasu/mgame/game/client/guild"
	mailclient "github.com/zhenhuasu/mgame/game/client/mail"
	payclient "github.com/zhenhuasu/mgame/game/client/pay"
	"github.com/zhenhuasu/mgame/game/client/rank"
	worldclient "github.com/zhenhuasu/mgame/game/client/world"
	"github.com/zhenhuasu/mgame/game/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

// GuildBackend game→guild 连接池生命周期与发送接口。
type GuildBackend interface {
	GuildSender
	Start(context.Context)
	SetForwarder(guild.Forwarder)
}

// RankBackend game→rank 连接池生命周期与更新接口。
type RankBackend interface {
	RankSender
	Start(context.Context)
	SetForwarder(rank.Forwarder)
}

// ChatBackend game→chat 生命周期与发送接口（MQ 启动可能失败，需 fail-fast）。
type ChatBackend interface {
	ChatSender
	Start(context.Context) error
	SetForwarder(chat.Forwarder)
	SetResync(func())
}

// MailBackend game→mail 连接池生命周期与发送接口。
type MailBackend interface {
	MailSender
	Start(context.Context)
	SetForwarder(mailclient.Forwarder)
}

// ActivityBackend game→activity 连接池生命周期接口。
type ActivityBackend interface {
	Start(context.Context)
	SetForwarder(activityclient.Forwarder)
}

// PayBackend game→pay 连接池生命周期与发送接口。
type PayBackend interface {
	PaySender
	Start(context.Context)
	SetForwarder(payclient.Forwarder)
}

// WorldBackend game→world 连接池生命周期与发送接口。
type WorldBackend interface {
	Send(*pb.Transmit) bool
	SyncRole(int64, *model.Role) bool
	SyncGuild(roleID, oldGuildID, newGuildID int64, event, remaining int32) bool
	Start(context.Context)
	SetForwarder(worldclient.Forwarder)
	SetResync(func())
}

// SetForwarder 注入全部后端连接池的下行回调，须在 Start 之前调用。
func (h *Handler) SetForwarder() {
	if h.guild != nil {
		h.guild.SetForwarder(h)
	}
	if h.rank != nil {
		h.rank.SetForwarder(h)
	}
	if h.chat != nil {
		h.chat.SetForwarder(h)
		h.chat.SetResync(h.ResyncChatGuild)
	}
	if h.mail != nil {
		h.mail.SetForwarder(h)
	}
	if h.activity != nil {
		h.activity.SetForwarder(h)
	}
	if h.pay != nil {
		h.pay.SetForwarder(h)
	}
	if h.world != nil {
		h.world.SetForwarder(h)
		h.world.SetResync(h.ResyncWorldCities)
	}
}

// Start 启动全部后端连接池并注册对应协议；chat MQ 启动失败返回错误由 main fail-fast。
func (h *Handler) Start(ctx context.Context) error {
	if h.guild != nil {
		h.guild.Start(ctx)
	}
	if h.rank != nil {
		h.rank.Start(ctx)
	}
	if h.chat != nil {
		if err := h.chat.Start(ctx); err != nil {
			return fmt.Errorf("start chat backend: %w", err)
		}
	}
	if h.mail != nil {
		h.mail.Start(ctx)
	}
	if h.activity != nil {
		h.activity.Start(ctx)
	}
	if h.pay != nil {
		h.pay.Start(ctx)
	}
	if h.world != nil {
		h.world.Start(ctx)
	}
	return nil
}
