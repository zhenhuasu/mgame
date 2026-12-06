package repo

import (
	"context"
	"time"

	"github.com/zhenhuasu/mgame/center/model"
)

func (c *cached) CountAdmins(ctx context.Context) (int64, error) {
	return c.inner.CountAdmins(ctx)
}

func (c *cached) CreateAdmin(ctx context.Context, a *model.Admin) error {
	return c.inner.CreateAdmin(ctx, a)
}

func (c *cached) AdminByUsername(ctx context.Context, username string) (*model.Admin, bool, error) {
	return c.inner.AdminByUsername(ctx, username)
}

func (c *cached) AdminByID(ctx context.Context, id string) (*model.Admin, bool, error) {
	return c.inner.AdminByID(ctx, id)
}

func (c *cached) TouchAdminLogin(ctx context.Context, id string, at time.Time) error {
	return c.inner.TouchAdminLogin(ctx, id, at)
}
