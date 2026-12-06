package config

import (
	"fmt"
	"os"
	"strings"
)

// Center 中心服配置（config/center.yaml）。
type Center struct {
	Listen string `yaml:"listen"`
	Mode   string `yaml:"mode"` // gin 模式: debug | release
	// 日志级别: debug | info | warn | error（空 = debug）
	LogLevel string  `yaml:"logLevel"`
	Log      Logging `yaml:"log"`
	Metrics  Metrics `yaml:"metrics"`
	// 服务器组 ID（必填；写入日志与注册中心）
	ServerID string `yaml:"serverId"`
	// center 实例标识（空 = center-<pid>）
	CenterID string `yaml:"centerId"`
	// 对外可达 HTTP 地址（注册到 etcd；空 = http://<listen>）
	Advertise string   `yaml:"advertise"`
	Registry  Registry `yaml:"registry"`
	// MongoDB：管理员与配置唯一持久层
	Mongo Mongo `yaml:"mongo"`
	// Redis：公开配置缓存与登录失败计数
	Redis  Redis        `yaml:"redis"`
	Cache  CenterCache  `yaml:"cache"`
	Admin  CenterAdmin  `yaml:"admin"`
	Client CenterClient `yaml:"client"`
	HTTP   CenterHTTP   `yaml:"http"`
	CORS   CenterCORS   `yaml:"cors"`
}

// CenterCache 公开配置 Redis 缓存。
type CenterCache struct {
	Prefix     string `yaml:"prefix"`
	TTLSeconds int    `yaml:"ttlSeconds"`
}

// CenterAdmin 后台管理员鉴权配置。
type CenterAdmin struct {
	JWTSecret         string `yaml:"jwtSecret"`
	TokenTTLSeconds   int    `yaml:"tokenTTLSeconds"`
	BootstrapUsername string `yaml:"bootstrapUsername"`
	BootstrapPassword string `yaml:"bootstrapPassword"`
}

// CenterClient 客户端公开查询默认参数。
type CenterClient struct {
	DefaultPlatform string `yaml:"defaultPlatform"`
	DefaultChannel  string `yaml:"defaultChannel"`
}

// CenterHTTP HTTP server 超时与请求体限制。
type CenterHTTP struct {
	ReadTimeoutSeconds  int   `yaml:"readTimeoutSeconds"`
	WriteTimeoutSeconds int   `yaml:"writeTimeoutSeconds"`
	IdleTimeoutSeconds  int   `yaml:"idleTimeoutSeconds"`
	MaxBodyBytes        int64 `yaml:"maxBodyBytes"`
}

// CenterCORS 管理后台/客户端 HTTP 跨域配置。
type CenterCORS struct {
	AllowedOrigins []string `yaml:"allowedOrigins"`
}

// LoadCenter 加载中心服配置。
func LoadCenter(path string) (*Center, error) {
	cfg := &Center{}
	if err := LoadYAML(path, cfg); err != nil {
		return nil, err
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Center) validate() error {
	if c.Listen == "" {
		c.Listen = "127.0.0.1:8808"
	}
	if c.Mode == "" {
		c.Mode = "release"
	}
	switch c.Mode {
	case "debug", "release":
	default:
		return errf("mode must be debug|release, got %q", c.Mode)
	}
	if c.LogLevel == "" {
		c.LogLevel = "debug"
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return errf("logLevel must be debug|info|warn|error, got %q", c.LogLevel)
	}
	c.Log.ApplyDefaults()
	if err := c.Log.Validate(); err != nil {
		return err
	}
	c.Metrics.ApplyDefaults()
	if err := c.Metrics.Validate(); err != nil {
		return err
	}
	if c.ServerID == "" {
		return errf("serverId required")
	}
	if c.CenterID == "" {
		c.CenterID = fmt.Sprintf("center-%d", os.Getpid())
	}
	c.Registry.ApplyDefaults()
	c.Mongo.ApplyDefaults()
	c.Cache.ApplyDefaults()
	c.Client.ApplyDefaults()
	c.HTTP.ApplyDefaults()
	if c.Advertise == "" {
		c.Advertise = "http://" + c.Listen
	} else if !strings.Contains(c.Advertise, "://") {
		c.Advertise = "http://" + c.Advertise
	}
	if !c.Registry.Enabled() {
		return errf("registry.endpoints required")
	}
	if !c.Mongo.Enabled() {
		return errf("mongo.uri required")
	}
	if !c.Redis.Enabled() {
		return errf("redis.addr required")
	}
	if c.Admin.JWTSecret == "" {
		return errf("admin.jwtSecret required")
	}
	if c.Admin.TokenTTLSeconds < 0 {
		return errf("admin.tokenTTLSeconds must be >= 0, got %d", c.Admin.TokenTTLSeconds)
	}
	if (c.Admin.BootstrapUsername == "") != (c.Admin.BootstrapPassword == "") {
		return errf("admin.bootstrapUsername and admin.bootstrapPassword must be set together")
	}
	if c.HTTP.ReadTimeoutSeconds <= 0 || c.HTTP.WriteTimeoutSeconds <= 0 ||
		c.HTTP.IdleTimeoutSeconds <= 0 || c.HTTP.MaxBodyBytes <= 0 {
		return errf("http timeouts and maxBodyBytes must be > 0")
	}
	for _, origin := range c.CORS.AllowedOrigins {
		if origin == "" {
			return errf("cors.allowedOrigins must not contain empty value")
		}
	}
	return nil
}

// ApplyDefaults 填充缓存默认值。
func (c *CenterCache) ApplyDefaults() {
	if c.Prefix == "" {
		c.Prefix = "mgame:center:"
	}
	if c.TTLSeconds <= 0 {
		c.TTLSeconds = 60
	}
}

// ApplyDefaults 填充客户端默认平台/渠道。
func (c *CenterClient) ApplyDefaults() {
	if c.DefaultPlatform == "" {
		c.DefaultPlatform = "android"
	}
	if c.DefaultChannel == "" {
		c.DefaultChannel = "default"
	}
}

// ApplyDefaults 填充 HTTP 默认值。
func (h *CenterHTTP) ApplyDefaults() {
	if h.ReadTimeoutSeconds <= 0 {
		h.ReadTimeoutSeconds = 10
	}
	if h.WriteTimeoutSeconds <= 0 {
		h.WriteTimeoutSeconds = 10
	}
	if h.IdleTimeoutSeconds <= 0 {
		h.IdleTimeoutSeconds = 60
	}
	if h.MaxBodyBytes <= 0 {
		h.MaxBodyBytes = 1 << 20
	}
}

// Origins 返回允许的跨域来源；空配置默认 ["*"]。
func (c *CenterCORS) Origins() []string {
	if len(c.AllowedOrigins) == 0 {
		return []string{"*"}
	}
	return c.AllowedOrigins
}
