package config

import (
	"fmt"
	"os"
)

type Rank struct {
	Listen      string   `yaml:"listen"`
	ServerID    string   `yaml:"serverId"`
	LogLevel    string   `yaml:"logLevel"`
	Log         Logging  `yaml:"log"`
	Metrics     Metrics  `yaml:"metrics"`
	RankSecret  string   `yaml:"rankSecret"`
	RankID      string   `yaml:"rankId"`
	Advertise   string   `yaml:"advertise"`
	Registry    Registry `yaml:"registry"`
	Redis       Redis    `yaml:"redis"`
	RankOptions RankData `yaml:"rank"`
}

type RankData struct {
	// DefaultLimit 查询默认条数
	DefaultLimit int `yaml:"defaultLimit"`
	// MaxLimit 查询最大条数
	MaxLimit int `yaml:"maxLimit"`
	// Workers 更新分片 worker 数；同一 roleID 的更新固定落到同一 shard
	Workers int `yaml:"workers"`
	// QueueSize 每个更新 shard 的最大待处理操作数
	QueueSize int `yaml:"queueSize"`
	// QueryWorkers 查询 worker 数
	QueryWorkers int `yaml:"queryWorkers"`
	// QueryQueueSize 查询队列长度；满时快速失败
	QueryQueueSize int `yaml:"queryQueueSize"`
	// NotifyIntervalMs 排名变化通知合并窗口（毫秒）
	NotifyIntervalMs int `yaml:"notifyIntervalMs"`
	// NotifyMaxPending 通知合并器最多缓存的 (roleID,board) 数
	NotifyMaxPending int `yaml:"notifyMaxPending"`
}

func (r *RankData) ApplyDefaults() {
	if r.DefaultLimit <= 0 {
		r.DefaultLimit = 20
	}
	if r.MaxLimit <= 0 {
		r.MaxLimit = 100
	}
	if r.MaxLimit < r.DefaultLimit {
		r.MaxLimit = r.DefaultLimit
	}
	if r.Workers <= 0 {
		r.Workers = 4
	}
	if r.QueueSize <= 0 {
		r.QueueSize = 1024
	}
	if r.QueryWorkers <= 0 {
		r.QueryWorkers = 4
	}
	if r.QueryQueueSize <= 0 {
		r.QueryQueueSize = 1024
	}
	if r.NotifyIntervalMs <= 0 {
		r.NotifyIntervalMs = 100
	}
	if r.NotifyMaxPending <= 0 {
		r.NotifyMaxPending = 1024
	}
}

func LoadRank(path string) (*Rank, error) {
	cfg := &Rank{}
	if err := LoadYAML(path, cfg); err != nil {
		return nil, err
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8904"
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
	cfg.RankOptions.ApplyDefaults()
	if !cfg.Redis.Enabled() {
		return nil, errf("redis.addr required")
	}
	if cfg.ServerID == "" {
		return nil, errf("serverId required")
	}
	if cfg.Advertise == "" {
		cfg.Advertise = cfg.Listen
	}
	if cfg.RankID == "" {
		cfg.RankID = fmt.Sprintf("rank-%d", os.Getpid())
	}
	return cfg, nil
}
