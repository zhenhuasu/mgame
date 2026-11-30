package model

// GoodsKind 道具/货币类别（与任务奖励类型共用）
type GoodsKind = TaskRewardType

const (
	GoodsItem     = RewardTypeItem     // 道具
	GoodsCurrency = RewardTypeCurrency // 货币
)

// RoleItem 角色道具（内嵌 roles 文档，按 ItemID 唯一、可堆叠）
type RoleItem struct {
	ItemID int64 `json:"item_id"`
	Count  int64 `json:"count"`
}

// RoleCurrency 角色货币钱包（内嵌 roles 文档，按 CurrencyID 唯一）
type RoleCurrency struct {
	CurrencyID int64 `json:"currency_id"`
	Count      int64 `json:"count"`
}
