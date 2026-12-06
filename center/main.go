package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/metrics"
)

func main() {
	cfgPath := flag.String("config", "config/center.yaml", "config file")
	flag.Parse()

	cfg, err := config.LoadCenter(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		os.Exit(1)
	}
	if err := initLog(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "init log: %v\n", err)
		os.Exit(1)
	}
	defer logx.Close()

	if err := metrics.Init(metrics.Options{
		Enabled: cfg.Metrics.Enabled,
		Listen:  cfg.Metrics.Listen,
		Path:    cfg.Metrics.Path,
	}); err != nil {
		logx.New("center").Errorf("init metrics: %v", err)
		os.Exit(1)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = metrics.Close(ctx)
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, cfg); err != nil {
		logx.New("center").Errorf("center exited: %v", err)
		os.Exit(1)
	}
	logx.New("center").Infof("center stopped")
}

func initLog(cfg *config.Center) error {
	return logx.Init(logx.Options{
		Service:  "center",
		ServerID: cfg.ServerID,
		Instance: cfg.CenterID,
		Level:    cfg.LogLevel,
		Format:   cfg.Log.Format,
		File: logx.FileOptions{
			Enabled:    cfg.Log.File.Enabled,
			Path:       cfg.Log.File.Path,
			MaxSizeMB:  cfg.Log.File.MaxSizeMB,
			MaxBackups: cfg.Log.File.MaxBackups,
			MaxAgeDays: cfg.Log.File.MaxAgeDays,
			Compress:   cfg.Log.File.Compress,
		},
		Loki: logx.LokiOptions{
			Enabled:       cfg.Log.Loki.Enabled,
			URL:           cfg.Log.Loki.URL,
			Labels:        cfg.Log.Loki.Labels,
			BatchSize:     cfg.Log.Loki.BatchSize,
			FlushInterval: time.Duration(cfg.Log.Loki.FlushIntervalMs) * time.Millisecond,
			Timeout:       time.Duration(cfg.Log.Loki.TimeoutMs) * time.Millisecond,
			MaxRetries:    cfg.Log.Loki.MaxRetries,
		},
	})
}
