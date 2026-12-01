package config

import (
	"fmt"
	"os"
	"time"
)

// Activity 活动服务配置（config/activity.yaml）
type Activity struct {
	Listen         string       `yaml:"listen"`
	LogLevel       string       `yaml:"logLevel"`
	ActivitySecret string       `yaml:"activitySecret"`
	ActivityID     string       `yaml:"activityId"`
	Advertise      string       `yaml:"advertise"`
	Registry       Registry     `yaml:"registry"`
	Data           ActivityData `yaml:"activity"`
}

// ActivityData 活动定义集合
type ActivityData struct {
	Activities []ActivityConfig `yaml:"activities"`
}

// ActivityConfig 单个活动定义
type ActivityConfig struct {
	ID            string             `yaml:"id"`
	Name          string             `yaml:"name"`
	Desc          string             `yaml:"desc"`
	StartAt       string             `yaml:"startAt"`
	EndAt         string             `yaml:"endAt"`
	ConditionType string             `yaml:"conditionType"`
	Target        int64              `yaml:"target"`
	Rewards       []TaskRewardConfig `yaml:"rewards"`
}

// validate 活动定义基础校验
func (d *ActivityData) validate() error {
	seen := make(map[string]bool, len(d.Activities))
	for _, a := range d.Activities {
		if a.ID == "" {
			return errf("activity.id required")
		}
		if seen[a.ID] {
			return errf("duplicate activity.id %q", a.ID)
		}
		seen[a.ID] = true
		if a.Name == "" {
			return errf("activity %q name required", a.ID)
		}
		start, err := time.Parse(time.RFC3339, a.StartAt)
		if err != nil {
			return errf("activity %q startAt invalid: %v", a.ID, err)
		}
		end, err := time.Parse(time.RFC3339, a.EndAt)
		if err != nil {
			return errf("activity %q endAt invalid: %v", a.ID, err)
		}
		if !start.Before(end) {
			return errf("activity %q startAt must be before endAt", a.ID)
		}
		switch a.ConditionType {
		case "level", "login":
		default:
			return errf("activity %q conditionType must be level|login, got %q", a.ID, a.ConditionType)
		}
		if a.Target <= 0 {
			return errf("activity %q target must be > 0", a.ID)
		}
		if len(a.Rewards) == 0 {
			return errf("activity %q rewards required", a.ID)
		}
		for _, r := range a.Rewards {
			switch r.Type {
			case "item", "currency":
			default:
				return errf("activity %q reward type must be item|currency, got %q", a.ID, r.Type)
			}
			if r.ID < 0 {
				return errf("activity %q reward id must be >= 0", a.ID)
			}
			if r.Count <= 0 {
				return errf("activity %q reward count must be > 0", a.ID)
			}
		}
	}
	return nil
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
	cfg.Registry.ApplyDefaults()
	if err := cfg.Data.validate(); err != nil {
		return nil, err
	}
	if cfg.Advertise == "" {
		cfg.Advertise = cfg.Listen
	}
	if cfg.ActivityID == "" {
		cfg.ActivityID = fmt.Sprintf("activity-%d", os.Getpid())
	}
	return cfg, nil
}
