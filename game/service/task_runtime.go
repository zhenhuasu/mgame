package service

import (
	"context"
	"fmt"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/repo"
)

// syncTasks 补齐/初始化任务并持久化；notify=false 用于 EnterGame（客户端随后拉列表）
func (m *UserManager) syncTasks(ctx context.Context, uid int64, role *model.Role, notify bool) error {
	if m.taskEngine == nil {
		return nil
	}
	prev := cloneTasks(role.Tasks)
	events := m.taskEngine.Sync(role)
	if len(events) == 0 && tasksEqual(prev, role.Tasks) {
		return nil
	}
	if err := m.repos.Tasks.UpdateRoleTasks(ctx, role); err != nil {
		role.Tasks = prev
		return err
	}
	m.dispatchTaskEvents(uid, role, events, notify)
	return nil
}

// applyTaskEvent 按事件推进任务进度（如升级）
func (m *UserManager) applyTaskEvent(ctx context.Context, uid int64, role *model.Role, ev TaskEvent, notify bool) error {
	if m.taskEngine == nil {
		return nil
	}
	prev := cloneTasks(role.Tasks)
	events := m.taskEngine.Apply(role, ev)
	if len(events) == 0 && tasksEqual(prev, role.Tasks) {
		return nil
	}
	if err := m.repos.Tasks.UpdateRoleTasks(ctx, role); err != nil {
		role.Tasks = prev
		return err
	}
	m.dispatchTaskEvents(uid, role, events, notify)
	return nil
}

func cloneTasks(tasks []model.RoleTask) []model.RoleTask {
	if tasks == nil {
		return nil
	}
	out := make([]model.RoleTask, len(tasks))
	copy(out, tasks)
	return out
}

func tasksEqual(a, b []model.RoleTask) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// dispatchTaskEvents 推送变化并触发完成钩子（完成事件不受 notify 影响）
func (m *UserManager) dispatchTaskEvents(uid int64, role *model.Role, events []TaskChangeEvent, notify bool) {
	for _, ev := range events {
		if notify && m.taskNotifier != nil {
			m.taskNotifier.TaskChanged(uid, ev)
		}
		if ev.Change != TaskChangeCompleted {
			continue
		}
		log.Infof("task completed uid=%d role=%d task=%d", uid, role.ID, ev.Def.Id)
		for _, h := range m.taskHooks {
			h.TaskCompleted(uid, role, ev)
		}
	}
}

// ListTasks 返回角色任务列表（先同步以补齐配置新增任务）
func (m *UserManager) ListTasks(ctx context.Context, uid int64) ([]TaskView, error) {
	ou, ok := m.online.Get(uid)
	if !ok || ou.User.OnlineRole == nil {
		return nil, repo.ErrNotOnline
	}
	if m.taskEngine == nil {
		return nil, nil
	}
	role := ou.User.OnlineRole
	if err := m.syncTasks(ctx, uid, role, true); err != nil {
		return nil, err
	}
	return m.taskEngine.Views(role), nil
}

// ClaimTaskReward 领取任务奖励（仅已完成可领）。
// 先落“已领取”防重复，再发奖；发奖失败回滚已领取状态并返回错误。
func (m *UserManager) ClaimTaskReward(ctx context.Context, uid int64, taskID int64) (*TaskView, []model.TaskReward, error) {
	ou, ok := m.online.Get(uid)
	if !ok || ou.User.OnlineRole == nil {
		return nil, nil, repo.ErrNotOnline
	}
	if m.taskEngine == nil {
		return nil, nil, fmt.Errorf("task system disabled")
	}
	role := ou.User.OnlineRole
	prev := cloneTasks(role.Tasks)
	ev, err := m.taskEngine.Reward(role, taskID)
	if err != nil {
		return nil, nil, err
	}
	if err := m.repos.Tasks.UpdateRoleTasks(ctx, role); err != nil {
		role.Tasks = prev
		return nil, nil, err
	}

	rewards := TaskRewards(ev.Def)
	if m.rewardGranter == nil {
		log.Infof("task reward reserved uid=%d task=%d rewards=%d", uid, taskID, len(rewards))
	} else if gerr := m.rewardGranter.GrantTaskReward(ctx, uid, role, ev.Def, rewards); gerr != nil {
		role.Tasks = prev
		if rerr := m.repos.Tasks.UpdateRoleTasks(ctx, role); rerr != nil {
			log.Errorf("rollback task reward uid=%d task=%d: %v", uid, taskID, rerr)
		}
		return nil, nil, gerr
	}

	m.dispatchTaskEvents(uid, role, []TaskChangeEvent{ev}, true)
	view := m.taskView(role, taskID)
	return view, rewards, nil
}

func (m *UserManager) taskView(role *model.Role, taskID int64) *TaskView {
	def, ok := m.taskEngine.Def(taskID)
	if !ok {
		return nil
	}
	for _, t := range role.Tasks {
		if t.TaskID == taskID {
			return &TaskView{Def: def, Task: t}
		}
	}
	return &TaskView{Def: def, Task: model.RoleTask{TaskID: taskID, Status: model.TaskInProgress}}
}
