package gamedata

import (
	"fmt"

	"github.com/zhenhuasu/mgame/gamedata/pb"
)

const (
	rewardItem     int32 = 1
	rewardCurrency int32 = 2
)

// ValidateItems 校验道具表。
func ValidateItems(table *pb.ItemTable) error {
	if table == nil {
		return fmt.Errorf("item table is nil")
	}
	seen := make(map[int64]bool, len(table.Items))
	for _, item := range table.Items {
		if item == nil {
			return fmt.Errorf("item entry is nil")
		}
		if item.Id <= 0 {
			return fmt.Errorf("item.id must be > 0")
		}
		if seen[item.Id] {
			return fmt.Errorf("duplicate item.id %d", item.Id)
		}
		seen[item.Id] = true
		if item.Name == "" {
			return fmt.Errorf("item %d name required", item.Id)
		}
		if item.Usable {
			if item.EffectType == "" {
				return fmt.Errorf("item %d effect_type required", item.Id)
			}
			if item.EffectValue <= 0 {
				return fmt.Errorf("item %d effect_value must be > 0", item.Id)
			}
		}
	}
	return nil
}

// ValidateTasks 校验任务表。
func ValidateTasks(table *pb.TaskTable) error {
	if table == nil {
		return fmt.Errorf("task table is nil")
	}
	byID := make(map[string]*pb.Task, len(table.Tasks))
	for _, task := range table.Tasks {
		if task == nil {
			return fmt.Errorf("task entry is nil")
		}
		if task.Id == "" {
			return fmt.Errorf("task.id required")
		}
		if _, dup := byID[task.Id]; dup {
			return fmt.Errorf("duplicate task.id %q", task.Id)
		}
		byID[task.Id] = task
		if task.Name == "" {
			return fmt.Errorf("task %q name required", task.Id)
		}
		if task.ConditionType == "" {
			return fmt.Errorf("task %q condition_type required", task.Id)
		}
		if task.Target <= 0 {
			return fmt.Errorf("task %q target must be > 0", task.Id)
		}
		if len(task.Rewards) == 0 {
			return fmt.Errorf("task %q rewards required", task.Id)
		}
		if err := validateRewards(task.Id, task.Rewards); err != nil {
			return err
		}
	}
	for _, task := range table.Tasks {
		if task.PrevTaskId == "" {
			continue
		}
		if _, ok := byID[task.PrevTaskId]; !ok {
			return fmt.Errorf("task %q prev_task_id %q not found", task.Id, task.PrevTaskId)
		}
	}
	return checkTaskCycles(table.Tasks)
}

// ValidateTaskItems 校验任务奖励中的道具都在道具表中。
func ValidateTaskItems(items *pb.ItemTable, tasks *pb.TaskTable) error {
	if items == nil || tasks == nil {
		return fmt.Errorf("item/task table is nil")
	}
	itemIDs := make(map[int64]bool, len(items.Items))
	for _, item := range items.Items {
		if item != nil {
			itemIDs[item.Id] = true
		}
	}
	for _, task := range tasks.Tasks {
		if task == nil {
			continue
		}
		for _, reward := range task.Rewards {
			if reward != nil && reward.Type == rewardItem && !itemIDs[reward.Id] {
				return fmt.Errorf("task %q reward item %d not found in item table", task.Id, reward.Id)
			}
		}
	}
	return nil
}

// ValidateActivities 校验活动表基础字段；排期细节由 activity/data 校验。
func ValidateActivities(table *pb.ActivityTable) error {
	if table == nil {
		return fmt.Errorf("activity table is nil")
	}
	seen := make(map[string]bool, len(table.Activities))
	for _, activity := range table.Activities {
		if activity == nil {
			return fmt.Errorf("activity entry is nil")
		}
		if activity.Id == "" {
			return fmt.Errorf("activity.id required")
		}
		if seen[activity.Id] {
			return fmt.Errorf("duplicate activity.id %q", activity.Id)
		}
		seen[activity.Id] = true
		if activity.Name == "" {
			return fmt.Errorf("activity %q name required", activity.Id)
		}
		if activity.Schedule == nil {
			return fmt.Errorf("activity %q schedule required", activity.Id)
		}
		switch activity.ConditionType {
		case "level", "login":
		default:
			return fmt.Errorf("activity %q condition_type must be level|login", activity.Id)
		}
		if activity.Target <= 0 {
			return fmt.Errorf("activity %q target must be > 0", activity.Id)
		}
		if len(activity.Rewards) == 0 {
			return fmt.Errorf("activity %q rewards required", activity.Id)
		}
		if err := validateRewards(activity.Id, activity.Rewards); err != nil {
			return err
		}
	}
	return nil
}

func validateRewards(owner string, rewards []*pb.Reward) error {
	for _, reward := range rewards {
		if reward == nil {
			return fmt.Errorf("%s reward is nil", owner)
		}
		if reward.Type != rewardItem && reward.Type != rewardCurrency {
			return fmt.Errorf("%s reward type must be 1|2, got %d", owner, reward.Type)
		}
		if reward.Id < 0 {
			return fmt.Errorf("%s reward id must be >= 0", owner)
		}
		if reward.Count <= 0 {
			return fmt.Errorf("%s reward count must be > 0", owner)
		}
	}
	return nil
}

func checkTaskCycles(tasks []*pb.Task) error {
	byID := make(map[string]*pb.Task, len(tasks))
	for _, task := range tasks {
		byID[task.Id] = task
	}
	const (
		unvisited = 0
		visiting  = 1
		done      = 2
	)
	state := make(map[string]int, len(tasks))
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case visiting:
			return fmt.Errorf("task dependency cycle at %q", id)
		case done:
			return nil
		}
		state[id] = visiting
		if task := byID[id]; task != nil && task.PrevTaskId != "" {
			if err := visit(task.PrevTaskId); err != nil {
				return err
			}
		}
		state[id] = done
		return nil
	}
	for _, task := range tasks {
		if err := visit(task.Id); err != nil {
			return err
		}
	}
	return nil
}

// ValidatePayments 校验支付商品表。
func ValidatePayments(table *pb.PaymentProductTable) error {
	if table == nil {
		return fmt.Errorf("payment table is nil")
	}
	seen := make(map[string]bool, len(table.Products))
	appleIDs := make(map[string]bool, len(table.Products))
	googleIDs := make(map[string]bool, len(table.Products))
	for _, product := range table.Products {
		if product == nil {
			return fmt.Errorf("payment product is nil")
		}
		if product.Id == "" {
			return fmt.Errorf("payment product id required")
		}
		if seen[product.Id] {
			return fmt.Errorf("duplicate payment product id %q", product.Id)
		}
		seen[product.Id] = true
		if product.Name == "" {
			return fmt.Errorf("payment product %q name required", product.Id)
		}
		switch product.Type {
		case "consumable", "non_consumable", "subscription":
		default:
			return fmt.Errorf("payment product %q type must be consumable|non_consumable|subscription", product.Id)
		}
		if product.AppleProductId == "" && product.GoogleProductId == "" {
			return fmt.Errorf("payment product %q apple_product_id or google_product_id required", product.Id)
		}
		if product.AppleProductId != "" {
			if appleIDs[product.AppleProductId] {
				return fmt.Errorf("duplicate payment apple_product_id %q", product.AppleProductId)
			}
			appleIDs[product.AppleProductId] = true
		}
		if product.GoogleProductId != "" {
			if googleIDs[product.GoogleProductId] {
				return fmt.Errorf("duplicate payment google_product_id %q", product.GoogleProductId)
			}
			googleIDs[product.GoogleProductId] = true
		}
		if product.Price < 0 {
			return fmt.Errorf("payment product %q price must be >= 0", product.Id)
		}
		if product.Currency == "" {
			return fmt.Errorf("payment product %q currency required", product.Id)
		}
		if len(product.Rewards) == 0 {
			return fmt.Errorf("payment product %q rewards required", product.Id)
		}
		if err := validateRewards(product.Id, product.Rewards); err != nil {
			return err
		}
	}
	return nil
}

// ValidatePaymentItems 校验支付奖励中的道具都在道具表中。
func ValidatePaymentItems(items *pb.ItemTable, payments *pb.PaymentProductTable) error {
	if items == nil || payments == nil {
		return fmt.Errorf("item/payment table is nil")
	}
	itemIDs := make(map[int64]bool, len(items.Items))
	for _, item := range items.Items {
		if item != nil {
			itemIDs[item.Id] = true
		}
	}
	for _, product := range payments.Products {
		if product == nil {
			continue
		}
		for _, reward := range product.Rewards {
			if reward != nil && reward.Type == rewardItem && !itemIDs[reward.Id] {
				return fmt.Errorf("payment product %q reward item %d not found in item table", product.Id, reward.Id)
			}
		}
	}
	return nil
}
