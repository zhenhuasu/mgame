// Package data loads game item/task tables and converts them to model definitions.
package data

import (
	"fmt"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
)

// Data 游戏启动与热更共用的道具/任务定义。
type Data struct {
	Items []model.ItemDef
	Tasks []model.TaskDef
}

// Load 成对读取并校验 items.pb / tasks.pb，全部合法后返回 model 定义。
func Load(itemsPath, tasksPath string) (*Data, error) {
	items, err := gamedata.LoadItems(itemsPath)
	if err != nil {
		return nil, err
	}
	if err := gamedata.ValidateItems(items); err != nil {
		return nil, fmt.Errorf("validate items: %w", err)
	}
	tasks, err := gamedata.LoadTasks(tasksPath)
	if err != nil {
		return nil, err
	}
	if err := gamedata.ValidateTasks(tasks); err != nil {
		return nil, fmt.Errorf("validate tasks: %w", err)
	}
	if err := gamedata.ValidateTaskItems(items, tasks); err != nil {
		return nil, fmt.Errorf("validate task items: %w", err)
	}
	return &Data{
		Items: convertItems(items),
		Tasks: convertTasks(tasks),
	}, nil
}

func convertItems(table *datapb.ItemTable) []model.ItemDef {
	out := make([]model.ItemDef, 0, len(table.Items))
	for _, it := range table.Items {
		out = append(out, model.ItemDef{
			ID:          it.Id,
			Name:        it.Name,
			Desc:        it.Desc,
			Type:        gamedata.ItemType(it.Type),
			Usable:      it.Usable,
			EffectType:  gamedata.ItemEffectType(it.EffectType),
			EffectValue: it.EffectValue,
		})
	}
	return out
}

func convertTasks(table *datapb.TaskTable) []model.TaskDef {
	out := make([]model.TaskDef, 0, len(table.Tasks))
	for _, t := range table.Tasks {
		rewards := make([]model.TaskReward, 0, len(t.Rewards))
		for _, r := range t.Rewards {
			rewards = append(rewards, model.TaskReward{
				Type:  model.TaskRewardType(r.Type),
				ID:    r.Id,
				Count: r.Count,
			})
		}
		out = append(out, model.TaskDef{
			ID:            t.Id,
			Name:          t.Name,
			Desc:          t.Desc,
			ConditionType: gamedata.TaskConditionType(t.ConditionType),
			Target:        t.Target,
			Rewards:       rewards,
			PrevTaskID:    t.PrevTaskId,
		})
	}
	return out
}
