package main

import (
	"context"
	"flag"
	"strconv"
	"time"

	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/discover"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/redis"
	"github.com/zhenhuasu/mgame/core/registry"
	activityclient "github.com/zhenhuasu/mgame/game/client/activity"
	"github.com/zhenhuasu/mgame/game/client/chat"
	"github.com/zhenhuasu/mgame/game/client/guild"
	mailclient "github.com/zhenhuasu/mgame/game/client/mail"
	"github.com/zhenhuasu/mgame/game/client/rank"
	"github.com/zhenhuasu/mgame/game/handler"
	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/network"
	"github.com/zhenhuasu/mgame/game/repo"
	"github.com/zhenhuasu/mgame/game/service"
)

var log = logx.New("game")

func main() {
	cfgPath := flag.String("config", "config/game.yaml", "配置文件路径")
	flag.Parse()

	cfg, err := config.LoadGame(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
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

	mgr := service.NewUserManager(stored, service.NewRoleIDGen(rdb, ""), cfg.User.AutoCreateRole,
		service.RoleRules{
			ExpBase:       cfg.Role.ExpBase,
			PowerPerLevel: cfg.Role.PowerPerLevel,
			MaxLevel:      cfg.Role.MaxLevel,
		})

	// 任务引擎：定义来自配置，条件类型非法时启动失败
	taskDefs := make([]service.TaskDef, 0, len(cfg.Task.Tasks))
	for _, t := range cfg.Task.Tasks {
		rewards := make([]model.TaskReward, 0, len(t.Rewards))
		for _, r := range t.Rewards {
			rt, ok := service.ParseRewardType(r.Type)
			if !ok {
				log.Fatalf("task %q unsupported reward type %q", t.ID, r.Type)
			}
			rewards = append(rewards, model.TaskReward{Type: rt, ID: r.ID, Count: r.Count})
		}
		taskDefs = append(taskDefs, service.TaskDef{
			ID:            t.ID,
			Name:          t.Name,
			Desc:          t.Desc,
			ConditionType: t.Condition.Type,
			Target:        t.Condition.Target,
			Rewards:       rewards,
			PrevTaskID:    t.PrevTaskID,
		})
	}
	taskEngine, err := service.NewTaskEngine(taskDefs)
	if err != nil {
		log.Fatalf("task engine: %v", err)
	}
	mgr.SetTaskEngine(taskEngine)

	// 道具引擎：定义来自配置，效果类型非法时启动失败
	itemDefs := make([]service.ItemDef, 0, len(cfg.Item.Items))
	for _, it := range cfg.Item.Items {
		itemDefs = append(itemDefs, service.ItemDef{
			ID:          it.ID,
			Name:        it.Name,
			Desc:        it.Desc,
			Type:        it.Type,
			Usable:      it.Usable,
			EffectType:  it.EffectType,
			EffectValue: it.EffectValue,
		})
	}
	itemEngine, err := service.NewItemEngine(itemDefs, service.NewExpItemEffect(mgr.GainExp))
	if err != nil {
		log.Fatalf("item engine: %v", err)
	}
	mgr.SetItemEngine(itemEngine)
	mgr.SetTaskRewardGranter(mgr)
	mgr.SetActivityEngine(service.NewActivityEngine())

	// guild 连接池：registry 启用时按注册中心发现 guild，否则静态 GuildServers
	var gdis discover.Discovery = discover.Static(cfg.GuildServers)
	if reg := net.Registry(); reg != nil {
		gdis = discover.NewRegistry(reg, registry.ServiceGuild, cfg.ServerID, gdis)
	}
	guild.SetSecret(cfg.GuildSecret)
	gpool := guild.New(cfg.GameID, cfg.ServerID, gdis)

	var rdis discover.Discovery = discover.Static(cfg.RankServers)
	if reg := net.Registry(); reg != nil {
		rdis = discover.NewRegistry(reg, registry.ServiceRank, cfg.ServerID, rdis)
	}
	rank.SetSecret(cfg.RankSecret)
	rpool := rank.New(cfg.GameID, cfg.ServerID, rdis)

	var cdis discover.Discovery = discover.Static(cfg.ChatServers)
	if reg := net.Registry(); reg != nil {
		cdis = discover.NewRegistry(reg, registry.ServiceChat, cfg.ServerID, cdis)
	}
	chat.SetSecret(cfg.ChatSecret)
	cpool := chat.New(cfg.GameID, cfg.ServerID, cdis)

	var mdis discover.Discovery = discover.Static(cfg.MailServers)
	if reg := net.Registry(); reg != nil {
		mdis = discover.NewRegistry(reg, registry.ServiceMail, cfg.ServerID, mdis)
	}
	mailclient.SetSecret(cfg.MailSecret)
	mpool := mailclient.New(cfg.GameID, cfg.ServerID, mdis)

	var adis discover.Discovery = discover.Static(cfg.ActivityServers)
	if reg := net.Registry(); reg != nil {
		adis = discover.NewRegistry(reg, registry.ServiceActivity, cfg.ServerID, adis)
	}
	activityclient.SetSecret(cfg.ActivitySecret)
	apool := activityclient.New(cfg.GameID, cfg.ServerID, cfg.Index, cfg.ServerOpenAtTime, adis)

	h := handler.New(mgr, cfg.GateSecret, cfg.ServerID, gpool, rpool, cpool, mpool)
	mgr.SetProgressNotifier(h)
	mgr.SetTaskNotifier(h)
	gpool.SetForwarder(h)
	rpool.SetForwarder(h)
	cpool.SetForwarder(h)
	cpool.SetResync(h.ResyncChatGuild)
	mpool.SetForwarder(h)
	apool.SetForwarder(h)
	gpool.Start(ctx)
	rpool.Start(ctx)
	cpool.Start(ctx)
	mpool.Start(ctx)
	apool.Start(ctx)

	// 监听 gate 连入（内部阻塞在事件循环，ctx 取消后返回）
	if err := network.Listen(ctx, cfg, h); err != nil {
		log.Fatalf("game: %v", err)
	}
}
