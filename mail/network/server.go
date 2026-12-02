package network

import (
	"context"

	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/registry"
	"github.com/zhenhuasu/mgame/mail/handler"
)

var log = logx.New("mail.network")

// Listen 注册 handler、监听发送方连入并注册到服务中心
func Listen(ctx context.Context, cfg *config.Mail, h *handler.Handler) error {
	h.Register()

	net.Listen(net.Options{
		Name: "mail",
		Addr: cfg.Listen,
	})

	r, err := net.RegisterSelf(ctx, registry.Instance{
		Service:  registry.ServiceMail,
		ServerID: cfg.ServerID,
		ID:       cfg.MailID,
		Addr:     cfg.Advertise,
		Meta:     map[string]string{"listen": cfg.Listen},
	})
	if err != nil {
		log.Warnf("register mail self failed: %v", err)
	} else {
		defer r.Close()
	}

	log.Infof("mail listening %s id=%s advertise=%s", cfg.Listen, cfg.MailID, cfg.Advertise)

	net.RunContext(ctx)
	return nil
}
