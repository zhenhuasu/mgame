package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/zhenhuasu/mgame/center/model"
	"github.com/zhenhuasu/mgame/center/repo"
)

// ListGifts 管理端礼包列表。
func (m *Manager) ListGifts(ctx context.Context, status string) ([]model.GiftPack, error) {
	return m.repo.ListGifts(ctx, strings.TrimSpace(status))
}

// CreateGift 管理端创建礼包。
func (m *Manager) CreateGift(ctx context.Context, in *model.GiftPack, actor string) (*model.GiftPack, error) {
	if in == nil {
		return nil, fmt.Errorf("%w: empty body", ErrBadRequest)
	}
	now := m.now().UTC()
	in.ID = ""
	in.CreatedAt = now
	in.UpdatedAt = now
	in.UpdatedBy = actor
	if err := validateGift(in); err != nil {
		return nil, err
	}
	if err := m.repo.CreateGift(ctx, in); err != nil {
		return nil, err
	}
	return in, nil
}

// UpdateGift 管理端更新礼包。
func (m *Manager) UpdateGift(ctx context.Context, id string, in *model.GiftPack, actor string) (*model.GiftPack, error) {
	old, ok, err := m.repo.GiftByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, repo.ErrNotFound
	}
	if in == nil {
		return nil, fmt.Errorf("%w: empty body", ErrBadRequest)
	}
	in.ID = old.ID
	in.CreatedAt = old.CreatedAt
	in.UpdatedAt = m.now().UTC()
	in.UpdatedBy = actor
	if err := validateGift(in); err != nil {
		return nil, err
	}
	if err := m.repo.UpdateGift(ctx, in); err != nil {
		return nil, err
	}
	return in, nil
}

// DeleteGift 管理端删除礼包。
func (m *Manager) DeleteGift(ctx context.Context, id string) error {
	ok, err := m.repo.DeleteGift(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return repo.ErrNotFound
	}
	return nil
}

func validateGift(g *model.GiftPack) error {
	g.Code = strings.TrimSpace(g.Code)
	g.Name = strings.TrimSpace(g.Name)
	g.Status = strings.TrimSpace(g.Status)
	if g.Code == "" || g.Name == "" {
		return fmt.Errorf("%w: code and name required", ErrBadRequest)
	}
	if g.Status == "" {
		g.Status = model.GiftStatusDraft
	}
	switch g.Status {
	case model.GiftStatusDraft, model.GiftStatusPublished, model.GiftStatusDisabled:
	default:
		return fmt.Errorf("%w: invalid gift status %q", ErrBadRequest, g.Status)
	}
	if g.Total < 0 || g.PerRoleLimit < 0 {
		return fmt.Errorf("%w: total/per_role_limit must be >= 0", ErrBadRequest)
	}
	if g.StartAt != nil && g.EndAt != nil && !g.StartAt.Before(*g.EndAt) {
		return fmt.Errorf("%w: start_at must be before end_at", ErrBadRequest)
	}
	return validateRewards(g.Rewards)
}
