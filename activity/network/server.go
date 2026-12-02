package network

import (
	"context"

	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/activity/handler"
	"github.com/zhenhuasu/mgame/activity/service"
	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/registry"
)

var log = logx.New("activity.network")

func Listen(ctx context.Context, cfg *config.Activity, h *handler.Handler, mgr *service.Manager) error {
	h.Register()
	if err := mgr.Start(ctx, net.Queue()); err != nil {
		return err
	}
	defer mgr.Stop()

	net.Listen(net.Options{
		Name: "activity",
		Addr: cfg.Listen,
	})

	r, err := net.RegisterSelf(ctx, registry.Instance{
		Service:  registry.ServiceActivity,
		ServerID: cfg.ServerID,
		ID:       cfg.ActivityID,
		Addr:     cfg.Advertise,
		Meta:     map[string]string{"listen": cfg.Listen},
	})
	if err != nil {
		log.Warnf("register activity self failed: %v", err)
	} else {
		defer r.Close()
	}

	log.Infof("activity listening %s id=%s advertise=%s", cfg.Listen, cfg.ActivityID, cfg.Advertise)
	net.RunContext(ctx)
	return nil
}
