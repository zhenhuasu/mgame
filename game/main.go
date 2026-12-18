package main

import (
	"context"
	"flag"
	"strconv"
	"time"

	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/redis"
	"github.com/zhenhuasu/mgame/game/handler"
	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/network"
	"github.com/zhenhuasu/mgame/game/repo"
	"github.com/zhenhuasu/mgame/game/service"
	"github.com/zhenhuasu/mgame/gamedata"
)

var log = logx.New("game")

func main() {
	cfgPath := flag.String("config", "config/game.yaml", "配置文件路径")
	flag.Parse()

	cfg, err := config.LoadGame(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	loaded, err := gamedata.LoadAll(cfg.Data.Dir)
	if err != nil {
		log.Fatalf("load data: %v", err)
	}

	// 优雅下线：SIGINT/SIGTERM → ctx 取消 → 事件循环退出 → 注销注册
	ctx, stop := net.SignalContext()
	defer stop()

	// 初始化（事件队列 + zap 日志 + 注册中心）
	if err := net.Init(net.InitOptions{
		LogLevel:   cfg.LogLevel,
		Service:    "game",
		ServerID:   cfg.ServerID,
		InstanceID: cfg.GameID,
		Logging:    cfg.Log,
		Fields:     map[string]string{"index": strconv.Itoa(int(cfg.Index))},
		Registry:   cfg.Registry,
		Metrics:    cfg.Metrics,
	}); err != nil {
		log.Fatalf("init: %v", err)
	}
	defer logx.Close()
	defer net.CloseRegistry()
	defer net.CloseMetrics()

	// MongoDB：user/role 唯一持久层，连不上直接启动失败
	mcli, err := mongo.Open(ctx, cfg.Mongo)
	if err != nil {
		log.Fatalf("mongo: %v", err)
	}
	defer func() {
		dctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = mcli.Close(dctx)
	}()

	// Redis：读缓存 + 全局 roleId 自增，连不上直接启动失败
	rdb, err := redis.New(cfg.Redis)
	if err != nil {
		log.Fatalf("redis: %v", err)
	}
	defer rdb.Close()

	// 仓储：Mongo 持久 + Redis 读缓存装饰
	r := repo.NewMongo(mcli.Database())
	cctx, ccancel := context.WithTimeout(ctx, 5*time.Second)
	if err := r.EnsureIndexes(cctx); err != nil {
		ccancel()
		log.Fatalf("ensure indexes: %v", err)
	}
	ccancel()
	stored := repo.NewCached(r, rdb, cfg.User.Prefix, time.Duration(cfg.User.TTL)*time.Second)

	mgr := service.NewUserManager(service.NewRepos(stored), service.NewRoleIDGen(rdb, ""), cfg.User.AutoCreateRole,
		service.RoleRules{
			ExpBase:       cfg.Role.ExpBase,
			PowerPerLevel: cfg.Role.PowerPerLevel,
			MaxLevel:      cfg.Role.MaxLevel,
		})

	// 任务/道具引擎：定义来自 Excel 生成的 protobuf 数据，非法条件/效果启动失败
	taskEngine, itemEngine, err := buildEngines(loaded, mgr)
	if err != nil {
		log.Fatalf("build engines: %v", err)
	}
	mgr.SetTaskEngine(taskEngine)
	mgr.SetItemEngine(itemEngine)
	mgr.SetTaskRewardGranter(mgr)
	mgr.SetActivityEngine(service.NewActivityEngine())

	backendDeps, closeBackends, err := newBackendDeps(ctx, cfg)
	if err != nil {
		log.Fatalf("backends: %v", err)
	}
	defer closeBackends()

	h := handler.New(handler.Deps{
		Manager:    mgr,
		GateSecret: cfg.GateSecret,
		ServerID:   cfg.ServerID,
		Backends:   backendDeps,
	})
	mgr.SetProgressNotifier(h)
	mgr.SetTaskNotifier(h)
	go watchDataReload(ctx, cfg.Data.Dir, mgr)
	h.SetForwarder()
	if err := h.Start(ctx); err != nil {
		log.Fatalf("start backends: %v", err)
	}

	// 监听 gate 连入（内部阻塞在事件循环，ctx 取消后返回）
	if err := network.Listen(ctx, cfg, h); err != nil {
		log.Fatalf("game: %v", err)
	}
}

func startingWorldUnits(in []config.WorldUnitConfig) []model.RoleWorldUnit {
	out := make([]model.RoleWorldUnit, 0, len(in))
	for _, u := range in {
		if u.UnitID > 0 && u.Count > 0 {
			out = append(out, model.RoleWorldUnit{UnitID: u.UnitID, Count: u.Count})
		}
	}
	return out
}
