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
	Log            Logging      `yaml:"log"`
	Metrics        Metrics      `yaml:"metrics"`
	ServerID       string       `yaml:"serverId"`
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
	Schedule      *ScheduleConfig    `yaml:"schedule"`
	StartAt       string             `yaml:"startAt"`
	EndAt         string             `yaml:"endAt"`
	ConditionType string             `yaml:"conditionType"`
	Target        int64              `yaml:"target"`
	Rewards       []TaskRewardConfig `yaml:"rewards"`
}

type ScheduleConfig struct {
	Type          string `yaml:"type"`
	StartAt       string `yaml:"startAt"`
	EndAt         string `yaml:"endAt"`
	AfterOpenDays int    `yaml:"afterOpenDays"`
	StartWeekday  int    `yaml:"startWeekday"`
	EndWeekday    int    `yaml:"endWeekday"`
	Weekdays      []int  `yaml:"weekdays"`
	StartTime     string `yaml:"startTime"`
	EndTime       string `yaml:"endTime"`
	DurationDays  int    `yaml:"durationDays"`
	IntervalDays  int    `yaml:"intervalDays"`
}

func (a *ActivityConfig) EffectiveSchedule() (ScheduleConfig, error) {
	if a.Schedule == nil {
		if a.StartAt == "" || a.EndAt == "" {
			return ScheduleConfig{}, errf("activity %q schedule or startAt/endAt required", a.ID)
		}
		return ScheduleConfig{Type: "fixed", StartAt: a.StartAt, EndAt: a.EndAt}, nil
	}
	if a.StartAt != "" || a.EndAt != "" {
		return ScheduleConfig{}, errf("activity %q use schedule or startAt/endAt, not both", a.ID)
	}
	return *a.Schedule, nil
}

func parseClock(s string) (int, error) {
	t, err := time.Parse("15:04:05", s)
	if err != nil {
		return 0, err
	}
	return t.Hour()*3600 + t.Minute()*60 + t.Second(), nil
}

func validateSchedule(a *ActivityConfig) error {
	sc, err := a.EffectiveSchedule()
	if err != nil {
		return err
	}
	switch sc.Type {
	case "fixed":
		start, err := time.Parse(time.RFC3339, sc.StartAt)
		if err != nil {
			return errf("activity %q startAt invalid: %v", a.ID, err)
		}
		end, err := time.Parse(time.RFC3339, sc.EndAt)
		if err != nil {
			return errf("activity %q endAt invalid: %v", a.ID, err)
		}
		if !start.Before(end) {
			return errf("activity %q startAt must be before endAt", a.ID)
		}
	case "weekly_range":
		if sc.AfterOpenDays < 0 {
			return errf("activity %q afterOpenDays must be >= 0", a.ID)
		}
		if sc.StartWeekday < 1 || sc.StartWeekday > 7 || sc.EndWeekday < 1 || sc.EndWeekday > 7 {
			return errf("activity %q weekdays must be 1..7", a.ID)
		}
	case "weekly_daily":
		if sc.AfterOpenDays < 0 {
			return errf("activity %q afterOpenDays must be >= 0", a.ID)
		}
		if len(sc.Weekdays) == 0 {
			return errf("activity %q weekdays required", a.ID)
		}
		seen := make(map[int]bool, len(sc.Weekdays))
		for _, d := range sc.Weekdays {
			if d < 1 || d > 7 {
				return errf("activity %q weekdays must be 1..7", a.ID)
			}
			if seen[d] {
				return errf("activity %q duplicate weekday %d", a.ID, d)
			}
			seen[d] = true
		}
		start, err := parseClock(sc.StartTime)
		if err != nil {
			return errf("activity %q startTime invalid: %v", a.ID, err)
		}
		end, err := parseClock(sc.EndTime)
		if err != nil {
			return errf("activity %q endTime invalid: %v", a.ID, err)
		}
		if start >= end {
			return errf("activity %q startTime must be before endTime", a.ID)
		}
	case "cycle":
		if sc.AfterOpenDays < 0 {
			return errf("activity %q afterOpenDays must be >= 0", a.ID)
		}
		if sc.DurationDays <= 0 {
			return errf("activity %q durationDays must be > 0", a.ID)
		}
		if sc.IntervalDays < 0 {
			return errf("activity %q intervalDays must be >= 0", a.ID)
		}
	default:
		return errf("activity %q schedule type must be fixed|weekly_range|weekly_daily|cycle, got %q", a.ID, sc.Type)
	}
	return nil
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
		if err := validateSchedule(&a); err != nil {
			return err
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
	cfg.Log.ApplyDefaults()
	if err := cfg.Log.Validate(); err != nil {
		return nil, err
	}
	cfg.Metrics.ApplyDefaults()
	if err := cfg.Metrics.Validate(); err != nil {
		return nil, err
	}
	cfg.Registry.ApplyDefaults()
	if err := cfg.Data.validate(); err != nil {
		return nil, err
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
