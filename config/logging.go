package config

import (
	"fmt"
	"net/url"
)

// Logging configures structured logging output shared by all services.
type Logging struct {
	// 日志格式: json | console（空 = json）
	Format string `yaml:"format"`
	// 本地文件轮转输出（stdout 始终开启）
	File LogFileConfig `yaml:"file"`
	// Loki 直推（默认关闭；也可由 Promtail/Alloy 从 stdout 采集）
	Loki LokiConfig `yaml:"loki"`
}

// LogFileConfig configures optional file rotation.
type LogFileConfig struct {
	Enabled    bool   `yaml:"enabled"`
	Path       string `yaml:"path"`
	MaxSizeMB  int    `yaml:"maxSizeMB"`
	MaxBackups int    `yaml:"maxBackups"`
	MaxAgeDays int    `yaml:"maxAgeDays"`
	Compress   bool   `yaml:"compress"`
}

// LokiConfig configures direct Loki HTTP push.
type LokiConfig struct {
	Enabled         bool              `yaml:"enabled"`
	URL             string            `yaml:"url"`
	Labels          map[string]string `yaml:"labels"`
	BatchSize       int               `yaml:"batchSize"`
	FlushIntervalMs int               `yaml:"flushIntervalMs"`
	TimeoutMs       int               `yaml:"timeoutMs"`
	MaxRetries      int               `yaml:"maxRetries"`
}

// ApplyDefaults fills logging defaults.
func (l *Logging) ApplyDefaults() {
	if l.Format == "" {
		l.Format = "json"
	}
	if l.File.MaxSizeMB <= 0 {
		l.File.MaxSizeMB = 100
	}
	if l.File.MaxBackups <= 0 {
		l.File.MaxBackups = 10
	}
	if l.File.MaxAgeDays <= 0 {
		l.File.MaxAgeDays = 7
	}
	if l.Loki.BatchSize <= 0 {
		l.Loki.BatchSize = 200
	}
	if l.Loki.FlushIntervalMs <= 0 {
		l.Loki.FlushIntervalMs = 1000
	}
	if l.Loki.TimeoutMs <= 0 {
		l.Loki.TimeoutMs = 3000
	}
	if l.Loki.MaxRetries < 0 {
		l.Loki.MaxRetries = 0
	}
}

// Validate checks logging configuration.
func (l *Logging) Validate() error {
	switch l.Format {
	case "json", "console":
	default:
		return errf("log.format must be json|console, got %q", l.Format)
	}
	if l.File.Enabled && l.File.Path == "" {
		return errf("log.file.path required when log.file.enabled=true")
	}
	if l.File.MaxSizeMB < 0 || l.File.MaxBackups < 0 || l.File.MaxAgeDays < 0 {
		return errf("log.file rotation values must be >= 0")
	}
	if !l.Loki.Enabled {
		return nil
	}
	if l.Loki.URL == "" {
		return errf("log.loki.url required when log.loki.enabled=true")
	}
	parsed, err := url.Parse(l.Loki.URL)
	if err != nil {
		return errf("log.loki.url invalid: %v", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errf("log.loki.url must use http or https, got %q", parsed.Scheme)
	}
	if parsed.Host == "" {
		return errf("log.loki.url host required")
	}
	if l.Loki.BatchSize <= 0 || l.Loki.FlushIntervalMs <= 0 || l.Loki.TimeoutMs <= 0 {
		return errf("log.loki batchSize/flushIntervalMs/timeoutMs must be > 0")
	}
	if l.Loki.MaxRetries < 0 {
		return errf("log.loki.maxRetries must be >= 0")
	}
	for key := range l.Loki.Labels {
		if key == "" {
			return errf("log.loki.labels key must not be empty")
		}
	}
	return nil
}

func (l *Logging) String() string {
	return fmt.Sprintf("format=%s file=%v loki=%v", l.Format, l.File.Enabled, l.Loki.Enabled)
}
