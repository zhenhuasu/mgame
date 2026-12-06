package service

import (
	"strings"
	"time"

	"github.com/zhenhuasu/mgame/center/discovery"
	"github.com/zhenhuasu/mgame/center/repo"
	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
)

// Manager 中心服配置业务逻辑。
type Manager struct {
	repo   repo.Repo
	client config.CenterClient
	gates  *discovery.Directory
	now    func() time.Time
}

var configLog = logx.New("center.service")

// NewManager 创建配置管理器。
func NewManager(r repo.Repo, client config.CenterClient, gates *discovery.Directory) *Manager {
	return &Manager{repo: r, client: client, gates: gates, now: time.Now}
}

// NormalizeClientQuery 填充客户端默认平台/渠道并做基础清洗。
func (m *Manager) NormalizeClientQuery(platform, channel string) (string, string) {
	platform = strings.ToLower(strings.TrimSpace(platform))
	channel = strings.ToLower(strings.TrimSpace(channel))
	if platform == "" {
		platform = m.client.DefaultPlatform
	}
	if channel == "" {
		channel = m.client.DefaultChannel
	}
	return platform, channel
}
