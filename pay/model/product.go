// Package model 支付领域模型。
package model

import "github.com/zhenhuasu/mgame/gamedata"

const (
	PlatformApple  = "apple"
	PlatformGoogle = "google"
)

type ProductType = gamedata.PaymentProductType

const (
	ProductTypeConsumable    = gamedata.PaymentProductTypeConsumable
	ProductTypeNonConsumable = gamedata.PaymentProductTypeNonConsumable
	ProductTypeSubscription  = gamedata.PaymentProductTypeSubscription
)

// Reward 支付奖励（与 game 道具/货币类型对齐：1=道具，2=货币）。
type Reward struct {
	Type  gamedata.RewardType `bson:"type"`
	ID    int64               `bson:"id"`
	Count int64               `bson:"count"`
}

// Product 支付商品定义（来自 Excel 生成的 payments.pb）。
type Product struct {
	ID              string      `bson:"id"`
	Name            string      `bson:"name"`
	Desc            string      `bson:"desc"`
	Type            ProductType `bson:"type"`
	AppleProductID  string      `bson:"apple_product_id,omitempty"`
	GoogleProductID string      `bson:"google_product_id,omitempty"`
	Price           int64       `bson:"price"`
	Currency        string      `bson:"currency"`
	Rewards         []Reward    `bson:"rewards"`
	Enabled         bool        `bson:"enabled"`
}

// StoreProductID 返回指定平台的商店商品 ID。
func (p Product) StoreProductID(platform string) string {
	switch platform {
	case PlatformApple:
		return p.AppleProductID
	case PlatformGoogle:
		return p.GoogleProductID
	default:
		return ""
	}
}
