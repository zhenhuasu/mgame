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

func toRoleWorldUnits(docs []roleWorldUnitDoc) []model.RoleWorldUnit {
	if docs == nil {
		return nil
	}
	out := make([]model.RoleWorldUnit, 0, len(docs))
	for _, d := range docs {
		out = append(out, model.RoleWorldUnit{UnitID: d.UnitID, Count: d.Count, Locked: d.Locked})
	}
	return out
}

func fromRoleWorldUnits(units []model.RoleWorldUnit) []roleWorldUnitDoc {
	if units == nil {
		return nil
	}
	out := make([]roleWorldUnitDoc, 0, len(units))
	for _, u := range units {
		out = append(out, roleWorldUnitDoc{UnitID: u.UnitID, Count: u.Count, Locked: u.Locked})
	}
	return out
}

func toRoleWorldLocks(docs []roleWorldLockDoc) []model.RoleWorldLock {
	if docs == nil {
		return nil
	}
	out := make([]model.RoleWorldLock, 0, len(docs))
	for _, d := range docs {
		out = append(out, model.RoleWorldLock{
			ClientSeq: d.ClientSeq, LockID: d.LockID, RallyID: d.RallyID,
			Units: toRoleWorldUnits(d.Units),
		})
	}
	return out
}

func fromRoleWorldLocks(locks []model.RoleWorldLock) []roleWorldLockDoc {
	if locks == nil {
		return nil
	}
	out := make([]roleWorldLockDoc, 0, len(locks))
	for _, l := range locks {
		out = append(out, roleWorldLockDoc{
			ClientSeq: l.ClientSeq, LockID: l.LockID, RallyID: l.RallyID,
			Units: fromRoleWorldUnits(l.Units),
		})
	}
	return out
}
