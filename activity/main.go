package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"syscall"

	"github.com/zhenhuasu/mgame/activity/handler"
	"github.com/zhenhuasu/mgame/activity/network"
	"github.com/zhenhuasu/mgame/activity/service"
	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/gamedata"
)

var log = logx.New("activity")

func main() {
	cfgPath := flag.String("config", "config/activity.yaml", "配置文件路径")
	flag.Parse()

	cfg, err := config.LoadActivity(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	loaded, err := gamedata.LoadAll(cfg.Data.Dir)
	if err != nil {
		log.Fatalf("load data: %v", err)
	}
	defs, err := service.Parse(loaded.Activities.All())
	if err != nil {
		log.Fatalf("parse activities: %v", err)
	}

	ctx, stop := net.SignalContext()
	defer stop()

	if err := net.Init(net.InitOptions{
		LogLevel:   cfg.LogLevel,
		Service:    "activity",
		ServerID:   cfg.ServerID,
		InstanceID: cfg.ActivityID,
		Logging:    cfg.Log,
		Registry:   cfg.Registry,
		Metrics:    cfg.Metrics,
	}); err != nil {
		log.Fatalf("init: %v", err)
	}
	defer logx.Close()
	defer net.CloseRegistry()
	defer net.CloseMetrics()

	mgr := service.New(defs)
	h := handler.New(mgr, cfg.ActivitySecret, cfg.ServerID)
	mgr.SetNotifier(h)
	go watchReload(ctx, cfg.Data.Dir, mgr)

	if err := network.Listen(ctx, cfg, h, mgr); err != nil {
		log.Fatalf("activity: %v", err)
	}
}

func watchReload(ctx context.Context, dataDir string, mgr *service.Manager) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGHUP)
	defer signal.Stop(ch)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ch:
			loaded, err := gamedata.LoadAll(dataDir)
			if err != nil {
				log.Infof("reload activities: %v", err)
				continue
			}
			defs, err := service.Parse(loaded.Activities.All())
			if err != nil {
				log.Infof("reload activities: %v", err)
				continue
			}
			net.Post(func() { mgr.Replace(defs) })
			log.Infof("activity data reloaded")
		}
	}
}
