package config

import (
	"fmt"
	"os"
)

// Chat 聊天服务配置（config/chat.yaml）
type Chat struct {
	// game 连入的监听地址，如 127.0.0.1:8905
	Listen string `yaml:"listen"`
	// 日志级别: debug | info | warn | error（空 = debug）
	LogLevel string  `yaml:"logLevel"`
	Log      Logging `yaml:"log"`
	Metrics  Metrics `yaml:"metrics"`
	// 服务器组 ID（必填；只接受同 serverId 的 game）
	ServerID string `yaml:"serverId"`
	// game↔chat 共享密钥（RegisterChat HMAC / MQ 消息签名；空 = 不校验，仅联调）
	ChatSecret string `yaml:"chatSecret"`
	// game↔chat 传输模式：mq（默认，NATS）| tcp（保留降级）
	ChatTransport string `yaml:"chatTransport"`
	// MQ 连接配置（chatTransport=mq 时必填并启用）
	MQ MQ `yaml:"mq"`
	// 实例标识（注册到 etcd；空 = chat-<pid> 自动生成）
	ChatID string `yaml:"chatId"`
	// 对外可达地址 host:port（注册到 etcd 用；空 = 回退 listen）
	Advertise string `yaml:"advertise"`
	// 服务注册与发现（etcd），空 endpoints = 不启用
	Registry Registry `yaml:"registry"`
	// MongoDB 连接（chat_messages/chat_reads 唯一持久层）；uri 空 = 未配置（启动失败）
	Mongo Mongo `yaml:"mongo"`
	// Redis 连接（全局 seq、公会房间、role→guild）；addr 空 = 未配置（启动失败）
	Redis Redis `yaml:"redis"`
	// 聊天业务参数
	Chat ChatData `yaml:"chat"`
}

// ChatData 聊天业务参数
type ChatData struct {
	// 单条消息最大字符数（按 rune）
	MaxContentLen int `yaml:"maxContentLen"`
	// 历史默认条数
	DefaultHistory int `yaml:"defaultHistory"`
	// 历史最大条数
	MaxHistory int `yaml:"maxHistory"`
	// 消息保留天数（Mongo TTL）；显式 0 = 不启用 TTL，缺省 = 30
	RetentionDays *int `yaml:"retentionDays"`
}

// ApplyDefaults 填充默认值
func (c *ChatData) ApplyDefaults() {
	if c.MaxContentLen <= 0 {
		c.MaxContentLen = 500
	}
	if c.DefaultHistory <= 0 {
		c.DefaultHistory = 20
	}
	if c.MaxHistory <= 0 {
		c.MaxHistory = 100
	}
	if c.MaxHistory < c.DefaultHistory {
		c.MaxHistory = c.DefaultHistory
	}
}

// Retention 返回消息保留天数（缺省 30，显式 0 或负数 = 不启用 TTL）
func (c *ChatData) Retention() int {
	if c.RetentionDays == nil {
		return 30
	}
	if *c.RetentionDays < 0 {
		return 0
	}
	return *c.RetentionDays
}

// LoadChat 加载聊天服务配置
func LoadChat(path string) (*Chat, error) {
	cfg := &Chat{}
	if err := LoadYAML(path, cfg); err != nil {
		return nil, err
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8905"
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
	cfg.Chat.ApplyDefaults()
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
	if cfg.ChatID == "" {
		cfg.ChatID = fmt.Sprintf("chat-%d", os.Getpid())
	}
	return cfg, nil
}
