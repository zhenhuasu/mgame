package repo

import (
	"context"

	"github.com/zhenhuasu/mgame/center/model"
)

// ActivityRepo 活动配置仓储。
type ActivityRepo interface {
	ListActivities(ctx context.Context, status string) ([]model.ActivityConfig, error)
	ActivityByID(ctx context.Context, id string) (*model.ActivityConfig, bool, error)
	CreateActivity(ctx context.Context, a *model.ActivityConfig) error
	UpdateActivity(ctx context.Context, a *model.ActivityConfig) error
	DeleteActivity(ctx context.Context, id string) (bool, error)
}
