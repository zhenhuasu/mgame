package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/zhenhuasu/mgame/center/model"
	"github.com/zhenhuasu/mgame/center/repo"
)

// ClientVersion 返回单平台/渠道版本检查。
func (m *Manager) ClientVersion(ctx context.Context, platform, channel, currentVersion string) (*ClientVersionView, error) {
	platform, channel = m.NormalizeClientQuery(platform, channel)
	ver, ok, err := m.repo.CurrentVersion(ctx, platform, channel)
	if err != nil || !ok {
		return nil, err
	}
	return buildVersionView(ver, currentVersion)
}

// ListVersions 管理端版本列表。
func (m *Manager) ListVersions(ctx context.Context, platform, channel string) ([]model.ClientVersion, error) {
	return m.repo.ListVersions(ctx, strings.TrimSpace(platform), strings.TrimSpace(channel))
}

// CreateVersion 管理端创建版本配置。
func (m *Manager) CreateVersion(ctx context.Context, in *model.ClientVersion, actor string) (*model.ClientVersion, error) {
	if in == nil {
		return nil, fmt.Errorf("%w: empty body", ErrBadRequest)
	}
	now := m.now().UTC()
	in.ID = ""
	in.CreatedAt = now
	in.UpdatedAt = now
	in.UpdatedBy = actor
	if in.PublishedAt.IsZero() {
		in.PublishedAt = now
	}
	if err := validateVersion(in); err != nil {
		return nil, err
	}
	if err := m.repo.CreateVersion(ctx, in); err != nil {
		return nil, err
	}
	return in, nil
}

// UpdateVersion 管理端更新版本配置。
func (m *Manager) UpdateVersion(ctx context.Context, id string, in *model.ClientVersion, actor string) (*model.ClientVersion, error) {
	old, ok, err := m.repo.VersionByID(ctx, id)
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
	if in.PublishedAt.IsZero() {
		in.PublishedAt = old.PublishedAt
	}
	if err := validateVersion(in); err != nil {
		return nil, err
	}
	if err := m.repo.UpdateVersion(ctx, in); err != nil {
		return nil, err
	}
	return in, nil
}

// DeleteVersion 管理端删除版本配置。
func (m *Manager) DeleteVersion(ctx context.Context, id string) error {
	ok, err := m.repo.DeleteVersion(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return repo.ErrNotFound
	}
	return nil
}

func buildVersionView(v *model.ClientVersion, current string) (*ClientVersionView, error) {
	view := &ClientVersionView{
		Platform: v.Platform, Channel: v.Channel, Latest: v.Version, Minimum: v.MinVersion,
		ForceUpdate: v.ForceUpdate, DownloadURL: v.DownloadURL, Notes: v.Notes,
	}
	if current == "" {
		return view, nil
	}
	cur, err := CompareVersion(current, v.Version)
	if err != nil {
		return nil, fmt.Errorf("%w: current version: %v", ErrBadRequest, err)
	}
	view.UpdateAvailable = cur < 0
	if v.MinVersion != "" {
		min, err := CompareVersion(current, v.MinVersion)
		if err != nil {
			configLog.Warnf("invalid stored min_version %q: %v", v.MinVersion, err)
		} else if min < 0 {
			view.ForceUpdate = true
		}
	}
	return view, nil
}

func validateVersion(v *model.ClientVersion) error {
	v.Platform = strings.ToLower(strings.TrimSpace(v.Platform))
	v.Channel = strings.ToLower(strings.TrimSpace(v.Channel))
	v.Version = strings.TrimSpace(v.Version)
	v.MinVersion = strings.TrimSpace(v.MinVersion)
	if v.Platform == "" || v.Channel == "" {
		return fmt.Errorf("%w: platform and channel required", ErrBadRequest)
	}
	if _, err := CompareVersion(v.Version, v.Version); err != nil {
		return fmt.Errorf("%w: version: %v", ErrBadRequest, err)
	}
	if v.MinVersion != "" {
		if _, err := CompareVersion(v.MinVersion, v.MinVersion); err != nil {
			return fmt.Errorf("%w: min_version: %v", ErrBadRequest, err)
		}
		if c, _ := CompareVersion(v.MinVersion, v.Version); c > 0 {
			return fmt.Errorf("%w: min_version must not exceed version", ErrBadRequest)
		}
	}
	if v.DownloadURL != "" {
		if err := validateHTTPURL(v.DownloadURL); err != nil {
			return fmt.Errorf("%w: download_url: %v", ErrBadRequest, err)
		}
	}
	return nil
}
