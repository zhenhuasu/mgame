package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/zhenhuasu/mgame/core/net"
	gamedata "github.com/zhenhuasu/mgame/game/data"
	"github.com/zhenhuasu/mgame/game/service"
)

// watchDataReload 收到 SIGHUP 后成对重新加载 items/tasks，校验通过才在事件队列内替换。
func watchDataReload(ctx context.Context, itemsPath, tasksPath string, mgr *service.UserManager) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGHUP)
	defer signal.Stop(ch)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ch:
			taskEngine, itemEngine, err := loadEngines(itemsPath, tasksPath, mgr)
			if err != nil {
				log.Errorf("reload data: %v", err)
				continue
			}
			net.Post(func() { mgr.ReplaceData(taskEngine, itemEngine) })
			log.Infof("game data reloaded")
		}
	}
}

func loadEngines(itemsPath, tasksPath string, mgr *service.UserManager) (*service.TaskEngine, *service.ItemEngine, error) {
	loaded, err := gamedata.Load(itemsPath, tasksPath)
	if err != nil {
		return nil, nil, err
	}
	return buildEngines(loaded, mgr)
}

func buildEngines(loaded *gamedata.Data, mgr *service.UserManager) (*service.TaskEngine, *service.ItemEngine, error) {
	taskEngine, err := service.NewTaskEngine(loaded.Tasks)
	if err != nil {
		return nil, nil, fmt.Errorf("task engine: %w", err)
	}
	itemEngine, err := service.NewItemEngine(loaded.Items, service.NewExpItemEffect(mgr.GainExp))
	if err != nil {
		return nil, nil, fmt.Errorf("item engine: %w", err)
	}
	return taskEngine, itemEngine, nil
}
