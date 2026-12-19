package config

import (
	"strings"
	"time"
)

// MQ 各服务共用的消息队列连接配置。
// 阶段 0 只描述 NATS JetStream 连接与消费默认值，不包含业务 stream 定义。
type MQ struct {
	// 是否启用 MQ；true 且 addrs 非空时生效
	Enabled bool `yaml:"enabled"`
	// NATS 服务端地址列表，如 127.0.0.1:4222
	Addrs []string `yaml:"addrs"`
	// 客户端命名与默认 durable 前缀，默认 mgame；不会自动拼接 subject
	Prefix string `yaml:"prefix"`
	// 首次连接超时（毫秒），默认 3000
	ConnectTimeoutMs int `yaml:"connectTimeoutMs"`
	// 断线重连间隔（毫秒），默认 1000
	ReconnectWaitMs int `yaml:"reconnectWaitMs"`
	// Request/Reply 默认超时（毫秒），默认 3000
	RequestTimeoutMs int `yaml:"requestTimeoutMs"`
	// 最大重连次数，默认 -1（无限重连）
	MaxReconnects int `yaml:"maxReconnects"`
	// JetStream 副本数，默认 1；生产建议 3
	StreamReplicas int `yaml:"streamReplicas"`
	// RPC 并发处理协程上限，默认 8；避免阻塞事件队列，同时防止无界 goroutine
	RPCWorkers int `yaml:"rpcWorkers"`
	// JetStream stream 容量上限（字节），默认 256MB
	StreamMaxBytes int64 `yaml:"streamMaxBytes"`
	// Push stream 保留时间（毫秒），默认 1 小时
	PushMaxAgeMs int `yaml:"pushMaxAgeMs"`
	// GuildSync stream 保留时间（毫秒），默认 24 小时
	GuildMaxAgeMs int `yaml:"guildMaxAgeMs"`
	// TLS 配置（可选）
	TLS MQTLS `yaml:"tls"`
	// 用户名（可选）
	User string `yaml:"user"`
	// 密码（可选）
	Password string `yaml:"password"`
	// Token（可选，与 user/password 二选一）
	Token string `yaml:"token"`
	// 消费默认值
	Consumer MQConsumer `yaml:"consumer"`
}

// MQConsumer 消费者默认参数。
type MQConsumer struct {
	// 最大投递次数，默认 10
	MaxDeliver int `yaml:"maxDeliver"`
	// ACK 等待时间（毫秒），默认 30000
	AckWaitMs int `yaml:"ackWaitMs"`
	// 批量拉取大小，默认 64（Pull 消费者每次 Fetch 条数）
	Batch int `yaml:"batch"`
	// pending 消息回收空闲时间（毫秒），默认 60000（Pull Fetch 等待上限）
	ClaimIdleMs int `yaml:"claimIdleMs"`
}

// MQTLS NATS 客户端 TLS 配置；启用时不提供跳过校验选项。
type MQTLS struct {
	Enabled    bool   `yaml:"enabled"`
	CAFile     string `yaml:"caFile"`
	CertFile   string `yaml:"certFile"`
	KeyFile    string `yaml:"keyFile"`
	ServerName string `yaml:"serverName"`
}

// Active 是否配置启用 MQ。
func (m MQ) Active() bool {
	return m.Enabled && len(m.Addrs) > 0
}

// ApplyDefaults 填充默认值。
func (m *MQ) ApplyDefaults() {
	if m.Prefix == "" {
		m.Prefix = "mgame"
	}
	if m.ConnectTimeoutMs <= 0 {
		m.ConnectTimeoutMs = 3000
	}
	if m.ReconnectWaitMs <= 0 {
		m.ReconnectWaitMs = 1000
	}
	if m.RequestTimeoutMs <= 0 {
		m.RequestTimeoutMs = 3000
	}
	if m.MaxReconnects == 0 {
		m.MaxReconnects = -1
	}
	if m.StreamReplicas <= 0 {
		m.StreamReplicas = 1
	}
	if m.RPCWorkers <= 0 {
		m.RPCWorkers = 8
	}
	if m.StreamMaxBytes <= 0 {
		m.StreamMaxBytes = 256 << 20
	}
	if m.PushMaxAgeMs <= 0 {
		m.PushMaxAgeMs = int((1 * time.Hour) / time.Millisecond)
	}
	if m.GuildMaxAgeMs <= 0 {
		m.GuildMaxAgeMs = int((24 * time.Hour) / time.Millisecond)
	}
	if m.Consumer.MaxDeliver <= 0 {
		m.Consumer.MaxDeliver = 10
	}
	if m.Consumer.AckWaitMs <= 0 {
		m.Consumer.AckWaitMs = 30000
	}
	if m.Consumer.Batch <= 0 {
		m.Consumer.Batch = 64
	}
	if m.Consumer.ClaimIdleMs <= 0 {
		m.Consumer.ClaimIdleMs = 60000
	}
}

// Validate 校验 MQ 配置。
func (m *MQ) Validate() error {
	m.ApplyDefaults()
	if !m.Enabled {
		return nil
	}
	if len(m.Addrs) == 0 {
		return errf("mq.addrs required when mq.enabled=true")
	}
	for _, addr := range m.Addrs {
		if strings.TrimSpace(addr) == "" {
			return errf("mq.addrs contains empty address")
		}
	}
	if m.Prefix == "" {
		return errf("mq.prefix required")
	}
	if strings.ContainsAny(m.Prefix, " \t\r\n*>") {
		return errf("mq.prefix must not contain whitespace or wildcards")
	}
	if m.ConnectTimeoutMs <= 0 || m.ReconnectWaitMs <= 0 || m.RequestTimeoutMs <= 0 {
		return errf("mq.connectTimeoutMs/reconnectWaitMs/requestTimeoutMs must be > 0")
	}
	if m.MaxReconnects < -1 {
		return errf("mq.maxReconnects must be >= -1")
	}
	if m.StreamReplicas <= 0 {
		return errf("mq.streamReplicas must be > 0")
	}
	if m.RPCWorkers <= 0 {
		return errf("mq.rpcWorkers must be > 0")
	}
	if m.StreamMaxBytes <= 0 || m.PushMaxAgeMs <= 0 || m.GuildMaxAgeMs <= 0 {
		return errf("mq.streamMaxBytes/pushMaxAgeMs/guildMaxAgeMs must be > 0")
	}
	if m.Consumer.MaxDeliver <= 0 || m.Consumer.AckWaitMs <= 0 ||
		m.Consumer.Batch <= 0 || m.Consumer.ClaimIdleMs <= 0 {
		return errf("mq.consumer maxDeliver/ackWaitMs/batch/claimIdleMs must be > 0")
	}
	if m.Token != "" && (m.User != "" || m.Password != "") {
		return errf("mq.token conflicts with mq.user/mq.password")
	}
	if m.TLS.Enabled {
		if (m.TLS.CertFile == "") != (m.TLS.KeyFile == "") {
			return errf("mq.tls.certFile and mq.tls.keyFile must be provided together")
		}
	}
	return nil
}
