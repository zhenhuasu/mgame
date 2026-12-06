package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/zhenhuasu/mgame/center/model"
	"github.com/zhenhuasu/mgame/center/repo"
)

// ListActivities 管理端活动列表。
func (m *Manager) ListActivities(ctx context.Context, status string) ([]model.ActivityConfig, error) {
	return m.repo.ListActivities(ctx, strings.TrimSpace(status))
}

// CreateActivity 管理端创建活动。
func (m *Manager) CreateActivity(ctx context.Context, in *model.ActivityConfig, actor string) (*model.ActivityConfig, error) {
	if in == nil {
		return nil, fmt.Errorf("%w: empty body", ErrBadRequest)
	}
	now := m.now().UTC()
	in.ID = ""
	in.CreatedAt = now
	in.UpdatedAt = now
	in.UpdatedBy = actor
	if err := validateActivity(in); err != nil {
		return nil, err
	}
	if err := m.repo.CreateActivity(ctx, in); err != nil {
		return nil, err
	}
	return in, nil
}

// UpdateActivity 管理端更新活动。
func (m *Manager) UpdateActivity(ctx context.Context, id string, in *model.ActivityConfig, actor string) (*model.ActivityConfig, error) {
	old, ok, err := m.repo.ActivityByID(ctx, id)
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
	if err := validateActivity(in); err != nil {
		return nil, err
	}
	if err := m.repo.UpdateActivity(ctx, in); err != nil {
		return nil, err
	}
	return in, nil
}

// DeleteActivity 管理端删除活动。
func (m *Manager) DeleteActivity(ctx context.Context, id string) error {
	ok, err := m.repo.DeleteActivity(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return repo.ErrNotFound
	}
	return nil
}

func validateActivity(a *model.ActivityConfig) error {
	a.ActivityID = strings.TrimSpace(a.ActivityID)
	a.Name = strings.TrimSpace(a.Name)
	a.Desc = strings.TrimSpace(a.Desc)
	a.ConditionType = strings.ToLower(strings.TrimSpace(a.ConditionType))
	a.Status = strings.TrimSpace(a.Status)
	a.Schedule.Type = strings.TrimSpace(a.Schedule.Type)
	if a.ActivityID == "" || a.Name == "" {
		return fmt.Errorf("%w: activity_id and name required", ErrBadRequest)
	}
	switch a.ConditionType {
	case "level", "login":
	default:
		return fmt.Errorf("%w: condition_type must be level|login", ErrBadRequest)
	}
	if a.Target <= 0 {
		return fmt.Errorf("%w: target must be > 0", ErrBadRequest)
	}
	if a.Status == "" {
		a.Status = model.ActivityStatusDraft
	}
	switch a.Status {
	case model.ActivityStatusDraft, model.ActivityStatusPublished, model.ActivityStatusEnded:
	default:
		return fmt.Errorf("%w: invalid activity status %q", ErrBadRequest, a.Status)
	}
	switch a.Schedule.Type {
	case "fixed", "weekly_range", "weekly_daily", "cycle":
	default:
		return fmt.Errorf("%w: invalid schedule.type %q", ErrBadRequest, a.Schedule.Type)
	}
	if err := validateRewards(a.Rewards); err != nil {
		return err
	}
	return nil
}
