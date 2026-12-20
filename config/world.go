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
	// 世界配置版本；地形/据点/静态规则变化时递增，启动时与 world_meta 校验
	WorldConfigVersion int32 `yaml:"worldConfigVersion"`
	// 地图 chunk 边长；必须能整除地图宽高
	ChunkSize int32 `yaml:"chunkSize"`
	// 单进程逻辑分片数与 worker 数（不涉及多实例 owner 迁移）
	ChunkShards          int   `yaml:"chunkShards"`
	RoleShards           int   `yaml:"roleShards"`
	BattleShards         int   `yaml:"battleShards"`
	PathWorkers          int   `yaml:"pathWorkers"`
	PersistWorkers       int   `yaml:"persistWorkers"`
	PersistBatch         int   `yaml:"persistBatch"`
	PersistIntervalMs    int64 `yaml:"persistIntervalMs"`
	ViewportBatchMs      int64 `yaml:"viewportBatchMs"`
	CheckpointTicks      int32 `yaml:"checkpointTicks"`
	CheckpointIntervalMs int64 `yaml:"checkpointIntervalMs"`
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
	Rally  WorldRally  `yaml:"rally"`
	Battle WorldBattle `yaml:"battle"`
	Replay WorldReplay `yaml:"replay"`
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

// WorldRally 集结相关参数。
type WorldRally struct {
	MaxPerRole        int32 `yaml:"maxPerRole"`
	MaxMembers        int32 `yaml:"maxMembers"`
	RecruitTTLSeconds int64 `yaml:"recruitTtlSeconds"`
}

// WorldBattle 实时战斗参数。
type WorldBattle struct {
	TickMs       int64 `yaml:"tickMs"`
	MaxDurationS int64 `yaml:"maxDurationSeconds"`
	// Mode=local 在 world 内运行；remote 通过 battle 服务运行，失败可回退 local。
	Mode string `yaml:"mode"`
	// Remote 兼容旧配置；mode 为空且 remote=true 时等价 mode=remote。
	Remote bool `yaml:"remote"`
	// battle 服务地址（registry 未启用时使用）与共享密钥
	Servers   []string `yaml:"servers"`
	Secret    string   `yaml:"secret"`
	ServiceID string   `yaml:"serviceId"`
	// 每 tick 最大指令数与单角色上限
	MaxCommandsPerTick     int32 `yaml:"maxCommandsPerTick"`
	MaxCommandsPerRoleTick int32 `yaml:"maxCommandsPerRoleTick"`
}

// WorldReplay 战斗回放/指令日志参数。
type WorldReplay struct {
	Enabled       bool  `yaml:"enabled"`
	RetentionDays int32 `yaml:"retentionDays"`
	KeyframeTicks int32 `yaml:"keyframeTicks"`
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
		m.MaxPathSteps = 2048
	}
	if m.MaxUnitsPerSide <= 0 {
		m.MaxUnitsPerSide = 20
	}
	if m.CollectMaxMs <= 0 {
		m.CollectMaxMs = 6 * 60 * 60 * 1000
	}
}

func (r *WorldRally) ApplyDefaults() {
	if r.MaxPerRole <= 0 {
		r.MaxPerRole = 4
	}
	if r.MaxMembers <= 0 {
		r.MaxMembers = 5
	}
	if r.RecruitTTLSeconds <= 0 {
		r.RecruitTTLSeconds = 600
	}
}

func (b *WorldBattle) ApplyDefaults() {
	if b.TickMs <= 0 {
		b.TickMs = 200
	}
	if b.MaxDurationS <= 0 {
		b.MaxDurationS = 30 * 60
	}
	if b.Mode == "" {
		if b.Remote {
			b.Mode = "remote"
		} else {
			b.Mode = "local"
		}
	}
	if b.Mode != "local" && b.Mode != "remote" {
		b.Mode = "local"
	}
	if b.MaxCommandsPerTick <= 0 {
		b.MaxCommandsPerTick = 8
	}
	if b.MaxCommandsPerRoleTick <= 0 {
		b.MaxCommandsPerRoleTick = 4
	}
	if b.ServiceID == "" {
		b.ServiceID = "battle-1"
	}
}

func (r *WorldReplay) ApplyDefaults() {
	if r.RetentionDays <= 0 {
		r.RetentionDays = 7
	}
	if r.KeyframeTicks <= 0 {
		r.KeyframeTicks = 50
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
	cfg.Rally.ApplyDefaults()
	cfg.Battle.ApplyDefaults()
	cfg.Replay.ApplyDefaults()
	cfg.Outbox.ApplyDefaults()
	if cfg.WorldConfigVersion <= 0 {
		cfg.WorldConfigVersion = 1
	}
	if cfg.ChunkShards <= 0 {
		cfg.ChunkShards = 16
	}
	if cfg.RoleShards <= 0 {
		cfg.RoleShards = 16
	}
	if cfg.BattleShards <= 0 {
		cfg.BattleShards = 8
	}
	if cfg.PathWorkers <= 0 {
		cfg.PathWorkers = 4
	}
	if cfg.PersistWorkers <= 0 {
		cfg.PersistWorkers = 2
	}
	if cfg.PersistBatch <= 0 {
		cfg.PersistBatch = 256
	}
	if cfg.PersistIntervalMs <= 0 {
		cfg.PersistIntervalMs = 1000
	}
	if cfg.ViewportBatchMs <= 0 {
		cfg.ViewportBatchMs = 200
	}
	if cfg.CheckpointTicks <= 0 {
		cfg.CheckpointTicks = 10
	}
	if cfg.CheckpointIntervalMs <= 0 {
		cfg.CheckpointIntervalMs = 2000
	}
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
