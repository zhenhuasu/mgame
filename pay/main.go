package main

import (
	"flag"

	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/net"
)

var log = logx.New("pay")

func main() {
	cfgPath := flag.String("config", "config/pay.yaml", "配置文件路径")
	flag.Parse()

	cfg, err := config.LoadPay(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	ctx, stop := net.SignalContext()
	defer stop()

	if err := net.Init(net.InitOptions{
		LogLevel:   cfg.LogLevel,
		Service:    "pay",
		ServerID:   cfg.ServerID,
		InstanceID: cfg.PayID,
		Logging:    cfg.Log,
		Registry:   cfg.Registry,
		Metrics:    cfg.Metrics,
	}); err != nil {
		log.Fatalf("init: %v", err)
	}
	defer logx.Close()
	defer net.CloseRegistry()
	defer net.CloseMetrics()

	if err := run(ctx, cfg); err != nil {
		log.Fatalf("pay: %v", err)
	}
}
