// mail 邮件服务：发送方连入，Mongo 存收件箱/分发任务，Redis 存序号与缓存。
package main

import (
	"context"
	"flag"
	"time"

	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/redis"
	"github.com/zhenhuasu/mgame/mail/handler"
	"github.com/zhenhuasu/mgame/mail/network"
	"github.com/zhenhuasu/mgame/mail/repo"
	"github.com/zhenhuasu/mgame/mail/service"
)

var log = logx.New("mail")

func main() {
	cfgPath := flag.String("config", "config/mail.yaml", "配置文件路径")
	flag.Parse()

	cfg, err := config.LoadMail(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	ctx, stop := net.SignalContext()
	defer stop()

	if err := net.Init(net.InitOptions{
		LogLevel:   cfg.LogLevel,
		Service:    "mail",
		ServerID:   cfg.ServerID,
		InstanceID: cfg.MailID,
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

	r := repo.NewMongo(mcli.Database(), rdb, cfg.Mail.CacheTTLSeconds, cfg.Mail.RolesCollection)
	cctx, ccancel := context.WithTimeout(ctx, 5*time.Second)
	if err := r.EnsureIndexes(cctx); err != nil {
		ccancel()
		log.Fatalf("ensure indexes: %v", err)
	}
	ccancel()

	mgr := service.NewMailManager(r, service.Config{
		MaxTitleLen:       cfg.Mail.MaxTitleLen,
		MaxContentLen:     cfg.Mail.MaxContentLen,
		MaxAttachments:    cfg.Mail.MaxAttachments,
		DefaultPageSize:   cfg.Mail.DefaultPageSize,
		MaxPageSize:       cfg.Mail.MaxPageSize,
		DefaultExpireDays: cfg.Mail.ExpireDays(),
		BatchSize:         cfg.Mail.BatchSize,
		BatchInterval:     time.Duration(cfg.Mail.BatchIntervalMs) * time.Millisecond,
	})
	h := handler.New(mgr, cfg.MailSecret, cfg.ServerID)
	mgr.SetNotifier(h)

	go mgr.RunDistribution(ctx)

	if err := network.Listen(ctx, cfg, h); err != nil {
		log.Fatalf("mail: %v", err)
	}
}
