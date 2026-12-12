// Package model 支付领域模型。
package model

import (
	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
)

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

// StoreProductID 返回指定平台的商店商品 ID。
func StoreProductID(p *datapb.PaymentProduct, platform string) string {
	switch platform {
	case PlatformApple:
		return p.AppleProductId
	case PlatformGoogle:
		return p.GoogleProductId
	default:
		return ""
	}
}
