// Package service 业务逻辑：在线用户管理、角色创建与进入游戏
package service

import (
	cellnet "github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/game/model"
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
	StartingUnits []model.RoleWorldUnit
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
	repos          Repos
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
	online         *OnlineStore
	inventory      *InventoryService
}

// NewUserManager autoCreateRole：允许 EnterGame(role_id=0) 在无角色时自动建角
func NewUserManager(repos Repos, idgen *RoleIDGen, autoCreateRole bool, rules RoleRules) *UserManager {
	return &UserManager{
		repos:          repos,
		idgen:          idgen,
		autoCreateRole: autoCreateRole,
		rules:          rules,
		online:         newOnlineStore(),
		inventory:      NewInventoryService(repos.Inventory),
	}
}

func (m *UserManager) SetProgressNotifier(n ProgressNotifier) { m.notifier = n }

// SetTaskEngine 注入任务引擎（nil = 不启用任务系统）
func (m *UserManager) SetTaskEngine(e *TaskEngine) { m.taskEngine = e }

// ReplaceData 原子替换任务/道具引擎；仅允许在事件队列内调用（数据表热更）。
func (m *UserManager) ReplaceData(tasks *TaskEngine, items *ItemEngine) {
	m.taskEngine = tasks
	m.SetItemEngine(items)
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
