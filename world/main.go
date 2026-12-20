// world 大地图服务：game 连入，静态地形确定性生成，动态地块/主城存 Mongo，Redis 做 chunk 热缓存。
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
	"github.com/zhenhuasu/mgame/world/handler"
	"github.com/zhenhuasu/mgame/world/mapgen"
	"github.com/zhenhuasu/mgame/world/network"
	"github.com/zhenhuasu/mgame/world/repo"
	"github.com/zhenhuasu/mgame/world/service"
	"github.com/zhenhuasu/mgame/worlddata"
	worlddata_pb "github.com/zhenhuasu/mgame/worlddata/pb"
)

var log = logx.New("world")

func main() {
	cfgPath := flag.String("config", "config/world.yaml", "配置文件路径")
	flag.Parse()

	cfg, err := config.LoadWorld(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	ctx, stop := net.SignalContext()
	defer stop()

	if err := net.Init(net.InitOptions{
		LogLevel:   cfg.LogLevel,
		Service:    "world",
		ServerID:   cfg.ServerID,
		InstanceID: cfg.WorldIDTag,
		Logging:    cfg.Log,
		Registry:   cfg.Registry,
		Metrics:    cfg.Metrics,
	}); err != nil {
		log.Fatalf("init: %v", err)
	}
	defer logx.Close()
	defer net.CloseRegistry()
	defer net.CloseMetrics()

	data, err := worlddata.LoadAll(cfg.Data.Dir)
	if err != nil {
		log.Fatalf("load data: %v", err)
	}
	worldCfg, ok := data.World.Get(cfg.WorldID)
	if !ok {
		log.Fatalf("world id %d not found", cfg.WorldID)
	}
	if err := worlddata.ValidateWorldRules(worldCfg); err != nil {
		log.Fatalf("world rules: %v", err)
	}
	if err := worlddata.ValidateWorldData(worldCfg,
		&worlddata_pb.UnitTable{Units: data.Units.All()},
		&worlddata_pb.SkillTable{Skills: data.Skills.All()},
		&worlddata_pb.WorldObjectTable{WorldObjects: data.Worldobjects.All()},
	); err != nil {
		log.Fatalf("world data: %v", err)
	}
	gen, err := mapgen.NewWithObjects(worldCfg, data.Worldobjects.All(), cfg.WorldID, cfg.MapVersion, cfg.ChunkSize)
	if err != nil {
		log.Fatalf("build world map: %v", err)
	}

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

	r := repo.NewMongo(mcli.Database(), rdb, cfg.Replay.RetentionDays)
	cctx, ccancel := context.WithTimeout(ctx, 10*time.Second)
	if err := r.EnsureIndexes(cctx); err != nil {
		ccancel()
		log.Fatalf("ensure indexes: %v", err)
	}
	ccancel()

	if cfg.Battle.Mode == "remote" {
		log.Warnf("battle.mode=remote is configured but remote battle runtime is not enabled; falling back to local")
	}
	mgr := service.New(worldCfg, gen, r, service.Options{
		WorldID:            cfg.WorldID,
		MapVersion:         cfg.MapVersion,
		WorldConfigVersion: cfg.WorldConfigVersion,
		MaxViewportRadius:  cfg.MaxViewportRadius,
		ViewportBatchMs:    cfg.ViewportBatchMs,
		ChunkShards:        cfg.ChunkShards,
		RoleShards:         cfg.RoleShards,
		BattleShards:       cfg.BattleShards,
		PathWorkers:        cfg.PathWorkers,
		PersistWorkers:     cfg.PersistWorkers,
		PersistBatch:       cfg.PersistBatch,
		PersistInterval:    time.Duration(cfg.PersistIntervalMs) * time.Millisecond,
		CheckpointTicks:    cfg.CheckpointTicks,
		CheckpointInterval: time.Duration(cfg.CheckpointIntervalMs) * time.Millisecond,
		ReplayRetention:    time.Duration(cfg.Replay.RetentionDays) * 24 * time.Hour,
		March: service.WorldMarchOptions{
			MsPerTile:       cfg.March.MsPerTile,
			MaxPerRole:      cfg.March.MaxPerRole,
			MaxPathSteps:    cfg.March.MaxPathSteps,
			MaxUnitsPerSide: cfg.March.MaxUnitsPerSide,
			CollectMaxMs:    cfg.March.CollectMaxMs,
		},
		Rally: service.WorldRallyOptions{
			MaxPerRole:        cfg.Rally.MaxPerRole,
			MaxMembers:        cfg.Rally.MaxMembers,
			RecruitTTLSeconds: cfg.Rally.RecruitTTLSeconds,
		},
		Battle: service.BattleOptions{
			TickMs:                 cfg.Battle.TickMs,
			MaxDuration:            time.Duration(cfg.Battle.MaxDurationS) * time.Second,
			Remote:                 cfg.Battle.Mode == "remote",
			MaxCommandsPerTick:     cfg.Battle.MaxCommandsPerTick,
			MaxCommandsPerRoleTick: cfg.Battle.MaxCommandsPerRoleTick,
			ReplayEnabled:          cfg.Replay.Enabled,
			KeyframeTicks:          cfg.Replay.KeyframeTicks,
		},
		Outbox: service.OutboxOptions{
			Retry:       time.Duration(cfg.Outbox.RetryMs) * time.Millisecond,
			Batch:       cfg.Outbox.Batch,
			MaxAttempts: cfg.Outbox.MaxAttempts,
		},
	})
	mgr.SetData(data)
	lctx, lcancel := context.WithTimeout(ctx, 30*time.Second)
	if err := mgr.Load(lctx); err != nil {
		lcancel()
		log.Fatalf("load world state: %v", err)
	}
	lcancel()

	h := handler.New(mgr, cfg.WorldSecret, cfg.ServerID)
	mgr.SetNotifier(h)
	mgr.StartTicker(ctx)
	if err := network.Listen(ctx, cfg, h); err != nil {
		mgr.Shutdown(context.Background())
		log.Fatalf("world: %v", err)
	}
	sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
	mgr.Shutdown(sctx)
	scancel()
}
