package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/zhenhuasu/mgame/activity/handler"
	"github.com/zhenhuasu/mgame/activity/model"
	"github.com/zhenhuasu/mgame/activity/network"
	"github.com/zhenhuasu/mgame/activity/service"
	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/net"
)

func main() {
	cfgPath := flag.String("config", "config/activity.yaml", "配置文件路径")
	flag.Parse()

	cfg, err := config.LoadActivity(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	defs, err := buildDefs(cfg)
	if err != nil {
		log.Fatalf("build activities: %v", err)
	}

	ctx, stop := net.SignalContext()
	defer stop()

	if err := net.Init(net.InitOptions{
		LogLevel: cfg.LogLevel,
		LogNames: []string{"tcp", "activity", "svc", "discover", "scheduler"},
		Registry: cfg.Registry,
	}); err != nil {
		log.Fatalf("init: %v", err)
	}
	defer net.CloseRegistry()

	mgr := service.New(defs)
	h := handler.New(mgr, cfg.ActivitySecret)
	mgr.SetNotifier(h)
	go watchReload(ctx, *cfgPath, mgr)

	if err := network.Listen(ctx, cfg, h, mgr); err != nil {
		log.Fatalf("activity: %v", err)
	}
}

func buildDefs(cfg *config.Activity) ([]model.Definition, error) {
	out := make([]model.Definition, 0, len(cfg.Data.Activities))
	for _, a := range cfg.Data.Activities {
		start, err := time.Parse(time.RFC3339, a.StartAt)
		if err != nil {
			return nil, err
		}
		end, err := time.Parse(time.RFC3339, a.EndAt)
		if err != nil {
			return nil, err
		}
		rewards := make([]model.Reward, 0, len(a.Rewards))
		for _, r := range a.Rewards {
			rewards = append(rewards, model.Reward{Type: r.Type, ID: r.ID, Count: r.Count})
		}
		out = append(out, model.Definition{
			ID:            a.ID,
			Name:          a.Name,
			Desc:          a.Desc,
			StartAt:       start,
			EndAt:         end,
			ConditionType: a.ConditionType,
			Target:        a.Target,
			Rewards:       rewards,
		})
	}
	return out, nil
}

func watchReload(ctx context.Context, path string, mgr *service.Manager) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGHUP)
	defer signal.Stop(ch)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ch:
			cfg, err := config.LoadActivity(path)
			if err != nil {
				log.Printf("reload activity config: %v", err)
				continue
			}
			defs, err := buildDefs(cfg)
			if err != nil {
				log.Printf("rebuild activities: %v", err)
				continue
			}
			net.Post(func() { mgr.Replace(defs) })
			log.Printf("activity config reloaded")
		}
	}
}
