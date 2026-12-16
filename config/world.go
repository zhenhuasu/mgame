package config

import (
	"fmt"
	"os"
)

// World 大地图服务配置（config/world.yaml）。
type World struct {
	// game 连入的监听地址，如 127.0.0.1:8910
	Listen string `yaml:"listen"`
	// 日志级别: debug | info | warn | error（空 = debug）
	LogLevel string  `yaml:"logLevel"`
	Log      Logging `yaml:"log"`
	Metrics  Metrics `yaml:"metrics"`
	// 服务器组 ID（必填；只接受同 serverId 的 game）
	ServerID string `yaml:"serverId"`
	// 世界 ID；对应 world.xlsx 中的行 id
	WorldID int64 `yaml:"worldId"`
	// 地图版本；变化时必须递增，并会改变静态地形
	MapVersion int32 `yaml:"mapVersion"`
	// 地图 chunk 边长；必须能整除地图宽高
	ChunkSize int32 `yaml:"chunkSize"`
	// 客户端一次视口请求允许的最大 chunk 半径
	MaxViewportRadius int32 `yaml:"maxViewportRadius"`
	// game↔world 共享密钥（RegisterWorld HMAC；空 = 不校验，仅联调）
	WorldSecret string `yaml:"worldSecret"`
	// 实例标识（注册到 etcd；空 = world-<pid> 自动生成）
	WorldIDTag string `yaml:"worldIdTag"`
	// 对外可达地址 host:port（注册到 etcd 用；空 = 回退 listen）
	Advertise string `yaml:"advertise"`
	// 服务注册与发现（etcd），空 endpoints = 不启用
	Registry Registry `yaml:"registry"`
	// MongoDB 连接（world_tiles/world_cities 唯一持久层）；uri 空 = 启动失败
	Mongo Mongo `yaml:"mongo"`
	// Redis 连接（chunk 热缓存）；addr 空 = 启动失败
	Redis Redis `yaml:"redis"`
	// 世界/兵种/技能数据目录
	Data WorldDataConfig `yaml:"data"`
	// 行军/战斗/采集参数
	March  WorldMarch  `yaml:"march"`
	Battle WorldBattle `yaml:"battle"`
	// world → game 可靠事件 outbox 参数
	Outbox WorldOutbox `yaml:"outbox"`
}

// WorldMarch 行军与采集参数。
type WorldMarch struct {
	MsPerTile       int64 `yaml:"msPerTile"`
	MaxPerRole      int32 `yaml:"maxPerRole"`
	MaxPathSteps    int32 `yaml:"maxPathSteps"`
	MaxUnitsPerSide int32 `yaml:"maxUnitsPerSide"`
	CollectMaxMs    int64 `yaml:"collectMaxMs"`
}

// WorldBattle 实时战斗参数。
type WorldBattle struct {
	TickMs       int64 `yaml:"tickMs"`
	MaxDurationS int64 `yaml:"maxDurationSeconds"`
	Remote       bool  `yaml:"remote"`
}

// WorldOutbox 可靠事件参数。
type WorldOutbox struct {
	RetryMs     int64 `yaml:"retryMs"`
	Batch       int   `yaml:"batch"`
	MaxAttempts int32 `yaml:"maxAttempts"`
}

func (m *WorldMarch) ApplyDefaults() {
	if m.MsPerTile <= 0 {
		m.MsPerTile = 1000
	}
	if m.MaxPerRole <= 0 {
		m.MaxPerRole = 4
	}
	if m.MaxPathSteps <= 0 {
		m.MaxPathSteps = 512
	}
	if m.MaxUnitsPerSide <= 0 {
		m.MaxUnitsPerSide = 20
	}
	if m.CollectMaxMs <= 0 {
		m.CollectMaxMs = 6 * 60 * 60 * 1000
	}
}

func (b *WorldBattle) ApplyDefaults() {
	if b.TickMs <= 0 {
		b.TickMs = 200
	}
	if b.MaxDurationS <= 0 {
		b.MaxDurationS = 30 * 60
	}
}

func (o *WorldOutbox) ApplyDefaults() {
	if o.RetryMs <= 0 {
		o.RetryMs = 2000
	}
	if o.Batch <= 0 {
		o.Batch = 100
	}
	if o.MaxAttempts <= 0 {
		o.MaxAttempts = 8
	}
}

// WorldDataConfig 大地图数据表目录。
type WorldDataConfig struct {
	Dir string `yaml:"dir"`
}

// LoadWorld 加载大地图服务配置。
func LoadWorld(path string) (*World, error) {
	cfg := &World{}
	if err := LoadYAML(path, cfg); err != nil {
		return nil, err
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8910"
	}
	if cfg.LogLevel == "" {
		cfg.LogLevel = "debug"
	}
	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return nil, errf("logLevel must be debug|info|warn|error, got %q", cfg.LogLevel)
	}
	cfg.Log.ApplyDefaults()
	if err := cfg.Log.Validate(); err != nil {
		return nil, err
	}
	cfg.Metrics.ApplyDefaults()
	if err := cfg.Metrics.Validate(); err != nil {
		return nil, err
	}
	cfg.Registry.ApplyDefaults()
	cfg.Mongo.ApplyDefaults()
	cfg.March.ApplyDefaults()
	cfg.Battle.ApplyDefaults()
	cfg.Outbox.ApplyDefaults()
	if cfg.WorldID <= 0 {
		cfg.WorldID = 1
	}
	if cfg.MapVersion <= 0 {
		cfg.MapVersion = 1
	}
	if cfg.ChunkSize <= 0 {
		cfg.ChunkSize = 64
	}
	if cfg.MaxViewportRadius <= 0 {
		cfg.MaxViewportRadius = 3
	}
	if cfg.Data.Dir == "" {
		cfg.Data.Dir = "data/generated"
	}
	if !cfg.Mongo.Enabled() {
		return nil, errf("mongo.uri required")
	}
	if !cfg.Redis.Enabled() {
		return nil, errf("redis.addr required")
	}
	if cfg.ServerID == "" {
		return nil, errf("serverId required")
	}
	if cfg.Advertise == "" {
		cfg.Advertise = cfg.Listen
	}
	if cfg.WorldIDTag == "" {
		cfg.WorldIDTag = fmt.Sprintf("world-%d", os.Getpid())
	}
	return cfg, nil
}
