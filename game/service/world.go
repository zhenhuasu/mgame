package service

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/repo"

	pb "github.com/zhenhuasu/mgame/proto"
)

func cloneWorldUnits(in []model.RoleWorldUnit) []model.RoleWorldUnit {
	if len(in) == 0 {
		return nil
	}
	out := make([]model.RoleWorldUnit, 0, len(in))
	for _, u := range in {
		if u.UnitID > 0 && u.Count > 0 {
			out = append(out, model.RoleWorldUnit{UnitID: u.UnitID, Count: u.Count})
		}
	}
	return out
}

func cloneWorldLocks(in []model.RoleWorldLock) []model.RoleWorldLock {
	if len(in) == 0 {
		return nil
	}
	out := make([]model.RoleWorldLock, 0, len(in))
	for _, l := range in {
		units := make([]model.RoleWorldUnit, 0, len(l.Units))
		for _, u := range l.Units {
			units = append(units, u)
		}
		out = append(out, model.RoleWorldLock{
			ClientSeq: l.ClientSeq, LockID: l.LockID, RallyID: l.RallyID, Units: units,
		})
	}
	return out
}

func (m *UserManager) ensureWorldUnits(ctx context.Context, role *model.Role) error {
	if role == nil || len(role.WorldUnits) > 0 {
		return nil
	}
	role.WorldUnits = cloneWorldUnits(m.rules.StartingUnits)
	if len(role.WorldUnits) == 0 {
		return nil
	}
	return m.repos.World.UpdateRoleWorld(ctx, role)
}

// WorldUnits 返回角色世界部队快照。
func (m *UserManager) WorldUnits(roleID int64) ([]model.RoleWorldUnit, error) {
	uid, ok := m.online.FindByRole(roleID)
	if !ok {
		return nil, repo.ErrNotOnline
	}
	role, ok := m.online.OnlineRole(uid)
	if !ok || role.ID != roleID {
		return nil, repo.ErrNotOnline
	}
	if err := m.ensureWorldUnits(context.Background(), role); err != nil {
		log.Warnf("ensure world units role=%d: %v", roleID, err)
	}
	out := make([]model.RoleWorldUnit, len(role.WorldUnits))
	copy(out, role.WorldUnits)
	return out, nil
}

// LockWorldUnits 兼容旧调用：不带稳定 LockID，仅按 clientSeq 结算。
func (m *UserManager) LockWorldUnits(ctx context.Context, uid, roleID, clientSeq int64, units []*pb.UnitStack) error {
	return m.LockWorldUnitsWithID(ctx, uid, roleID, clientSeq, "", 0, units)
}

// LockWorldUnitsWithID 校验并锁定出征部队；失败不改动任何状态。
// LockID 是 world 侧结算的稳定键，RallyID 仅用于排查集结来源；同一 LockID 重复请求幂等成功。
func (m *UserManager) LockWorldUnitsWithID(ctx context.Context, uid, roleID, clientSeq int64, lockID string, rallyID int64, units []*pb.UnitStack) error {
	role, ok := m.online.OnlineRole(uid)
	if !ok || role.ID != roleID {
		return repo.ErrNotOnline
	}
	if len(units) == 0 {
		return fmt.Errorf("units required")
	}
	prev := cloneWorldUnits(role.WorldUnits)
	prevLocks := cloneWorldLocks(role.WorldLocks)
	if lockID != "" {
		if worldLockIndexByID(role.WorldLocks, lockID) >= 0 {
			return nil
		}
	}
	if clientSeq != 0 && worldLockIndex(role.WorldLocks, clientSeq) >= 0 {
		return nil
	}
	lock := model.RoleWorldLock{ClientSeq: clientSeq, LockID: lockID, RallyID: rallyID}
	seen := make(map[int64]bool, len(units))
	for _, stack := range units {
		if stack == nil || stack.UnitId <= 0 || stack.Count <= 0 {
			return fmt.Errorf("invalid unit stack")
		}
		if seen[stack.UnitId] {
			return fmt.Errorf("duplicate unit %d", stack.UnitId)
		}
		seen[stack.UnitId] = true
		idx := worldUnitIndex(role.WorldUnits, stack.UnitId)
		if idx < 0 {
			return fmt.Errorf("unit %d not owned", stack.UnitId)
		}
		available := role.WorldUnits[idx].Count - role.WorldUnits[idx].Locked
		if available < stack.Count {
			return fmt.Errorf("unit %d not enough", stack.UnitId)
		}
		role.WorldUnits[idx].Locked += stack.Count
		lock.Units = append(lock.Units, model.RoleWorldUnit{UnitID: stack.UnitId, Count: stack.Count})
	}
	role.WorldLocks = append(role.WorldLocks, lock)
	if err := m.repos.World.UpdateRoleWorld(ctx, role); err != nil {
		role.WorldUnits = prev
		role.WorldLocks = prevLocks
		return err
	}
	return nil
}

// UnlockWorldUnits 在发送失败时释放指定 clientSeq 的锁。
func (m *UserManager) UnlockWorldUnits(ctx context.Context, uid, roleID, clientSeq int64) error {
	role, ok := m.online.OnlineRole(uid)
	if !ok || role.ID != roleID {
		return repo.ErrNotOnline
	}
	prevUnits := cloneWorldUnits(role.WorldUnits)
	prevLocks := cloneWorldLocks(role.WorldLocks)
	if !removeWorldLock(role, clientSeq) {
		return nil
	}
	if err := m.repos.World.UpdateRoleWorld(ctx, role); err != nil {
		role.WorldUnits = prevUnits
		role.WorldLocks = prevLocks
		return err
	}
	return nil
}

// ApplyWorldEvent 结算 world 的可靠事件；在线角色走内存态，离线角色回源 Mongo 后按 world_id 结算。
func (m *UserManager) ApplyWorldEvent(ctx context.Context, roleID int64, ev *pb.WorldEvent) error {
	if ev == nil {
		return fmt.Errorf("event required")
	}
	online := true
	uid := mustFindUID(m, roleID)
	role, ok := m.online.OnlineRole(uid)
	if !ok || role.ID != roleID {
		online = false
		loaded, found, err := m.repos.Roles.LoadRoleByID(ctx, roleID)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("role %d not found", roleID)
		}
		role = loaded
	}
	if containsWorldEvent(role.WorldEvents, ev.EventId) {
		return nil
	}
	prevEvents := append([]int64(nil), role.WorldEvents...)
	role.WorldEvents = appendWorldEvent(role.WorldEvents, ev.EventId)
	if err := m.repos.World.UpdateRoleWorld(ctx, role); err != nil {
		role.WorldEvents = prevEvents
		return err
	}
	err := m.applyWorldEvent(ctx, role, ev)
	if err != nil {
		role.WorldEvents = prevEvents
		if persistErr := m.repos.World.UpdateRoleWorld(ctx, role); persistErr != nil {
			log.Warnf("rollback world event id=%d: %v", ev.EventId, persistErr)
		}
		return err
	}
	if !online {
		log.Infof("world event settled offline role=%d event=%d type=%d", roleID, ev.EventId, ev.Type)
	}
	if ev.Type == pb.WorldEventType_WORLD_EVENT_BATTLE {
		m.notifyProgress(uid, role, 0)
	}
	return nil
}

func mustFindUID(m *UserManager, roleID int64) int64 {
	uid, _ := m.online.FindByRole(roleID)
	return uid
}

func (m *UserManager) applyWorldEvent(ctx context.Context, role *model.Role, ev *pb.WorldEvent) error {
	switch ev.Type {
	case pb.WorldEventType_WORLD_EVENT_COLLECT:
		if c := ev.GetCollect(); c != nil && c.Amount > 0 && c.CurrencyId > 0 {
			return m.inventory.Grant(ctx, role, []model.TaskReward{{Type: model.RewardTypeCurrency, ID: c.CurrencyId, Count: c.Amount}})
		}
		return nil
	case pb.WorldEventType_WORLD_EVENT_RETURN:
		survivors := unitsFromPB(ev.GetReturn().GetSurvivors())
		return m.settleWorldLock(ctx, role, ev.ClientSeq, ev.LockId, survivors)
	case pb.WorldEventType_WORLD_EVENT_REINFORCE:
		return m.settleWorldLock(ctx, role, ev.ClientSeq, ev.LockId, nil)
	case pb.WorldEventType_WORLD_EVENT_MARCH_FAILED:
		if err := m.releaseWorldLock(ctx, role, ev.ClientSeq, ev.LockId); err != nil {
			return err
		}
		return nil
	case pb.WorldEventType_WORLD_EVENT_BATTLE:
		b := ev.GetBattle()
		if b == nil {
			return nil
		}
		kills := b.GetRoleKills()
		if kills > 0 {
			role.WorldKills += kills
			if err := m.repos.World.UpdateRoleWorld(ctx, role); err != nil {
				role.WorldKills -= kills
				return err
			}
		}
		rewards := worldRewards(b.GetRewards())
		if len(rewards) == 0 {
			return nil
		}
		if err := m.inventory.Grant(ctx, role, rewards); err != nil {
			if kills > 0 {
				role.WorldKills -= kills
				if rerr := m.repos.World.UpdateRoleWorld(ctx, role); rerr != nil {
					log.Warnf("rollback world kills role=%d kills=%d: %v", role.ID, kills, rerr)
				}
			}
			return err
		}
		return nil
	case pb.WorldEventType_WORLD_EVENT_RALLY_LEFT:
		// 离开/取消/过期集结后释放对应 LockID；ClientSeq 为空时按 LockID 兜底。
		return m.releaseWorldLock(ctx, role, ev.ClientSeq, ev.LockId)
	case pb.WorldEventType_WORLD_EVENT_OCCUPY, pb.WorldEventType_WORLD_EVENT_WITHDRAW:
		return nil
	default:
		return nil
	}
}

func worldRewards(in []*pb.TaskReward) []model.TaskReward {
	if len(in) == 0 {
		return nil
	}
	out := make([]model.TaskReward, 0, len(in))
	for _, r := range in {
		if r == nil || r.Id <= 0 || r.Count <= 0 {
			continue
		}
		var typ model.TaskRewardType
		switch r.Type {
		case pb.TaskRewardType_TASK_REWARD_TYPE_ITEM:
			typ = model.RewardTypeItem
		case pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY:
			typ = model.RewardTypeCurrency
		default:
			continue
		}
		out = append(out, model.TaskReward{Type: typ, ID: r.Id, Count: r.Count})
	}
	return out
}

func (m *UserManager) releaseWorldLock(ctx context.Context, role *model.Role, clientSeq int64, lockID string) error {
	idx := worldLockIndexByEvent(role.WorldLocks, clientSeq, lockID)
	if idx < 0 {
		return fmt.Errorf("world lock %d/%q not found", clientSeq, lockID)
	}
	prevUnits := cloneWorldUnits(role.WorldUnits)
	prevLocks := cloneWorldLocks(role.WorldLocks)
	removeWorldLockAt(role, idx)
	if err := m.repos.World.UpdateRoleWorld(ctx, role); err != nil {
		role.WorldUnits = prevUnits
		role.WorldLocks = prevLocks
		return err
	}
	return nil
}

func (m *UserManager) settleWorldLock(ctx context.Context, role *model.Role, clientSeq int64, lockID string, survivors []model.RoleWorldUnit) error {
	prevUnits := cloneWorldUnits(role.WorldUnits)
	prevLocks := cloneWorldLocks(role.WorldLocks)
	idx := worldLockIndexByEvent(role.WorldLocks, clientSeq, lockID)
	if idx < 0 {
		return fmt.Errorf("world lock %d/%q not found", clientSeq, lockID)
	}
	lock := role.WorldLocks[idx]
	for _, u := range lock.Units {
		i := worldUnitIndex(role.WorldUnits, u.UnitID)
		if i < 0 {
			continue
		}
		role.WorldUnits[i].Count -= u.Count
		role.WorldUnits[i].Locked -= u.Count
		if role.WorldUnits[i].Locked < 0 {
			role.WorldUnits[i].Locked = 0
		}
		if role.WorldUnits[i].Count <= 0 {
			role.WorldUnits = append(role.WorldUnits[:i], role.WorldUnits[i+1:]...)
		}
	}
	role.WorldLocks = append(role.WorldLocks[:idx], role.WorldLocks[idx+1:]...)
	for _, s := range survivors {
		if s.Count <= 0 {
			continue
		}
		i := worldUnitIndex(role.WorldUnits, s.UnitID)
		if i < 0 {
			role.WorldUnits = append(role.WorldUnits, model.RoleWorldUnit{UnitID: s.UnitID, Count: s.Count})
		} else {
			role.WorldUnits[i].Count += s.Count
		}
	}
	if err := m.repos.World.UpdateRoleWorld(ctx, role); err != nil {
		role.WorldUnits = prevUnits
		role.WorldLocks = prevLocks
		return err
	}
	return nil
}

func containsWorldEvent(list []int64, eventID int64) bool {
	for _, id := range list {
		if id == eventID {
			return true
		}
	}
	return false
}

func appendWorldEvent(list []int64, eventID int64) []int64 {
	list = append(list, eventID)
	if len(list) > 256 {
		list = append([]int64(nil), list[len(list)-256:]...)
	}
	return list
}

func unitsFromPB(in []*pb.UnitStack) []model.RoleWorldUnit {
	out := make([]model.RoleWorldUnit, 0, len(in))
	for _, u := range in {
		if u != nil && u.UnitId > 0 && u.Count > 0 {
			out = append(out, model.RoleWorldUnit{UnitID: u.UnitId, Count: u.Count})
		}
	}
	return out
}

func worldUnitIndex(list []model.RoleWorldUnit, unitID int64) int {
	for i := range list {
		if list[i].UnitID == unitID {
			return i
		}
	}
	return -1
}

// worldLockIndexByID 按稳定 LockID 查找锁；旧数据无 LockID 时返回 -1。
func worldLockIndexByID(list []model.RoleWorldLock, lockID string) int {
	if lockID == "" {
		return -1
	}
	for i := range list {
		if list[i].LockID == lockID {
			return i
		}
	}
	return -1
}

// worldLockIndexByEvent 优先按 LockID 结算，缺失时回退 clientSeq，兼容旧 world 事件。
func worldLockIndexByEvent(list []model.RoleWorldLock, seq int64, lockID string) int {
	if idx := worldLockIndexByID(list, lockID); idx >= 0 {
		return idx
	}
	if seq == 0 {
		return -1
	}
	return worldLockIndex(list, seq)
}

func worldLockIndex(list []model.RoleWorldLock, seq int64) int {
	for i := range list {
		if list[i].ClientSeq == seq {
			return i
		}
	}
	return -1
}

// removeWorldLockAt 释放指定锁并回退 Locked 计数；调用方负责持久化与失败回滚。
func removeWorldLockAt(role *model.Role, idx int) {
	if idx < 0 || idx >= len(role.WorldLocks) {
		return
	}
	for _, u := range role.WorldLocks[idx].Units {
		i := worldUnitIndex(role.WorldUnits, u.UnitID)
		if i >= 0 {
			role.WorldUnits[i].Locked -= u.Count
			if role.WorldUnits[i].Locked < 0 {
				role.WorldUnits[i].Locked = 0
			}
		}
	}
	role.WorldLocks = append(role.WorldLocks[:idx], role.WorldLocks[idx+1:]...)
}

// removeWorldLock 兼容按 clientSeq 释放的旧路径。
func removeWorldLock(role *model.Role, seq int64) bool {
	idx := worldLockIndex(role.WorldLocks, seq)
	if idx < 0 {
		return false
	}
	removeWorldLockAt(role, idx)
	return true
}
