package repo

import "github.com/zhenhuasu/mgame/game/model"

// toRoleItems 文档 → 领域模型（nil 保持 nil）
func toRoleItems(docs []roleItemDoc) []model.RoleItem {
	if docs == nil {
		return nil
	}
	out := make([]model.RoleItem, 0, len(docs))
	for _, d := range docs {
		out = append(out, model.RoleItem{ItemID: d.ItemID, Count: d.Count})
	}
	return out
}

// toRoleCurrencies 文档 → 领域模型（nil 保持 nil）
func toRoleCurrencies(docs []roleCurrencyDoc) []model.RoleCurrency {
	if docs == nil {
		return nil
	}
	out := make([]model.RoleCurrency, 0, len(docs))
	for _, d := range docs {
		out = append(out, model.RoleCurrency{CurrencyID: d.CurrencyID, Count: d.Count})
	}
	return out
}

// toRoleActivities 文档 → 领域模型（nil 保持 nil）
func toRoleActivities(docs []roleActivityDoc) []model.RoleActivity {
	if docs == nil {
		return nil
	}
	out := make([]model.RoleActivity, 0, len(docs))
	for _, d := range docs {
		out = append(out, model.RoleActivity{
			ActivityID: d.ActivityID, RoundStart: d.RoundStart, Progress: d.Progress,
			Claimed: d.Claimed, LastLoginDate: d.LastLoginDate,
		})
	}
	return out
}

// toRoleTasks 文档 → 领域模型（nil 保持 nil）
func toRoleTasks(docs []roleTaskDoc) []model.RoleTask {
	if docs == nil {
		return nil
	}
	out := make([]model.RoleTask, 0, len(docs))
	for _, d := range docs {
		out = append(out, model.RoleTask{
			TaskID: d.TaskID, Progress: d.Progress, Status: model.TaskStatus(d.Status),
		})
	}
	return out
}
