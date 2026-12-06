package repo

import (
	"context"

	"github.com/zhenhuasu/mgame/center/model"
)

func (c *cached) ListActivities(ctx context.Context, status string) ([]model.ActivityConfig, error) {
	return c.inner.ListActivities(ctx, status)
}

func (c *cached) ActivityByID(ctx context.Context, id string) (*model.ActivityConfig, bool, error) {
	return c.inner.ActivityByID(ctx, id)
}

func (c *cached) CreateActivity(ctx context.Context, a *model.ActivityConfig) error {
	return c.inner.CreateActivity(ctx, a)
}

func (c *cached) UpdateActivity(ctx context.Context, a *model.ActivityConfig) error {
	return c.inner.UpdateActivity(ctx, a)
}

func (c *cached) DeleteActivity(ctx context.Context, id string) (bool, error) {
	return c.inner.DeleteActivity(ctx, id)
}
