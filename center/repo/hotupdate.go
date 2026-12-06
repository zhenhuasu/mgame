package repo

import (
	"context"

	"github.com/zhenhuasu/mgame/center/model"
)

// HotUpdateRepo 客户端热更仓储。
type HotUpdateRepo interface {
	ListHotUpdates(ctx context.Context, platform, channel string) ([]model.HotUpdate, error)
	CurrentHotUpdate(ctx context.Context, platform, channel string) (*model.HotUpdate, bool, error)
	HotUpdateByID(ctx context.Context, id string) (*model.HotUpdate, bool, error)
	CreateHotUpdate(ctx context.Context, h *model.HotUpdate) error
	UpdateHotUpdate(ctx context.Context, h *model.HotUpdate) error
	DeleteHotUpdate(ctx context.Context, id string) (bool, error)
}
