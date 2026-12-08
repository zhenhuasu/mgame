package network

import (
	"context"

	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/registry"
	"github.com/zhenhuasu/mgame/pay/handler"
)

var log = logx.New("pay.network")

func Listen(ctx context.Context, cfg *config.Pay, h *handler.Handler) error {
	h.Register()

	net.Listen(net.Options{Name: "pay", Addr: cfg.Listen})

	r, err := net.RegisterSelf(ctx, registry.Instance{
		Service:  registry.ServicePay,
		ServerID: cfg.ServerID,
		ID:       cfg.PayID,
		Addr:     cfg.Advertise,
		Meta:     map[string]string{"listen": cfg.Listen, "http": cfg.HTTPListen},
	})
	if err != nil {
		log.Warnf("register pay self failed: %v", err)
	} else {
		defer r.Close()
	}

	log.Infof("pay listening %s id=%s advertise=%s", cfg.Listen, cfg.PayID, cfg.Advertise)
	net.RunContext(ctx)
	return nil
}
