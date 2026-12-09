package model

import "github.com/zhenhuasu/mgame/gamedata"

// TaskStatus 任务状态（与 proto TaskStatus 对应）
type TaskStatus int32

const (
	TaskInProgress TaskStatus = 0 // 进行中
	TaskCompleted  TaskStatus = 1 // 已完成（可领奖）
	TaskRewarded   TaskStatus = 2 // 已领取
)

// RoleTask 角色任务进度（内嵌 roles 文档，按 TaskID 唯一）
type RoleTask struct {
	TaskID   string     `json:"task_id"`
	Progress int64      `json:"progress"`
	Status   TaskStatus `json:"status"`
}

// TaskRewardType 任务奖励类型（道具系统预留）
type TaskRewardType = gamedata.RewardType

const (
	RewardTypeNone     TaskRewardType = 0
	RewardTypeItem                    = gamedata.RewardTypeItem     // 道具
	RewardTypeCurrency                = gamedata.RewardTypeCurrency // 货币
)

// TaskReward 任务奖励（类型 + 道具/货币 ID + 数量）
type TaskReward struct {
	Type  TaskRewardType `json:"type"`
	ID    int64          `json:"id"`
	Count int64          `json:"count"`
}
