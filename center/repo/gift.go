package repo

import (
	"context"

	"github.com/zhenhuasu/mgame/center/model"
)

// GiftRepo 礼包配置仓储。
type GiftRepo interface {
	ListGifts(ctx context.Context, status string) ([]model.GiftPack, error)
	GiftByID(ctx context.Context, id string) (*model.GiftPack, bool, error)
	CreateGift(ctx context.Context, g *model.GiftPack) error
	UpdateGift(ctx context.Context, g *model.GiftPack) error
	DeleteGift(ctx context.Context, id string) (bool, error)
}
