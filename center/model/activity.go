package model

import "time"

// 活动配置状态。
const (
	ActivityStatusDraft     = "draft"
	ActivityStatusPublished = "published"
	ActivityStatusEnded     = "ended"
)

// Reward 通用奖励（与现有任务/活动奖励结构一致）。
type Reward struct {
	Type  string `bson:"type" json:"type"` // item | currency
	ID    int64  `bson:"id" json:"id"`
	Count int64  `bson:"count" json:"count"`
}

// ActivitySchedule 与 data/proto/activities.proto 的 Schedule 对齐。
type ActivitySchedule struct {
	Type          string  `bson:"type" json:"type"` // fixed | weekly_range | weekly_daily | cycle
	StartAt       string  `bson:"start_at" json:"start_at"`
	EndAt         string  `bson:"end_at" json:"end_at"`
	AfterOpenDays int32   `bson:"after_open_days" json:"after_open_days"`
	StartWeekday  int32   `bson:"start_weekday" json:"start_weekday"`
	EndWeekday    int32   `bson:"end_weekday" json:"end_weekday"`
	Weekdays      []int32 `bson:"weekdays" json:"weekdays"`
	StartTime     string  `bson:"start_time" json:"start_time"`
	EndTime       string  `bson:"end_time" json:"end_time"`
	DurationDays  int32   `bson:"duration_days" json:"duration_days"`
	IntervalDays  int32   `bson:"interval_days" json:"interval_days"`
}

// ActivityConfig 中心服维护的游戏活动配置；本期不直接接入 activity 服务。
type ActivityConfig struct {
	ID            string           `bson:"_id" json:"id"`
	ActivityID    string           `bson:"activity_id" json:"activity_id"`
	Name          string           `bson:"name" json:"name"`
	Desc          string           `bson:"desc" json:"desc"`
	Schedule      ActivitySchedule `bson:"schedule" json:"schedule"`
	ConditionType string           `bson:"condition_type" json:"condition_type"`
	Target        int64            `bson:"target" json:"target"`
	Rewards       []Reward         `bson:"rewards" json:"rewards"`
	Status        string           `bson:"status" json:"status"`
	UpdatedBy     string           `bson:"updated_by,omitempty" json:"updated_by,omitempty"`
	CreatedAt     time.Time        `bson:"created_at" json:"created_at"`
	UpdatedAt     time.Time        `bson:"updated_at" json:"updated_at"`
}
