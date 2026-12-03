package main

import (
	"flag"

	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/net"
)

func main() {
	cfgPath := flag.String("config", "config/gate.yaml", "配置文件路径")
	flag.Parse()

	cfg, err := config.LoadGate(*cfgPath)
	if err != nil {
		gateLog.Fatalf("load config: %v", err)
	}

	// 优雅下线：SIGINT/SIGTERM → ctx 取消 → 事件循环退出 → 注销注册
	ctx, stop := net.SignalContext()
	defer stop()

	// 初始化（事件队列 + zap 日志 + 注册中心）
	if err := net.Init(net.InitOptions{
		LogLevel:   cfg.LogLevel,
		Service:    "gate",
		ServerID:   cfg.ServerID,
		InstanceID: cfg.GateID,
		Logging:    cfg.Log,
		Registry:   cfg.Registry,
		Metrics:    cfg.Metrics,
	}); err != nil {
		gateLog.Fatalf("init: %v", err)
	}
	defer logx.Close()
	defer net.CloseRegistry()
	defer net.CloseMetrics()

	// 装配并运行（内部阻塞在事件循环，ctx 取消后返回）
	if err := run(ctx, cfg); err != nil {
		gateLog.Fatalf("gate: %v", err)
	}
}
