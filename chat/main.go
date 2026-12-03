// chat 聊天服务：game 连入，Mongo 存消息/已读索引，Redis 存序号与公会房间。
package main

import (
	"context"
	"flag"
	"time"

	"github.com/zhenhuasu/mgame/chat/handler"
	"github.com/zhenhuasu/mgame/chat/network"
	"github.com/zhenhuasu/mgame/chat/repo"
	"github.com/zhenhuasu/mgame/chat/service"
	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/redis"
)

var log = logx.New("chat")

func main() {
	cfgPath := flag.String("config", "config/chat.yaml", "配置文件路径")
	flag.Parse()

	cfg, err := config.LoadChat(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	ctx, stop := net.SignalContext()
	defer stop()

	if err := net.Init(net.InitOptions{
		LogLevel:   cfg.LogLevel,
		Service:    "chat",
		ServerID:   cfg.ServerID,
		InstanceID: cfg.ChatID,
		Logging:    cfg.Log,
		Registry:   cfg.Registry,
		Metrics:    cfg.Metrics,
	}); err != nil {
		log.Fatalf("init: %v", err)
	}
	defer logx.Close()
	defer net.CloseRegistry()
	defer net.CloseMetrics()

	mcli, err := mongo.Open(ctx, cfg.Mongo)
	if err != nil {
		log.Fatalf("mongo: %v", err)
	}
	defer func() {
		dctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = mcli.Close(dctx)
	}()

	rdb, err := redis.New(cfg.Redis)
	if err != nil {
		log.Fatalf("redis: %v", err)
	}
	defer rdb.Close()

	r := repo.NewMongo(mcli.Database(), rdb, cfg.Chat.Retention())
	cctx, ccancel := context.WithTimeout(ctx, 5*time.Second)
	if err := r.EnsureIndexes(cctx); err != nil {
		ccancel()
		log.Fatalf("ensure indexes: %v", err)
	}
	ccancel()

	mgr := service.NewChatManager(r, cfg.Chat.MaxContentLen, cfg.Chat.DefaultHistory, cfg.Chat.MaxHistory)
	h := handler.New(mgr, cfg.ChatSecret, cfg.ServerID)
	mgr.SetNotifier(h)

	if err := network.Listen(ctx, cfg, h); err != nil {
		log.Fatalf("chat: %v", err)
	}
}
