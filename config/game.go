package config

import (
	"fmt"
	"os"
	"time"
)

// Game 游戏服务配置（config/game.yaml）
type Game struct {
	// gate 连入的监听地址，如 127.0.0.1:8901
	Listen string `yaml:"listen"`
	// 日志级别: debug | info | warn | error（空 = debug）
	LogLevel string  `yaml:"logLevel"`
	Log      Logging `yaml:"log"`
	Metrics  Metrics `yaml:"metrics"`
	// 服务器组 ID（必填；只能连接同 serverId 的服务）
	ServerID string `yaml:"serverId"`
	// 同 serverId 下的 game 实例序号（活动服用于标识）
	Index int32 `yaml:"index"`
	// 开服时间（RFC3339；活动周/循环调度使用，空 = 未配置）
	ServerOpenAt string `yaml:"serverOpenAt"`
	// 开服时间解析结果（由 LoadGame 填充）
	ServerOpenAtTime time.Time `yaml:"-"`
	// gate↔game 共享密钥（RegisterGate HMAC；空 = 不校验，仅联调）
	GateSecret string `yaml:"gateSecret"`
	// 实例标识（注册到 etcd；空 = gate-<pid> 风格自动生成）
	GameID string `yaml:"gameId"`
	// 对外可达地址 host:port（注册到 etcd 用；空 = 回退 listen）
	Advertise string `yaml:"advertise"`
	// 服务注册与发现（etcd），空 endpoints = 不启用
	Registry Registry `yaml:"registry"`
	// 存储连接（Redis）：读缓存 + 全局 roleId 自增；addr 空 = 未配置（启动失败）
	Redis Redis `yaml:"redis"`
	// MongoDB 连接（user/role 唯一持久层）；uri 空 = 未配置（启动失败）
	Mongo Mongo `yaml:"mongo"`
	// guild 服务地址列表（未启用注册中心时静态连接；空 = 无公会服务）
	GuildServers []string `yaml:"guildServers"`
	// game↔guild 共享密钥（RegisterGame HMAC；空 = 不校验，仅联调）
	GuildSecret string `yaml:"guildSecret"`
	// 用户数据键配置（game 专属）
	User UserData `yaml:"user"`
	// rank 服务地址列表（未启用注册中心时静态连接；空 = 无排行榜服务）
	RankServers []string `yaml:"rankServers"`
	// game↔rank 共享密钥（RegisterRank HMAC；空 = 不校验，仅联调）
	RankSecret string `yaml:"rankSecret"`
	// chat 服务地址列表（未启用注册中心时静态连接；空 = 无聊天服务）
	ChatServers []string `yaml:"chatServers"`
	// game↔chat 共享密钥（RegisterChat HMAC / MQ 消息签名；空 = 不校验，仅联调）
	ChatSecret string `yaml:"chatSecret"`
	// game↔chat 传输模式：mq（默认，NATS）| tcp（保留降级）
	ChatTransport string `yaml:"chatTransport"`
	// MQ 连接配置（chatTransport=mq 时必填并启用）
	MQ MQ `yaml:"mq"`
	// mail 服务地址列表（未启用注册中心时静态连接；空 = 无邮件服务）
	MailServers []string `yaml:"mailServers"`
	// game↔mail 共享密钥（RegisterMail HMAC；空 = 不校验，仅联调）
	MailSecret string `yaml:"mailSecret"`
	// activity 服务地址列表（未启用注册中心时静态连接；空 = 无活动服务）
	ActivityServers []string `yaml:"activityServers"`
	// pay 服务地址列表（未启用注册中心时静态连接；空 = 无支付服务）
	PayServers []string `yaml:"payServers"`
	// game↔pay 共享密钥（RegisterPay HMAC；空 = 不校验，仅联调）
	PaySecret string `yaml:"paySecret"`
	// world 服务地址列表（未启用注册中心时静态连接；空 = 无大地图服务）
	WorldServers []string `yaml:"worldServers"`
	// game↔world 共享密钥（RegisterWorld HMAC；空 = 不校验，仅联调）
	WorldSecret string `yaml:"worldSecret"`
	// game↔activity 共享密钥（RegisterActivity HMAC；空 = 不校验，仅联调）
	ActivitySecret string `yaml:"activitySecret"`
	// 角色成长参数
	Role RoleData `yaml:"role"`
	// Excel 生成的 protobuf 数据表
	Data GameDataConfig `yaml:"data"`
}

// GameDataConfig 数据表目录。
type GameDataConfig struct {
	Dir string `yaml:"dir"`
}

type RoleData struct {
	ExpBase       int64             `yaml:"expBase"`
	PowerPerLevel int64             `yaml:"powerPerLevel"`
	MaxLevel      int32             `yaml:"maxLevel"`
	StartingUnits []WorldUnitConfig `yaml:"startingUnits"`
}

// WorldUnitConfig 角色初始世界部队。
type WorldUnitConfig struct {
	UnitID int64 `yaml:"unitId"`
	Count  int64 `yaml:"count"`
}

func (r *RoleData) ApplyDefaults() {
	if r.ExpBase <= 0 {
		r.ExpBase = 100
	}
	if r.PowerPerLevel <= 0 {
		r.PowerPerLevel = 100
	}
	if r.MaxLevel <= 0 {
		r.MaxLevel = 100
	}
	if len(r.StartingUnits) == 0 {
		r.StartingUnits = []WorldUnitConfig{
			{UnitID: 1001, Count: 100},
			{UnitID: 1002, Count: 50},
		}
	}
}

// UserData 用户数据（game 专属）：Redis 缓存与角色开关
type UserData struct {
	// 缓存键前缀，默认 mgame:user:
	Prefix string `yaml:"prefix"`
	// 缓存过期秒数，0 = 不过期
	TTL int `yaml:"ttl"`
	// 角色列表为空时，是否允许 EnterGame(role_id=0) 由服务端默认创建角色；
	// false = 客户端须先 CreateRole 再 EnterGame
	AutoCreateRole bool `yaml:"autoCreateRole"`
}

// ApplyDefaults 填充默认值
func (u *UserData) ApplyDefaults() {
	if u.Prefix == "" {
		u.Prefix = "mgame:user:"
	}
}

// LoadGame 加载游戏服务配置
func LoadGame(path string) (*Game, error) {
	cfg := &Game{}
	if err := LoadYAML(path, cfg); err != nil {
		return nil, err
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8901"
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
	cfg.User.ApplyDefaults()
	cfg.Role.ApplyDefaults()
	transport, err := NormalizeChatTransport(cfg.ChatTransport)
	if err != nil {
		return nil, err
	}
	cfg.ChatTransport = transport
	if err := cfg.MQ.Validate(); err != nil {
		return nil, err
	}
	if cfg.ChatTransport == ChatTransportMQ && !cfg.MQ.Active() {
		return nil, errf("mq.enabled=true and mq.addrs required when chatTransport=mq")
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
	if cfg.ServerOpenAt != "" {
		t, err := time.Parse(time.RFC3339, cfg.ServerOpenAt)
		if err != nil {
			return nil, errf("serverOpenAt invalid: %v", err)
		}
		cfg.ServerOpenAtTime = t
	}
	if cfg.Advertise == "" {
		cfg.Advertise = cfg.Listen
	}
	if cfg.GameID == "" {
		cfg.GameID = fmt.Sprintf("game-%d", os.Getpid())
	}
	return cfg, nil
}
