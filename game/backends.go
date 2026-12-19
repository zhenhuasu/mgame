package main

import (
	"context"
	"fmt"
	"time"

	"github.com/zhenhuasu/mgame/chat/link"
	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/discover"
	"github.com/zhenhuasu/mgame/core/mq/nats"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/registry"
	activityclient "github.com/zhenhuasu/mgame/game/client/activity"
	"github.com/zhenhuasu/mgame/game/client/chat"
	"github.com/zhenhuasu/mgame/game/client/guild"
	mailclient "github.com/zhenhuasu/mgame/game/client/mail"
	payclient "github.com/zhenhuasu/mgame/game/client/pay"
	"github.com/zhenhuasu/mgame/game/client/rank"
	worldclient "github.com/zhenhuasu/mgame/game/client/world"
	"github.com/zhenhuasu/mgame/game/handler"
)

func newDiscovery(reg registry.Registry, service, serverID string, fallback []string) discover.Discovery {
	d := discover.Static(fallback)
	if reg != nil {
		return discover.NewRegistry(reg, service, serverID, d)
	}
	return d
}

// newBackendDeps 装配后端连接；MQ 模式在启动阶段建立 NATS 连接并返回关闭函数。
func newBackendDeps(ctx context.Context, cfg *config.Game) (handler.BackendDeps, func(), error) {
	reg := net.Registry()
	gpool := guild.New(cfg.GameID, cfg.ServerID, cfg.GuildSecret,
		newDiscovery(reg, registry.ServiceGuild, cfg.ServerID, cfg.GuildServers))
	rpool := rank.New(cfg.GameID, cfg.ServerID, cfg.RankSecret,
		newDiscovery(reg, registry.ServiceRank, cfg.ServerID, cfg.RankServers))
	var cpool handler.ChatBackend
	closeChat := func() {}
	if cfg.ChatTransport == config.ChatTransportMQ {
		conn, err := nats.Open(ctx, nats.Options{Config: cfg.MQ, Queue: net.Queue()})
		if err != nil {
			return handler.BackendDeps{}, nil, fmt.Errorf("open chat mq: %w", err)
		}
		if conn == nil {
			return handler.BackendDeps{}, nil, fmt.Errorf("chatTransport=mq requires mq.enabled and mq.addrs")
		}
		topo := link.New(cfg.MQ.Prefix, cfg.ServerID, cfg.ChatSecret, cfg.MQ.StreamReplicas).
			WithStreamLimits(cfg.MQ.StreamMaxBytes,
				time.Duration(cfg.MQ.PushMaxAgeMs)*time.Millisecond,
				time.Duration(cfg.MQ.GuildMaxAgeMs)*time.Millisecond)
		cpool = chat.NewMQ(conn, topo, time.Duration(cfg.MQ.RequestTimeoutMs)*time.Millisecond)
		closeChat = func() { _ = conn.Close() }
	} else {
		cpool = chat.New(cfg.GameID, cfg.ServerID, cfg.ChatSecret,
			newDiscovery(reg, registry.ServiceChat, cfg.ServerID, cfg.ChatServers))
	}
	mpool := mailclient.New(cfg.GameID, cfg.ServerID, cfg.MailSecret,
		newDiscovery(reg, registry.ServiceMail, cfg.ServerID, cfg.MailServers))
	apool := activityclient.New(cfg.GameID, cfg.ServerID, cfg.ActivitySecret, cfg.Index, cfg.ServerOpenAtTime,
		newDiscovery(reg, registry.ServiceActivity, cfg.ServerID, cfg.ActivityServers))
	ppool := payclient.New(cfg.GameID, cfg.ServerID, cfg.PaySecret,
		newDiscovery(reg, registry.ServicePay, cfg.ServerID, cfg.PayServers))
	wpool := worldclient.New(cfg.GameID, cfg.ServerID, cfg.WorldSecret,
		newDiscovery(reg, registry.ServiceWorld, cfg.ServerID, cfg.WorldServers))

	return handler.BackendDeps{
		Guild:    gpool,
		Rank:     rpool,
		Chat:     cpool,
		Mail:     mpool,
		Activity: apool,
		Pay:      ppool,
		World:    wpool,
	}, closeChat, nil
}
