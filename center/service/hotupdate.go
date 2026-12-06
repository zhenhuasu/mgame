package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/zhenhuasu/mgame/center/model"
	"github.com/zhenhuasu/mgame/center/repo"
)

// ClientHotUpdateAvailable 判断当前版本是否需要热更。
func ClientHotUpdateAvailable(current string, h *model.HotUpdate) bool {
	if h == nil || current == "" {
		return false
	}
	c, err := CompareVersion(current, h.Version)
	if err != nil {
		return false
	}
	if c >= 0 {
		return false
	}
	if h.MinVersion != "" {
		if m, err := CompareVersion(current, h.MinVersion); err == nil && m < 0 {
			return false
		}
	}
	return true
}

// ClientHotUpdate 返回单平台/渠道热更配置。
func (m *Manager) ClientHotUpdate(ctx context.Context, platform, channel, currentVersion string) (*ClientHotUpdateView, error) {
	platform, channel = m.NormalizeClientQuery(platform, channel)
	hu, ok, err := m.repo.CurrentHotUpdate(ctx, platform, channel)
	if err != nil || !ok || !ClientHotUpdateAvailable(currentVersion, hu) {
		return nil, err
	}
	return &ClientHotUpdateView{
		Version: hu.Version, MinVersion: hu.MinVersion, URL: hu.URL,
		MD5: hu.MD5, Size: hu.Size, ForceUpdate: hu.ForceUpdate, Notes: hu.Notes,
	}, nil
}

// ListHotUpdates 管理端热更列表。
func (m *Manager) ListHotUpdates(ctx context.Context, platform, channel string) ([]model.HotUpdate, error) {
	return m.repo.ListHotUpdates(ctx, strings.TrimSpace(platform), strings.TrimSpace(channel))
}

// CreateHotUpdate 管理端创建热更配置。
func (m *Manager) CreateHotUpdate(ctx context.Context, in *model.HotUpdate, actor string) (*model.HotUpdate, error) {
	if in == nil {
		return nil, fmt.Errorf("%w: empty body", ErrBadRequest)
	}
	now := m.now().UTC()
	in.ID = ""
	in.CreatedAt = now
	in.UpdatedAt = now
	in.UpdatedBy = actor
	if err := validateHotUpdate(in); err != nil {
		return nil, err
	}
	if err := m.repo.CreateHotUpdate(ctx, in); err != nil {
		return nil, err
	}
	return in, nil
}

// UpdateHotUpdate 管理端更新热更配置。
func (m *Manager) UpdateHotUpdate(ctx context.Context, id string, in *model.HotUpdate, actor string) (*model.HotUpdate, error) {
	old, ok, err := m.repo.HotUpdateByID(ctx, id)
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
	if err := validateHotUpdate(in); err != nil {
		return nil, err
	}
	if err := m.repo.UpdateHotUpdate(ctx, in); err != nil {
		return nil, err
	}
	return in, nil
}

// DeleteHotUpdate 管理端删除热更配置。
func (m *Manager) DeleteHotUpdate(ctx context.Context, id string) error {
	ok, err := m.repo.DeleteHotUpdate(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return repo.ErrNotFound
	}
	return nil
}

func validateHotUpdate(h *model.HotUpdate) error {
	h.Platform = strings.ToLower(strings.TrimSpace(h.Platform))
	h.Channel = strings.ToLower(strings.TrimSpace(h.Channel))
	h.Version = strings.TrimSpace(h.Version)
	h.MinVersion = strings.TrimSpace(h.MinVersion)
	if h.Platform == "" || h.Channel == "" {
		return fmt.Errorf("%w: platform and channel required", ErrBadRequest)
	}
	if _, err := CompareVersion(h.Version, h.Version); err != nil {
		return fmt.Errorf("%w: version: %v", ErrBadRequest, err)
	}
	if h.MinVersion != "" {
		if _, err := CompareVersion(h.MinVersion, h.MinVersion); err != nil {
			return fmt.Errorf("%w: min_version: %v", ErrBadRequest, err)
		}
	}
	if err := validateHTTPURL(h.URL); err != nil {
		return fmt.Errorf("%w: url: %v", ErrBadRequest, err)
	}
	if strings.TrimSpace(h.MD5) == "" {
		return fmt.Errorf("%w: md5 required", ErrBadRequest)
	}
	if h.Size < 0 {
		return fmt.Errorf("%w: size must be >= 0", ErrBadRequest)
	}
	return nil
}
