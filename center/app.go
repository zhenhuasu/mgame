package main

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo/readpref"

	"github.com/zhenhuasu/mgame/center/discovery"
	"github.com/zhenhuasu/mgame/center/handler"
	"github.com/zhenhuasu/mgame/center/network"
	repocache "github.com/zhenhuasu/mgame/center/repo/cache"
	repomongo "github.com/zhenhuasu/mgame/center/repo/mongo"
	"github.com/zhenhuasu/mgame/center/router"
	"github.com/zhenhuasu/mgame/center/service"
	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
	coreMongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/core/redis"
	"github.com/zhenhuasu/mgame/core/registry"
)

type app struct {
	mongo *coreMongo.Client
	redis *redis.Client
	reg   registry.Registry
}

func run(ctx context.Context, cfg *config.Center) error {
	a := &app{}
	defer a.close()

	mongoClient, err := coreMongo.Open(ctx, cfg.Mongo)
	if err != nil {
		return fmt.Errorf("init mongo: %w", err)
	}
	a.mongo = mongoClient

	kv, err := redis.New(cfg.Redis)
	if err != nil {
		return fmt.Errorf("init redis: %w", err)
	}
	a.redis = kv

	reg, err := registry.NewFromConfig(cfg.Registry)
	if err != nil {
		return fmt.Errorf("init registry: %w", err)
	}
	a.reg = reg
	if reg == nil {
		return fmt.Errorf("init registry: registry.endpoints required")
	}
	gates := discovery.NewDirectory(reg)
	if err := gates.Start(ctx); err != nil {
		return fmt.Errorf("init gate discovery: %w", err)
	}

	inner := repomongo.New(mongoClient.Database())
	if err := inner.EnsureIndexes(ctx); err != nil {
		return fmt.Errorf("ensure center indexes: %w", err)
	}
	cached := repocache.New(inner, kv, cfg.Cache.Prefix, time.Duration(cfg.Cache.TTLSeconds)*time.Second)

	configMgr := service.NewManager(cached, cfg.Client, gates)
	auth := service.NewAuth(cached, cfg.Admin, kv, cfg.Cache.Prefix)
	if err := auth.EnsureBootstrap(ctx); err != nil {
		return fmt.Errorf("ensure bootstrap admin: %w", err)
	}
	auditor := service.NewAuditor(cached)
	h := handler.New(configMgr, auth, auditor)

	ready := func(ctx context.Context) error {
		if err := a.mongo.Raw().Ping(ctx, readpref.Primary()); err != nil {
			return fmt.Errorf("mongo: %w", err)
		}
		if err := a.redis.Raw().Ping(ctx).Err(); err != nil {
			return fmt.Errorf("redis: %w", err)
		}
		return nil
	}
	engine := router.New(cfg, h, auth, auditor, ready)

	var registration registry.Registration
	defer func() {
		if registration != nil {
			_ = registration.Close()
		}
	}()
	err = network.Serve(ctx, cfg, engine, func(addr string) error {
		logx.New("center").Infof("center listening addr=%s advertise=%s", addr, cfg.Advertise)
		if a.reg == nil {
			return nil
		}
		r, err := a.reg.Register(ctx, registry.Instance{
			Service:  registry.ServiceCenter,
			ServerID: cfg.ServerID,
			ID:       cfg.CenterID,
			Addr:     cfg.Advertise,
			Meta:     map[string]string{"protocol": "http"},
		})
		if err != nil {
			return fmt.Errorf("register center: %w", err)
		}
		registration = r
		logx.New("center").Infof("center registered service=%s id=%s addr=%s", registry.ServiceCenter, cfg.CenterID, cfg.Advertise)
		return nil
	})
	if err != nil {
		return err
	}
	return nil
}

func (a *app) close() {
	if a.reg != nil {
		_ = a.reg.Close()
	}
	if a.redis != nil {
		_ = a.redis.Close()
	}
	if a.mongo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.mongo.Close(ctx); err != nil {
			logx.New("center").Warnf("close mongo: %v", err)
		}
	}
}
