package config

import (
	"fmt"
	"os"
)

// Mail 邮件服务配置（config/mail.yaml）
type Mail struct {
	// 发送方连入的监听地址，如 127.0.0.1:8906
	Listen string `yaml:"listen"`
	// 日志级别: debug | info | warn | error（空 = debug）
	LogLevel string  `yaml:"logLevel"`
	Log      Logging `yaml:"log"`
	Metrics  Metrics `yaml:"metrics"`
	// 服务器组 ID（必填；只接受同 serverId 的 game）
	ServerID string `yaml:"serverId"`
	// 内网共享密钥（RegisterMail HMAC；空 = 不校验，仅联调）
	MailSecret string `yaml:"mailSecret"`
	// 实例标识（注册到 etcd；空 = mail-<pid> 自动生成）
	MailID string `yaml:"mailId"`
	// 对外可达地址 host:port（注册到 etcd 用；空 = 回退 listen）
	Advertise string `yaml:"advertise"`
	// 服务注册与发现（etcd），空 endpoints = 不启用
	Registry Registry `yaml:"registry"`
	// MongoDB 连接（mailboxes/mail_jobs 唯一持久层）；uri 空 = 启动失败
	Mongo Mongo `yaml:"mongo"`
	// Redis 连接（全局邮件 ID、未读数、列表缓存）；addr 空 = 启动失败
	Redis Redis `yaml:"redis"`
	// 邮件业务参数
	Mail MailData `yaml:"mail"`
}

// MailData 邮件业务参数
type MailData struct {
	// 标题最大字符数（按 rune）
	MaxTitleLen int `yaml:"maxTitleLen"`
	// 正文最大字符数（按 rune）
	MaxContentLen int `yaml:"maxContentLen"`
	// 单封邮件最大附件数
	MaxAttachments int `yaml:"maxAttachments"`
	// 收件箱默认分页大小
	DefaultPageSize int `yaml:"defaultPageSize"`
	// 收件箱最大分页大小
	MaxPageSize int `yaml:"maxPageSize"`
	// 默认过期天数，nil = 30 天，显式 0 = 不过期
	DefaultExpireDays *int `yaml:"defaultExpireDays"`
	// 全服分发每批角色数
	BatchSize int `yaml:"batchSize"`
	// 全服分发批次间隔毫秒
	BatchIntervalMs int `yaml:"batchIntervalMs"`
	// 收件箱列表/未读数缓存秒数，0 = 不缓存
	CacheTTLSeconds int `yaml:"cacheTTLSeconds"`
	// 全服收件人角色集合（共享 game Mongo，默认 roles）
	RolesCollection string `yaml:"rolesCollection"`
}

// ApplyDefaults 填充默认值
func (m *MailData) ApplyDefaults() {
	if m.MaxTitleLen <= 0 {
		m.MaxTitleLen = 100
	}
	if m.MaxContentLen <= 0 {
		m.MaxContentLen = 2000
	}
	if m.MaxAttachments <= 0 {
		m.MaxAttachments = 20
	}
	if m.DefaultPageSize <= 0 {
		m.DefaultPageSize = 20
	}
	if m.MaxPageSize <= 0 {
		m.MaxPageSize = 100
	}
	if m.MaxPageSize < m.DefaultPageSize {
		m.MaxPageSize = m.DefaultPageSize
	}
	if m.DefaultExpireDays != nil && *m.DefaultExpireDays < 0 {
		zero := 0
		m.DefaultExpireDays = &zero
	}
	if m.BatchSize <= 0 {
		m.BatchSize = 200
	}
	if m.BatchIntervalMs < 0 {
		m.BatchIntervalMs = 0
	}
	if m.CacheTTLSeconds < 0 {
		m.CacheTTLSeconds = 0
	}
	if m.RolesCollection == "" {
		m.RolesCollection = "roles"
	}
}

// ExpireDays 默认过期天数（nil = 30，显式 0 = 不过期）
func (m *MailData) ExpireDays() int {
	if m.DefaultExpireDays == nil {
		return 30
	}
	return *m.DefaultExpireDays
}

// LoadMail 加载邮件服务配置
func LoadMail(path string) (*Mail, error) {
	cfg := &Mail{}
	if err := LoadYAML(path, cfg); err != nil {
		return nil, err
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8906"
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
	cfg.Mail.ApplyDefaults()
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
	if cfg.MailID == "" {
		cfg.MailID = fmt.Sprintf("mail-%d", os.Getpid())
	}
	return cfg, nil
}
