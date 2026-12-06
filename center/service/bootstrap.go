package service

import (
	"context"
	"time"
)

// ClientVersionView 客户端版本检查响应。
type ClientVersionView struct {
	Platform        string `json:"platform"`
	Channel         string `json:"channel"`
	Latest          string `json:"latest"`
	Minimum         string `json:"minimum"`
	UpdateAvailable bool   `json:"update_available"`
	ForceUpdate     bool   `json:"force_update"`
	DownloadURL     string `json:"download_url"`
	Notes           string `json:"notes"`
}

// ClientHotUpdateView 客户端热更响应。
type ClientHotUpdateView struct {
	Version     string `json:"version"`
	MinVersion  string `json:"min_version"`
	URL         string `json:"url"`
	MD5         string `json:"md5"`
	Size        int64  `json:"size"`
	ForceUpdate bool   `json:"force_update"`
	Notes       string `json:"notes"`
}

// ClientServerView 客户端服务器列表项。
type ClientServerView struct {
	ServerID    string     `json:"server_id"`
	Name        string     `json:"name"`
	GateURL     string     `json:"gate_url"`
	Status      string     `json:"status"`
	Recommended bool       `json:"recommended"`
	OpenAt      *time.Time `json:"open_at,omitempty"`
}

// ClientBootstrap 客户端登录 gate 前的聚合配置。
type ClientBootstrap struct {
	ServerTime int64                `json:"server_time"`
	Version    *ClientVersionView   `json:"version,omitempty"`
	HotUpdate  *ClientHotUpdateView `json:"hot_update,omitempty"`
	Servers    []ClientServerView   `json:"servers"`
}

// ClientBootstrap 聚合返回版本、热更、服务器列表。
func (m *Manager) ClientBootstrap(ctx context.Context, platform, channel, currentVersion, clientIP string) (*ClientBootstrap, error) {
	platform, channel = m.NormalizeClientQuery(platform, channel)
	out := &ClientBootstrap{ServerTime: m.now().Unix(), Servers: []ClientServerView{}}

	ver, ok, err := m.repo.CurrentVersion(ctx, platform, channel)
	if err != nil {
		return nil, err
	}
	if ok {
		view, err := buildVersionView(ver, currentVersion)
		if err != nil {
			return nil, err
		}
		out.Version = view
	}

	hu, ok, err := m.repo.CurrentHotUpdate(ctx, platform, channel)
	if err != nil {
		return nil, err
	}
	if ok && ClientHotUpdateAvailable(currentVersion, hu) {
		out.HotUpdate = &ClientHotUpdateView{
			Version: hu.Version, MinVersion: hu.MinVersion, URL: hu.URL,
			MD5: hu.MD5, Size: hu.Size, ForceUpdate: hu.ForceUpdate, Notes: hu.Notes,
		}
	}

	out.Servers = m.clientServers(clientIP)
	return out, nil
}
