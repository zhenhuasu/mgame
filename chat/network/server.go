package network

import (
	"context"

	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/chat/handler"
	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/registry"
)

var log = logx.New("chat.network")

// Listen 注册 handler、监听 game 连入并注册到服务中心
func Listen(ctx context.Context, cfg *config.Chat, h *handler.Handler) error {
	h.Register()

	net.Listen(net.Options{
		Name: "chat",
		Addr: cfg.Listen,
	})

	r, err := net.RegisterSelf(ctx, registry.Instance{
		Service:  registry.ServiceChat,
		ServerID: cfg.ServerID,
		ID:       cfg.ChatID,
		Addr:     cfg.Advertise,
		Meta:     map[string]string{"listen": cfg.Listen},
	})
	if err != nil {
		log.Warnf("register chat self failed: %v", err)
	} else {
		defer r.Close()
	}

	log.Infof("chat listening %s id=%s advertise=%s", cfg.Listen, cfg.ChatID, cfg.Advertise)

	net.RunContext(ctx)
	return nil
}
