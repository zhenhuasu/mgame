package model

import "time"

// 礼包配置状态。
const (
	GiftStatusDraft     = "draft"
	GiftStatusPublished = "published"
	GiftStatusDisabled  = "disabled"
)

// GiftPack 礼包配置；本期仅后台 CRUD，不实现兑换/发奖。
type GiftPack struct {
	ID           string     `bson:"_id" json:"id"`
	Code         string     `bson:"code" json:"code"`
	Name         string     `bson:"name" json:"name"`
	Rewards      []Reward   `bson:"rewards" json:"rewards"`
	Total        int32      `bson:"total" json:"total"` // 0 = 不限量
	PerRoleLimit int32      `bson:"per_role_limit" json:"per_role_limit"`
	StartAt      *time.Time `bson:"start_at,omitempty" json:"start_at,omitempty"`
	EndAt        *time.Time `bson:"end_at,omitempty" json:"end_at,omitempty"`
	Status       string     `bson:"status" json:"status"`
	UpdatedBy    string     `bson:"updated_by,omitempty" json:"updated_by,omitempty"`
	CreatedAt    time.Time  `bson:"created_at" json:"created_at"`
	UpdatedAt    time.Time  `bson:"updated_at" json:"updated_at"`
}
