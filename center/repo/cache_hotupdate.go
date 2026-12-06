package repo

import (
	"context"

	"github.com/zhenhuasu/mgame/center/model"
)

func (c *cached) ListHotUpdates(ctx context.Context, platform, channel string) ([]model.HotUpdate, error) {
	return c.inner.ListHotUpdates(ctx, platform, channel)
}

func (c *cached) CurrentHotUpdate(ctx context.Context, platform, channel string) (*model.HotUpdate, bool, error) {
	key := c.prefix + "data:hotupdate:" + platform + ":" + channel + ":" + c.configVersion(ctx, cacheKindHotUpdate)
	var h model.HotUpdate
	if c.getJSON(ctx, key, &h) {
		return &h, true, nil
	}
	hp, ok, err := c.inner.CurrentHotUpdate(ctx, platform, channel)
	if err != nil || !ok {
		return hp, ok, err
	}
	c.setJSON(ctx, key, hp)
	return hp, true, nil
}

func (c *cached) HotUpdateByID(ctx context.Context, id string) (*model.HotUpdate, bool, error) {
	return c.inner.HotUpdateByID(ctx, id)
}

func (c *cached) CreateHotUpdate(ctx context.Context, h *model.HotUpdate) error {
	if err := c.inner.CreateHotUpdate(ctx, h); err != nil {
		return err
	}
	c.bump(ctx, cacheKindHotUpdate)
	return nil
}

func (c *cached) UpdateHotUpdate(ctx context.Context, h *model.HotUpdate) error {
	if err := c.inner.UpdateHotUpdate(ctx, h); err != nil {
		return err
	}
	c.bump(ctx, cacheKindHotUpdate)
	return nil
}

func (c *cached) DeleteHotUpdate(ctx context.Context, id string) (bool, error) {
	ok, err := c.inner.DeleteHotUpdate(ctx, id)
	if err == nil && ok {
		c.bump(ctx, cacheKindHotUpdate)
	}
	return ok, err
}
