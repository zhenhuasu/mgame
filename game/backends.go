package main

import (
	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/discover"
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

func newBackendDeps(cfg *config.Game) handler.BackendDeps {
	reg := net.Registry()
	gpool := guild.New(cfg.GameID, cfg.ServerID, cfg.GuildSecret,
		newDiscovery(reg, registry.ServiceGuild, cfg.ServerID, cfg.GuildServers))
	rpool := rank.New(cfg.GameID, cfg.ServerID, cfg.RankSecret,
		newDiscovery(reg, registry.ServiceRank, cfg.ServerID, cfg.RankServers))
	cpool := chat.New(cfg.GameID, cfg.ServerID, cfg.ChatSecret,
		newDiscovery(reg, registry.ServiceChat, cfg.ServerID, cfg.ChatServers))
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
	}
}
