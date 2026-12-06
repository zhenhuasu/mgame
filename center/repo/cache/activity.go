package cache

import (
	"context"

	"github.com/zhenhuasu/mgame/center/model"
)

func (c *Repo) ListActivities(ctx context.Context, status string) ([]model.ActivityConfig, error) {
	return c.inner.ListActivities(ctx, status)
}

func (c *Repo) ActivityByID(ctx context.Context, id string) (*model.ActivityConfig, bool, error) {
	return c.inner.ActivityByID(ctx, id)
}

func (c *Repo) CreateActivity(ctx context.Context, a *model.ActivityConfig) error {
	return c.inner.CreateActivity(ctx, a)
}

func (c *Repo) UpdateActivity(ctx context.Context, a *model.ActivityConfig) error {
	return c.inner.UpdateActivity(ctx, a)
}

func (c *Repo) DeleteActivity(ctx context.Context, id string) (bool, error) {
	return c.inner.DeleteActivity(ctx, id)
}
