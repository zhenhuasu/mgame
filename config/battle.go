package config

// Battle 独立战斗服务配置（config/battle.yaml）。
type Battle struct {
	Listen   string  `yaml:"listen"`
	LogLevel string  `yaml:"logLevel"`
	Log      Logging `yaml:"log"`
	Metrics  Metrics `yaml:"metrics"`
	// 服务器组 ID（必填；只接受同 serverId 的 world）
	ServerID string `yaml:"serverId"`
	// battle 实例 ID（注册到 etcd；空 = battle-<pid>）
	BattleID string `yaml:"battleId"`
	// 对外可达地址 host:port（空 = 回退 listen）
	Advertise string `yaml:"advertise"`
	// world↔battle 共享密钥（空 = 不校验，仅联调）
	Secret string `yaml:"secret"`
	// 服务注册与发现（etcd）
	Registry Registry `yaml:"registry"`
	// 战斗上限；与 world 本地战斗保持一致
	TickMs                 int64 `yaml:"tickMs"`
	MaxDurationSeconds     int64 `yaml:"maxDurationSeconds"`
	MaxCommandsPerTick     int32 `yaml:"maxCommandsPerTick"`
	MaxCommandsPerRoleTick int32 `yaml:"maxCommandsPerRoleTick"`
	MaxUnitsPerSide        int32 `yaml:"maxUnitsPerSide"`
}

func (b *Battle) ApplyDefaults() {
	if b.Listen == "" {
		b.Listen = "127.0.0.1:8911"
	}
	if b.LogLevel == "" {
		b.LogLevel = "debug"
	}
	if b.TickMs <= 0 {
		b.TickMs = 200
	}
	if b.MaxDurationSeconds <= 0 {
		b.MaxDurationSeconds = 30 * 60
	}
	if b.MaxCommandsPerTick <= 0 {
		b.MaxCommandsPerTick = 8
	}
	if b.MaxCommandsPerRoleTick <= 0 {
		b.MaxCommandsPerRoleTick = 4
	}
	if b.MaxUnitsPerSide <= 0 {
		b.MaxUnitsPerSide = 20
	}
}

// LoadBattle 加载独立战斗服务配置。
func LoadBattle(path string) (*Battle, error) {
	cfg := &Battle{}
	if err := LoadYAML(path, cfg); err != nil {
		return nil, err
	}
	cfg.ApplyDefaults()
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
	if cfg.ServerID == "" {
		return nil, errf("serverId required")
	}
	return cfg, nil
}
