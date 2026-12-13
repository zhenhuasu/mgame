package network

import (
	"context"

	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/registry"
	"github.com/zhenhuasu/mgame/world/handler"
)

var log = logx.New("world.network")

// Listen 注册 handler、监听 game 连入并注册到服务中心。
func Listen(ctx context.Context, cfg *config.World, h *handler.Handler) error {
	h.Register()

	net.Listen(net.Options{
		Name: "world",
		Addr: cfg.Listen,
	})

	r, err := net.RegisterSelf(ctx, registry.Instance{
		Service:  registry.ServiceWorld,
		ServerID: cfg.ServerID,
		ID:       cfg.WorldIDTag,
		Addr:     cfg.Advertise,
		Meta:     map[string]string{"listen": cfg.Listen},
	})
	if err != nil {
		log.Warnf("register world self failed: %v", err)
	} else {
		defer r.Close()
	}

	log.Infof("world listening %s id=%s advertise=%s", cfg.Listen, cfg.WorldIDTag, cfg.Advertise)
	net.RunContext(ctx)
	return nil
}
