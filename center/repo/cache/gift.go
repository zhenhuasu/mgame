package cache

import (
	"context"

	"github.com/zhenhuasu/mgame/center/model"
)

func (c *Repo) ListGifts(ctx context.Context, status string) ([]model.GiftPack, error) {
	return c.inner.ListGifts(ctx, status)
}

func (c *Repo) GiftByID(ctx context.Context, id string) (*model.GiftPack, bool, error) {
	return c.inner.GiftByID(ctx, id)
}

func (c *Repo) CreateGift(ctx context.Context, g *model.GiftPack) error {
	return c.inner.CreateGift(ctx, g)
}

func (c *Repo) UpdateGift(ctx context.Context, g *model.GiftPack) error {
	return c.inner.UpdateGift(ctx, g)
}

func (c *Repo) DeleteGift(ctx context.Context, id string) (bool, error) {
	return c.inner.DeleteGift(ctx, id)
}
