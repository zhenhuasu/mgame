package repo

import (
	"context"

	"github.com/zhenhuasu/mgame/center/model"
)

func (c *cached) ListGifts(ctx context.Context, status string) ([]model.GiftPack, error) {
	return c.inner.ListGifts(ctx, status)
}

func (c *cached) GiftByID(ctx context.Context, id string) (*model.GiftPack, bool, error) {
	return c.inner.GiftByID(ctx, id)
}

func (c *cached) CreateGift(ctx context.Context, g *model.GiftPack) error {
	return c.inner.CreateGift(ctx, g)
}

func (c *cached) UpdateGift(ctx context.Context, g *model.GiftPack) error {
	return c.inner.UpdateGift(ctx, g)
}

func (c *cached) DeleteGift(ctx context.Context, id string) (bool, error) {
	return c.inner.DeleteGift(ctx, id)
}
