package main

import (
	"context"
	"time"

	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/discover"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/registry"
	backendgame "github.com/zhenhuasu/mgame/gate/backend/game"
	backendrank "github.com/zhenhuasu/mgame/gate/backend/rank"
	"github.com/zhenhuasu/mgame/gate/frontend"
	"github.com/zhenhuasu/mgame/gate/session"
)

// gateLog 本包日志
var gateLog = logx.New("gate")

// run 装配 gate：鉴权注入 → 登录态 → 后端连接池 → 前端监听 → 注册自身 → 事件循环。
// 阻塞至 ctx 取消（SIGINT/SIGTERM 优雅下线）。
func run(ctx context.Context, cfg *config.Gate) error {
	// 鉴权：前端 token 校验器 + 后端内网共享密钥
	frontend.Configure(cfg.Auth)
	backendgame.SetSecret(cfg.GateSecret)
	backendrank.SetSecret(cfg.RankSecret)

	// 客户端登录态（frontend 维护，backend 回投时查询）
	mgr := session.New(time.Duration(cfg.Auth.TokenTTL) * time.Second)

	reg := net.Registry()
	if reg == nil {
		gateLog.Warnf("registry disabled: gate will not be discoverable by center")
	}

	// 后端连接池：registry 启用时按注册中心发现 game，否则静态 GameServers
	var dis discover.Discovery = discover.Static(cfg.GameServers)
	if reg != nil {
		dis = discover.NewRegistry(reg, registry.ServiceGame, cfg.ServerID, dis)
	}
	pool := backendgame.New(cfg.GateID, cfg.ServerID, dis, mgr)
	pool.Start(ctx)

	// rank 连接池：registry 启用时按注册中心发现 rank，否则静态 RankServers
	var rdis discover.Discovery = discover.Static(cfg.RankServers)
	if reg != nil {
		rdis = discover.NewRegistry(reg, registry.ServiceRank, cfg.ServerID, rdis)
	}
	rpool := backendrank.New(cfg.GateID, cfg.ServerID, rdis)
	rpool.Start(ctx)

	// 前端：注册客户端处理函数并起 ws 监听
	srv := frontend.New(cfg, mgr, pool, rpool)
	if err := srv.Start(); err != nil {
		return err
	}

	// 启动后注册自身（未启用注册中心时为 no-op；失败不致命）
	r, err := net.RegisterSelf(ctx, registry.Instance{
		Service:  registry.ServiceGate,
		ServerID: cfg.ServerID,
		ID:       cfg.GateID,
		Addr:     cfg.PublicURL(),
		Meta: map[string]string{
			"protocol":    cfg.Protocol,
			"path":        cfg.Path,
			"server_name": cfg.ServerName,
		},
	})
	if err != nil {
		gateLog.Warnf("register gate self failed: %v", err)
	} else {
		defer r.Close()
		if reg != nil {
			gateLog.Infof("gate registered service=%s id=%s addr=%s", registry.ServiceGate, cfg.GateID, cfg.PublicURL())
		}
	}

	gateLog.Infof("gate listening %s (protocol=%s) gateId=%s games=%v", cfg.Addr(), cfg.Protocol, cfg.GateID, cfg.GameServers)

	// 事件循环：ctx 取消后返回，随后 defer 注销注册
	net.RunContext(ctx)
	return nil
}
