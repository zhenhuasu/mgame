package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo/readpref"

	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/redis"
	paydata "github.com/zhenhuasu/mgame/pay/data"
	payhandler "github.com/zhenhuasu/mgame/pay/handler"
	payhttp "github.com/zhenhuasu/mgame/pay/http"
	"github.com/zhenhuasu/mgame/pay/network"
	"github.com/zhenhuasu/mgame/pay/provider"
	"github.com/zhenhuasu/mgame/pay/repo"
	"github.com/zhenhuasu/mgame/pay/service"
)

func run(ctx context.Context, cfg *config.Pay) error {
	products, err := paydata.Load(cfg.Data.ProductsFile)
	if err != nil {
		return err
	}
	if err := paydata.Validate(products); err != nil {
		return err
	}
	db, err := mongo.Open(ctx, cfg.Mongo)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close(context.Background()) }()
	kv, err := redis.New(cfg.Redis)
	if err != nil {
		return err
	}
	defer kv.Close()

	orderRepo := repo.NewMongo(db.Database(), kv)
	if err := orderRepo.EnsureIndexes(ctx); err != nil {
		return err
	}
	// 存量进程可能留下没有租约的 delivering 订单；启动时补当前时间，
	// 首轮对账即可回收。该操作幂等，可重复执行。
	if _, err := orderRepo.BackfillDeliveryLeases(ctx, time.Now()); err != nil {
		return err
	}

	var apple *provider.Apple
	if cfg.Apple.Enabled {
		apple = provider.NewApple(cfg.Apple)
	}
	var google *provider.Google
	if cfg.Google.Enabled {
		google = provider.NewGoogle(cfg.Google)
	}
	mgr, err := service.New(*cfg, orderRepo, apple, google, products)
	if err != nil {
		return err
	}
	h := payhandler.New(mgr, cfg.PaySecret, cfg.ServerID, payhandler.PayConfig{
		MailTitle:   cfg.Order.MailTitle,
		MailContent: cfg.Order.MailContent,
	})
	mgr.SetDeliverer(h)

	go mgr.RunJobs(ctx)
	go watchReload(ctx, cfg, mgr)

	httpSrv := payhttp.New(*cfg, mgr, func(ctx context.Context) error {
		if err := db.Raw().Ping(ctx, readpref.Primary()); err != nil {
			return err
		}
		return kv.Raw().Ping(ctx).Err()
	})
	if err := httpSrv.Start(ctx); err != nil {
		return err
	}
	return network.Listen(ctx, cfg, h)
}

func watchReload(ctx context.Context, cfg *config.Pay, mgr *service.Manager) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGHUP)
	defer signal.Stop(ch)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ch:
			products, err := paydata.Load(cfg.Data.ProductsFile)
			if err != nil {
				log.Warnf("reload payments failed: %v", err)
				continue
			}
			net.Post(func() {
				if err := mgr.ReplaceProducts(products); err != nil {
					log.Warnf("replace payment products failed: %v", err)
					return
				}
				log.Infof("reload payments ok products=%d", len(products))
			})
		}
	}
}
