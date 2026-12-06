package repo

import (
	"context"

	"github.com/zhenhuasu/mgame/center/model"
)

func (c *cached) ListVersions(ctx context.Context, platform, channel string) ([]model.ClientVersion, error) {
	return c.inner.ListVersions(ctx, platform, channel)
}

func (c *cached) CurrentVersion(ctx context.Context, platform, channel string) (*model.ClientVersion, bool, error) {
	key := c.prefix + "data:version:" + platform + ":" + channel + ":" + c.configVersion(ctx, cacheKindVersion)
	var v model.ClientVersion
	if c.getJSON(ctx, key, &v) {
		return &v, true, nil
	}
	vp, ok, err := c.inner.CurrentVersion(ctx, platform, channel)
	if err != nil || !ok {
		return vp, ok, err
	}
	c.setJSON(ctx, key, vp)
	return vp, true, nil
}

func (c *cached) VersionByID(ctx context.Context, id string) (*model.ClientVersion, bool, error) {
	return c.inner.VersionByID(ctx, id)
}

func (c *cached) CreateVersion(ctx context.Context, v *model.ClientVersion) error {
	if err := c.inner.CreateVersion(ctx, v); err != nil {
		return err
	}
	c.bump(ctx, cacheKindVersion)
	return nil
}

func (c *cached) UpdateVersion(ctx context.Context, v *model.ClientVersion) error {
	if err := c.inner.UpdateVersion(ctx, v); err != nil {
		return err
	}
	c.bump(ctx, cacheKindVersion)
	return nil
}

func (c *cached) DeleteVersion(ctx context.Context, id string) (bool, error) {
	ok, err := c.inner.DeleteVersion(ctx, id)
	if err == nil && ok {
		c.bump(ctx, cacheKindVersion)
	}
	return ok, err
}
