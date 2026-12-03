package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/zhenhuasu/mgame/activity/handler"
	"github.com/zhenhuasu/mgame/activity/model"
	"github.com/zhenhuasu/mgame/activity/network"
	"github.com/zhenhuasu/mgame/activity/service"
	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/net"
)

var log = logx.New("activity")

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
	go watchReload(ctx, *cfgPath, mgr)

	if err := network.Listen(ctx, cfg, h, mgr); err != nil {
		log.Fatalf("activity: %v", err)
	}
}

func buildDefs(cfg *config.Activity) ([]model.Definition, error) {
	out := make([]model.Definition, 0, len(cfg.Data.Activities))
	for _, a := range cfg.Data.Activities {
		sc, err := a.EffectiveSchedule()
		if err != nil {
			return nil, err
		}
		sched := model.Schedule{
			Type:          model.ScheduleType(sc.Type),
			AfterOpenDays: sc.AfterOpenDays,
			StartWeekday:  sc.StartWeekday,
			EndWeekday:    sc.EndWeekday,
			Weekdays:      append([]int(nil), sc.Weekdays...),
			DurationDays:  sc.DurationDays,
			IntervalDays:  sc.IntervalDays,
		}
		var start, end time.Time
		switch sc.Type {
		case "fixed":
			start, err = time.Parse(time.RFC3339, sc.StartAt)
			if err != nil {
				return nil, err
			}
			end, err = time.Parse(time.RFC3339, sc.EndAt)
			if err != nil {
				return nil, err
			}
			sched.StartAt = start
			sched.EndAt = end
		case "weekly_daily":
			sched.StartSecond, err = clockSeconds(sc.StartTime)
			if err != nil {
				return nil, err
			}
			sched.EndSecond, err = clockSeconds(sc.EndTime)
			if err != nil {
				return nil, err
			}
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
			Schedule:      sched,
			ConditionType: a.ConditionType,
			Target:        a.Target,
			Rewards:       rewards,
		})
	}
	return out, nil
}

func clockSeconds(s string) (int, error) {
	t, err := time.Parse("15:04:05", s)
	if err != nil {
		return 0, err
	}
	return t.Hour()*3600 + t.Minute()*60 + t.Second(), nil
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
				log.Infof("reload activity config: %v", err)
				continue
			}
			defs, err := buildDefs(cfg)
			if err != nil {
				log.Infof("rebuild activities: %v", err)
				continue
			}
			net.Post(func() { mgr.Replace(defs) })
			log.Infof("activity config reloaded")
		}
	}
}
