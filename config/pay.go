package config

import (
	"fmt"
	"os"
	"time"
)

// Pay 支付服务配置（config/pay.yaml）。
type Pay struct {
	// 游戏服连入的 cellnet 监听地址
	Listen string `yaml:"listen"`
	// Apple 通知/健康检查 HTTP 监听地址
	HTTPListen string  `yaml:"httpListen"`
	HTTP       PayHTTP `yaml:"http"`
	LogLevel   string  `yaml:"logLevel"`
	Log        Logging `yaml:"log"`
	Metrics    Metrics `yaml:"metrics"`
	// 服务器组 ID（必填；只接受同 serverId 的 game）
	ServerID string `yaml:"serverId"`
	// game↔pay 内网共享密钥（RegisterPay HMAC；空 = 不校验，仅联调）
	PaySecret string `yaml:"paySecret"`
	// 实例标识（注册到 etcd；空 = pay-<pid> 自动生成）
	PayID string `yaml:"payId"`
	// 对外可达地址 host:port（注册到 etcd 用；空 = 回退 listen）
	Advertise string    `yaml:"advertise"`
	Registry  Registry  `yaml:"registry"`
	Mongo     Mongo     `yaml:"mongo"`
	Redis     Redis     `yaml:"redis"`
	Data      PayData   `yaml:"data"`
	Order     PayOrder  `yaml:"order"`
	Apple     PayApple  `yaml:"apple"`
	Google    PayGoogle `yaml:"google"`
}

// PayData Excel 生成的支付商品表路径。
type PayData struct {
	ProductsFile string `yaml:"productsFile"`
}

// PayHTTP Apple 通知/健康检查 HTTP 超时与请求体限制。
type PayHTTP struct {
	ReadHeaderTimeoutSeconds int   `yaml:"readHeaderTimeoutSeconds"`
	ReadTimeoutSeconds       int   `yaml:"readTimeoutSeconds"`
	WriteTimeoutSeconds      int   `yaml:"writeTimeoutSeconds"`
	IdleTimeoutSeconds       int   `yaml:"idleTimeoutSeconds"`
	MaxBodyBytes             int64 `yaml:"maxBodyBytes"`
}

// ApplyDefaults 填充 HTTP 默认值。
func (h *PayHTTP) ApplyDefaults() {
	if h.ReadHeaderTimeoutSeconds <= 0 {
		h.ReadHeaderTimeoutSeconds = 5
	}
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
		h.MaxBodyBytes = 2 << 20
	}
}

// PayOrder 订单与发货参数。
type PayOrder struct {
	// 未支付订单过期秒数
	ExpireSeconds int `yaml:"expireSeconds"`
	// 单次 game 发货等待毫秒
	DeliverTimeoutMs int `yaml:"deliverTimeoutMs"`
	// 发货最大重试次数
	DeliverMaxAttempts int `yaml:"deliverMaxAttempts"`
	// 发货重试间隔毫秒
	RetryIntervalMs int `yaml:"retryIntervalMs"`
	// 后台对账周期秒数
	JobIntervalSeconds int `yaml:"jobIntervalSeconds"`
	// 单轮重试/租约回收批次
	RetryBatchSize int `yaml:"retryBatchSize"`
	// 离线邮件标题/正文
	MailTitle   string `yaml:"mailTitle"`
	MailContent string `yaml:"mailContent"`
}

// ApplyDefaults 填充订单默认值。
func (o *PayOrder) ApplyDefaults() {
	if o.ExpireSeconds <= 0 {
		o.ExpireSeconds = 900
	}
	if o.DeliverTimeoutMs <= 0 {
		o.DeliverTimeoutMs = 3000
	}
	if o.DeliverMaxAttempts <= 0 {
		o.DeliverMaxAttempts = 5
	}
	if o.RetryIntervalMs <= 0 {
		o.RetryIntervalMs = 5000
	}
	if o.JobIntervalSeconds <= 0 {
		o.JobIntervalSeconds = 30
	}
	if o.RetryBatchSize <= 0 {
		o.RetryBatchSize = 200
	}
	if o.MailTitle == "" {
		o.MailTitle = "支付到账通知"
	}
	if o.MailContent == "" {
		o.MailContent = "您的购买已到账，请查收附件。"
	}
}

// PayApple Apple IAP 校验配置。
type PayApple struct {
	Enabled bool `yaml:"enabled"`
	// App Bundle ID，如 com.example.game
	BundleID string `yaml:"bundleId"`
	// verifyReceipt 共享密钥（自动续订订阅必填）
	SharedSecret string `yaml:"sharedSecret"`
	// production | sandbox
	Environment string `yaml:"environment"`
	// 是否允许沙箱收据（联调开启）
	AllowSandbox bool `yaml:"allowSandbox"`
	// 是否接收 App Store Server Notifications V2
	NotificationEnabled bool `yaml:"notificationEnabled"`
	// 可选：额外 Apple Root CA 证书文件（系统根证书不含时使用）
	RootCertFile string `yaml:"rootCertFile"`
}

// ApplyDefaults 填充 Apple 默认值。
func (a *PayApple) ApplyDefaults() {
	if a.Environment == "" {
		a.Environment = "production"
	}
}

// PayGoogle Google Play 校验配置。
type PayGoogle struct {
	Enabled bool `yaml:"enabled"`
	// Android package name
	PackageName string `yaml:"packageName"`
	// service account JSON 文件路径
	ServiceAccountFile string `yaml:"serviceAccountFile"`
}

// LoadPay 加载支付服务配置。
func LoadPay(path string) (*Pay, error) {
	cfg := &Pay{}
	if err := LoadYAML(path, cfg); err != nil {
		return nil, err
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8908"
	}
	if cfg.HTTPListen == "" {
		cfg.HTTPListen = "127.0.0.1:8809"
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
	cfg.HTTP.ApplyDefaults()
	cfg.Order.ApplyDefaults()
	cfg.Apple.ApplyDefaults()
	if cfg.Data.ProductsFile == "" {
		cfg.Data.ProductsFile = "data/generated/payments.pb"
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
	if cfg.HTTP.MaxBodyBytes <= 0 {
		return nil, errf("http.maxBodyBytes must be >0")
	}
	if cfg.Apple.Enabled && cfg.Apple.BundleID == "" {
		return nil, errf("apple.bundleId required")
	}
	if cfg.Apple.NotificationEnabled && !cfg.Apple.Enabled {
		return nil, errf("apple.enabled required when apple.notificationEnabled=true")
	}
	if cfg.Google.Enabled {
		if cfg.Google.PackageName == "" {
			return nil, errf("google.packageName required")
		}
		if cfg.Google.ServiceAccountFile == "" {
			return nil, errf("google.serviceAccountFile required")
		}
	}
	if cfg.Advertise == "" {
		cfg.Advertise = cfg.Listen
	}
	if cfg.PayID == "" {
		cfg.PayID = fmt.Sprintf("pay-%d", os.Getpid())
	}
	return cfg, nil
}

// ExpireDuration 未支付订单有效期。
func (o PayOrder) ExpireDuration() time.Duration {
	return time.Duration(o.ExpireSeconds) * time.Second
}

// DeliverTimeout 发货等待回执超时。
func (o PayOrder) DeliverTimeout() time.Duration {
	return time.Duration(o.DeliverTimeoutMs) * time.Millisecond
}

// RetryInterval 发货重试间隔。
func (o PayOrder) RetryInterval() time.Duration {
	return time.Duration(o.RetryIntervalMs) * time.Millisecond
}

// DeliveryLease 发货租约时长。
// 租约必须长于单次 ACK 等待，给网络抖动和写库留出余量；
// 进程崩溃后，对账任务只处理超过该时长的 delivering 订单。
func (o PayOrder) DeliveryLease() time.Duration {
	return o.DeliverTimeout() + o.RetryInterval()
}

// JobInterval 后台对账周期。
func (o PayOrder) JobInterval() time.Duration {
	return time.Duration(o.JobIntervalSeconds) * time.Second
}
