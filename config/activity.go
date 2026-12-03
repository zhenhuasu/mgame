package config

import (
	"fmt"
	"os"
)

// Activity 活动服务配置（config/activity.yaml）
type Activity struct {
	Listen         string       `yaml:"listen"`
	LogLevel       string       `yaml:"logLevel"`
	Log            Logging      `yaml:"log"`
	Metrics        Metrics      `yaml:"metrics"`
	ServerID       string       `yaml:"serverId"`
	ActivitySecret string       `yaml:"activitySecret"`
	ActivityID     string       `yaml:"activityId"`
	Advertise      string       `yaml:"advertise"`
	Registry       Registry     `yaml:"registry"`
	Data           ActivityData `yaml:"data"`
}

// ActivityData Excel 生成的活动数据表路径。
type ActivityData struct {
	ActivitiesFile string `yaml:"activitiesFile"`
}

// LoadActivity 加载活动服务配置
func LoadActivity(path string) (*Activity, error) {
	cfg := &Activity{}
	if err := LoadYAML(path, cfg); err != nil {
		return nil, err
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8907"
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
	if cfg.Data.ActivitiesFile == "" {
		cfg.Data.ActivitiesFile = "data/generated/activities.pb"
	}
	if cfg.ServerID == "" {
		return nil, errf("serverId required")
	}
	if cfg.Advertise == "" {
		cfg.Advertise = cfg.Listen
	}
	if cfg.ActivityID == "" {
		cfg.ActivityID = fmt.Sprintf("activity-%d", os.Getpid())
	}
	return cfg, nil
}
