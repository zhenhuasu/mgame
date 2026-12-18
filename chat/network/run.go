package network

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/chat/handler"
	"github.com/zhenhuasu/mgame/chat/link"
	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/mq/nats"
	"github.com/zhenhuasu/mgame/core/net"
)

// Run 按 chatTransport 选择 MQ 或保留的 TCP 降级入口。
func Run(ctx context.Context, cfg *config.Chat, h *handler.Handler) error {
	if cfg.ChatTransport != config.ChatTransportMQ {
		return Listen(ctx, cfg, h)
	}

	conn, err := nats.Open(ctx, nats.Options{Config: cfg.MQ, Queue: net.Queue()})
	if err != nil {
		return err
	}
	if conn == nil {
		return fmt.Errorf("mq unavailable: chatTransport=mq requires mq.enabled and mq.addrs")
	}
	defer conn.Close()

	topo := link.New(cfg.MQ.Prefix, cfg.ServerID, cfg.ChatSecret, cfg.MQ.StreamReplicas)
	if err := h.StartMQ(ctx, conn, topo); err != nil {
		return err
	}
	log.Infof("chat mq listening rpc=%s stream=%s id=%s", topo.RPCSubject(), topo.Stream(), cfg.ChatID)
	net.RunContext(ctx)
	return nil
}
