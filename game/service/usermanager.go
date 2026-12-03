// Package service 业务逻辑：在线用户管理、角色创建与进入游戏
package service

import (
	"context"
	"fmt"

	cellnet "github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/repo"
)

var log = logx.New("game.service")

// OnlineUser 在线用户（进程内表；本实例事件单队列串行访问）
type OnlineUser struct {
	UID     int64
	Account string
	User    *model.User
	Session cellnet.Session // 所属 gate 连接
}

type RoleRules struct {
	ExpBase       int64
	PowerPerLevel int64
	MaxLevel      int32
}

type ProgressNotifier interface {
	RoleProgressChanged(uid int64, role *model.Role, levelUps int)
}

// TaskNotifier 任务变化实时推送（handler 实现）
type TaskNotifier interface {
	TaskChanged(uid int64, ev TaskChangeEvent)
}

// TaskCompletionHook 任务完成事件钩子（后续任务/成就系统等扩展点）
type TaskCompletionHook interface {
	TaskCompleted(uid int64, role *model.Role, ev TaskChangeEvent)
}

// UserManager 在线用户管理 + 角色业务（依赖仓储与全局 ID 生成）
type UserManager struct {
	repo           repo.UserRepo
	idgen          *RoleIDGen
	autoCreateRole bool
	rules          RoleRules
	notifier       ProgressNotifier
	taskEngine     *TaskEngine
	taskNotifier   TaskNotifier
	taskHooks      []TaskCompletionHook
	rewardGranter  TaskRewardGranter
	itemEngine     *ItemEngine
	activityEngine *ActivityEngine
	users          map[int64]*OnlineUser // uid → 在线用户
}

// NewUserManager autoCreateRole：允许 EnterGame(role_id=0) 在无角色时自动建角
func NewUserManager(r repo.UserRepo, idgen *RoleIDGen, autoCreateRole bool, rules RoleRules) *UserManager {
	return &UserManager{
		repo:           r,
		idgen:          idgen,
		autoCreateRole: autoCreateRole,
		rules:          rules,
		users:          make(map[int64]*OnlineUser),
	}
}

func (m *UserManager) SetProgressNotifier(n ProgressNotifier) { m.notifier = n }

// SetTaskEngine 注入任务引擎（nil = 不启用任务系统）
func (m *UserManager) SetTaskEngine(e *TaskEngine) { m.taskEngine = e }

// ReplaceData 原子替换任务/道具引擎；仅允许在事件队列内调用（数据表热更）。
func (m *UserManager) ReplaceData(tasks *TaskEngine, items *ItemEngine) {
	m.taskEngine = tasks
	m.itemEngine = items
}

// SetTaskNotifier 注入任务实时推送
func (m *UserManager) SetTaskNotifier(n TaskNotifier) { m.taskNotifier = n }

// SetTaskRewardGranter 注入任务奖励发放实现（道具系统预留；nil = 仅日志）
func (m *UserManager) SetTaskRewardGranter(g TaskRewardGranter) { m.rewardGranter = g }

// AddTaskCompletionHook 注册任务完成钩子（成就/后续任务等）
func (m *UserManager) AddTaskCompletionHook(h TaskCompletionHook) {
	if h != nil {
		m.taskHooks = append(m.taskHooks, h)
	}
}

func (m *UserManager) notifyProgress(uid int64, role *model.Role, levelUps int) {
	if m.notifier != nil {
		m.notifier.RoleProgressChanged(uid, role, levelUps)
	}
}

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
	if err := m.repo.UpdateRoleTasks(ctx, role); err != nil {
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
	if err := m.repo.UpdateRoleTasks(ctx, role); err != nil {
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
		log.Infof("task completed uid=%d role=%d task=%s", uid, role.ID, ev.Def.ID)
		for _, h := range m.taskHooks {
			h.TaskCompleted(uid, role, ev)
		}
	}
}

// ListTasks 返回角色任务列表（先同步以补齐配置新增任务）
func (m *UserManager) ListTasks(ctx context.Context, uid int64) ([]TaskView, error) {
	ou, ok := m.users[uid]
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
func (m *UserManager) ClaimTaskReward(ctx context.Context, uid int64, taskID string) (*TaskView, []model.TaskReward, error) {
	ou, ok := m.users[uid]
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
	if err := m.repo.UpdateRoleTasks(ctx, role); err != nil {
		role.Tasks = prev
		return nil, nil, err
	}

	rewards := ev.Def.Rewards
	if m.rewardGranter == nil {
		log.Infof("task reward reserved uid=%d task=%s rewards=%d", uid, taskID, len(rewards))
	} else if gerr := m.rewardGranter.GrantTaskReward(ctx, uid, role, ev.Def, rewards); gerr != nil {
		role.Tasks = prev
		if rerr := m.repo.UpdateRoleTasks(ctx, role); rerr != nil {
			log.Errorf("rollback task reward uid=%d task=%s: %v", uid, taskID, rerr)
		}
		return nil, nil, gerr
	}

	m.dispatchTaskEvents(uid, role, []TaskChangeEvent{ev}, true)
	view := m.taskView(role, taskID)
	return view, rewards, nil
}

func (m *UserManager) taskView(role *model.Role, taskID string) *TaskView {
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

// Login 加载/创建账号并刷新登录信息，登记在线。
// 有角色时再取角色基本信息一并返回（登录回包用）。
func (m *UserManager) Login(ctx context.Context, ses cellnet.Session, uid int64, account, ip, version string) (*model.User, []model.Role, error) {
	u, err := m.repo.Login(ctx, account, uid, ip, version)
	if err != nil {
		return nil, nil, err
	}
	var roles []model.Role
	if len(u.RoleIDs) > 0 {
		roles, err = m.repo.LoadRoles(ctx, account)
		if err != nil {
			return nil, nil, err
		}
	}
	m.users[uid] = &OnlineUser{UID: uid, Account: account, User: u, Session: ses}
	setOnlineUsers(len(m.users))
	return u, roles, nil
}

// MarkOnline gate 重连/断线恢复后补登记；内存缺失时从仓储恢复（RoleIDs 由 roles 派生，
// OnlineRole 不落库故为 nil，需客户端重新 EnterGame）
func (m *UserManager) MarkOnline(ctx context.Context, uid int64, account string, ses cellnet.Session) error {
	if ou, ok := m.users[uid]; ok {
		ou.Session = ses
		return nil
	}
	u, ok, err := m.repo.Load(ctx, account)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("user %q not found", account)
	}
	m.users[uid] = &OnlineUser{UID: uid, Account: account, User: u, Session: ses}
	setOnlineUsers(len(m.users))
	return nil
}

// Offline 下线：仅清理内存与在线记录（在线角色不落库，无需写库）
func (m *UserManager) Offline(uid int64) {
	ou, ok := m.users[uid]
	if !ok {
		return
	}
	delete(m.users, uid)
	ou.User.OnlineRole = nil
	setOnlineUsers(len(m.users))
}

// RemoveBySession gate 连接断开：仅摘除在线记录（不清在线角色，gate 重连会补登记）
func (m *UserManager) RemoveBySession(sessionID int64) []int64 {
	var removed []int64
	for uid, ou := range m.users {
		if ou.Session != nil && ou.Session.ID() == sessionID {
			delete(m.users, uid)
			removed = append(removed, uid)
		}
	}
	setOnlineUsers(len(m.users))
	return removed
}

// Get 取在线用户
func (m *UserManager) Get(uid int64) (*OnlineUser, bool) {
	ou, ok := m.users[uid]
	return ou, ok
}

// OnlineRole 取用户当前在线角色（未 EnterGame 返回 false）
func (m *UserManager) OnlineRole(uid int64) (*model.Role, bool) {
	ou, ok := m.users[uid]
	if !ok || ou.User.OnlineRole == nil {
		return nil, false
	}
	return ou.User.OnlineRole, true
}

// RoleByName 按角色名（全局唯一）查角色
func (m *UserManager) RoleByName(ctx context.Context, name string) (*model.Role, bool, error) {
	return m.repo.LoadRoleByName(ctx, name)
}

// FindOnlineByRole 按在线角色 ID 查所属 uid（公会推送命中）
func (m *UserManager) FindOnlineByRole(roleID int64) (int64, bool) {
	for uid, ou := range m.users {
		if ou.User.OnlineRole != nil && ou.User.OnlineRole.ID == roleID {
			return uid, true
		}
	}
	return 0, false
}

// OnlineUsers 返回当前进程在线用户快照（聊天世界频道广播用）
func (m *UserManager) OnlineUsers() []*OnlineUser {
	out := make([]*OnlineUser, 0, len(m.users))
	for _, ou := range m.users {
		out = append(out, ou)
	}
	return out
}

// UpdateRoleGuild 持久化角色公会 ID；在线角色同时更新内存。返回是否在线。
func (m *UserManager) UpdateRoleGuild(ctx context.Context, roleID, guildID int64) (bool, error) {
	if err := m.repo.UpdateRoleGuild(ctx, roleID, guildID); err != nil {
		return false, err
	}
	uid, ok := m.FindOnlineByRole(roleID)
	if !ok {
		return false, nil
	}
	if ou := m.users[uid]; ou != nil && ou.User.OnlineRole != nil {
		ou.User.OnlineRole.GuildID = guildID
	}
	return true, nil
}

// CreateRole 创建角色：全局 ID（Redis INCR）→ 仓储插入 → 回填内存 RoleIDs。
// name 为空回退账号名（同账号内唯一，由 Mongo 唯一索引兜底）。
func (m *UserManager) CreateRole(ctx context.Context, uid int64, name string) (*model.Role, error) {
	ou, ok := m.users[uid]
	if !ok {
		return nil, repo.ErrNotOnline
	}
	if name == "" {
		name = ou.Account
	}
	id, err := m.idgen.Next(ctx)
	if err != nil {
		return nil, fmt.Errorf("role id: %w", err)
	}
	r := &model.Role{ID: id, Account: ou.Account, Name: name, Level: 1}
	if err := m.repo.CreateRole(ctx, r); err != nil {
		return nil, err
	}
	ou.User.RoleIDs = append(ou.User.RoleIDs, r.ID)
	return r, nil
}

// EnterGame 进入游戏：加载角色完整数据并置为在线角色（仅内存）。
// roleID=0 仅当开关开启且账号尚无角色时自动创建默认角色。
func (m *UserManager) EnterGame(ctx context.Context, uid int64, roleID int64) (*model.Role, error) {
	ou, ok := m.users[uid]
	if !ok {
		return nil, repo.ErrNotOnline
	}
	if roleID == 0 {
		if !m.autoCreateRole {
			return nil, fmt.Errorf("role_id required")
		}
		if len(ou.User.RoleIDs) > 0 {
			return nil, fmt.Errorf("role_id required")
		}
		role, err := m.CreateRole(ctx, uid, ou.Account)
		if err != nil {
			return nil, err
		}
		ou.User.OnlineRole = role
		if err := m.syncTasks(ctx, uid, role, false); err != nil {
			log.Warnf("sync tasks uid=%d role=%d: %v", uid, role.ID, err)
		}
		if err := m.syncActivities(ctx, uid, role, true); err != nil {
			log.Warnf("sync activities uid=%d role=%d: %v", uid, role.ID, err)
		}
		m.notifyProgress(uid, role, 0)
		return role, nil
	}

	// 按 account 限定归属，加载完整角色数据
	role, ok, err := m.repo.LoadRole(ctx, ou.Account, roleID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("role %d not found", roleID)
	}
	ou.User.OnlineRole = role
	if err := m.syncTasks(ctx, uid, role, false); err != nil {
		log.Warnf("sync tasks uid=%d role=%d: %v", uid, role.ID, err)
	}
	if err := m.syncActivities(ctx, uid, role, true); err != nil {
		log.Warnf("sync activities uid=%d role=%d: %v", uid, role.ID, err)
	}
	m.notifyProgress(uid, role, 0)
	return role, nil
}

func (m *UserManager) GainExp(ctx context.Context, uid int64, amount int64) (*model.Role, int, error) {
	if amount <= 0 {
		return nil, 0, fmt.Errorf("exp amount must be > 0")
	}
	ou, ok := m.users[uid]
	if !ok || ou.User.OnlineRole == nil {
		return nil, 0, repo.ErrNotOnline
	}
	role := ou.User.OnlineRole
	if role.Exp > (1<<63-1)-amount {
		return nil, 0, fmt.Errorf("exp overflow")
	}

	exp := role.Exp + amount
	level := role.Level
	power := role.Power
	levelUps := 0
	for level < m.rules.MaxLevel {
		need := m.rules.ExpBase * int64(level)
		if need <= 0 || exp < need {
			break
		}
		exp -= need
		level++
		power += m.rules.PowerPerLevel
		levelUps++
	}
	if level >= m.rules.MaxLevel {
		exp = 0
	}

	updated := *role
	updated.Exp = exp
	updated.Level = level
	updated.Power = power
	if err := m.repo.UpdateRole(ctx, &updated); err != nil {
		return nil, 0, err
	}
	*role = updated
	gameExpGained.Add(float64(amount))
	if levelUps > 0 {
		gameLevelUps.Add(float64(levelUps))
		m.notifyProgress(uid, role, levelUps)
		if err := m.applyTaskEvent(ctx, uid, role, TaskEvent{Kind: TaskEventLevel, Value: int64(role.Level)}, true); err != nil {
			log.Warnf("apply task level event uid=%d role=%d: %v", uid, role.ID, err)
		}
		if err := m.syncActivities(ctx, uid, role, false); err != nil {
			log.Warnf("sync activities uid=%d role=%d: %v", uid, role.ID, err)
		}
	}
	return role, levelUps, nil
}

func (m *UserManager) SetAvatar(ctx context.Context, uid int64, avatar string) (*model.Role, error) {
	ou, ok := m.users[uid]
	if !ok || ou.User.OnlineRole == nil {
		return nil, repo.ErrNotOnline
	}
	role := ou.User.OnlineRole
	updated := *role
	updated.Avatar = avatar
	if err := m.repo.UpdateRole(ctx, &updated); err != nil {
		return nil, err
	}
	*role = updated
	m.notifyProgress(uid, role, 0)
	return role, nil
}
