package config

import (
	"fmt"
	"os"
	"time"
)

// Game 游戏服务配置（config/game.yaml）
type Game struct {
	// gate 连入的监听地址，如 127.0.0.1:8901
	Listen string `yaml:"listen"`
	// 日志级别: debug | info | warn | error（空 = debug）
	LogLevel string  `yaml:"logLevel"`
	Log      Logging `yaml:"log"`
	Metrics  Metrics `yaml:"metrics"`
	// 服务器组 ID（必填；只能连接同 serverId 的服务）
	ServerID string `yaml:"serverId"`
	// 同 serverId 下的 game 实例序号（活动服用于标识）
	Index int32 `yaml:"index"`
	// 开服时间（RFC3339；活动周/循环调度使用，空 = 未配置）
	ServerOpenAt string `yaml:"serverOpenAt"`
	// 开服时间解析结果（由 LoadGame 填充）
	ServerOpenAtTime time.Time `yaml:"-"`
	// gate↔game 共享密钥（RegisterGate HMAC；空 = 不校验，仅联调）
	GateSecret string `yaml:"gateSecret"`
	// 实例标识（注册到 etcd；空 = gate-<pid> 风格自动生成）
	GameID string `yaml:"gameId"`
	// 对外可达地址 host:port（注册到 etcd 用；空 = 回退 listen）
	Advertise string `yaml:"advertise"`
	// 服务注册与发现（etcd），空 endpoints = 不启用
	Registry Registry `yaml:"registry"`
	// 存储连接（Redis）：读缓存 + 全局 roleId 自增；addr 空 = 未配置（启动失败）
	Redis Redis `yaml:"redis"`
	// MongoDB 连接（user/role 唯一持久层）；uri 空 = 未配置（启动失败）
	Mongo Mongo `yaml:"mongo"`
	// guild 服务地址列表（未启用注册中心时静态连接；空 = 无公会服务）
	GuildServers []string `yaml:"guildServers"`
	// game↔guild 共享密钥（RegisterGame HMAC；空 = 不校验，仅联调）
	GuildSecret string `yaml:"guildSecret"`
	// 用户数据键配置（game 专属）
	User UserData `yaml:"user"`
	// rank 服务地址列表（未启用注册中心时静态连接；空 = 无排行榜服务）
	RankServers []string `yaml:"rankServers"`
	// game↔rank 共享密钥（RegisterRank HMAC；空 = 不校验，仅联调）
	RankSecret string `yaml:"rankSecret"`
	// chat 服务地址列表（未启用注册中心时静态连接；空 = 无聊天服务）
	ChatServers []string `yaml:"chatServers"`
	// game↔chat 共享密钥（RegisterChat HMAC；空 = 不校验，仅联调）
	ChatSecret string `yaml:"chatSecret"`
	// mail 服务地址列表（未启用注册中心时静态连接；空 = 无邮件服务）
	MailServers []string `yaml:"mailServers"`
	// game↔mail 共享密钥（RegisterMail HMAC；空 = 不校验，仅联调）
	MailSecret string `yaml:"mailSecret"`
	// activity 服务地址列表（未启用注册中心时静态连接；空 = 无活动服务）
	ActivityServers []string `yaml:"activityServers"`
	// game↔activity 共享密钥（RegisterActivity HMAC；空 = 不校验，仅联调）
	ActivitySecret string `yaml:"activitySecret"`
	// 角色成长参数
	Role RoleData `yaml:"role"`
	// 任务定义（V1 条件：level）
	Task TaskData `yaml:"task"`
	// 道具表（背包/使用效果）
	Item ItemData `yaml:"item"`
}

// ItemData 道具配置（game 专属）
type ItemData struct {
	Items []ItemConfig `yaml:"items"`
}

// ItemConfig 单个道具定义
type ItemConfig struct {
	ID          int64  `yaml:"id"`
	Name        string `yaml:"name"`
	Desc        string `yaml:"desc"`
	Type        string `yaml:"type"`        // 分类：consumable/material/...
	Usable      bool   `yaml:"usable"`      // 是否可使用
	EffectType  string `yaml:"effectType"`  // 使用效果类型（V1: exp）
	EffectValue int64  `yaml:"effectValue"` // 单次使用效果值（exp 为经验量）
}

// validate 基础校验（效果类型支持性由 service.ItemEngine 启动时校验）
func (d *ItemData) validate() error {
	seen := make(map[int64]bool, len(d.Items))
	for _, item := range d.Items {
		if item.ID <= 0 {
			return errf("item.id must be > 0")
		}
		if seen[item.ID] {
			return errf("duplicate item.id %d", item.ID)
		}
		seen[item.ID] = true
		if item.Name == "" {
			return errf("item %d name required", item.ID)
		}
		if item.Usable {
			if item.EffectType == "" {
				return errf("item %d effectType required", item.ID)
			}
			if item.EffectValue <= 0 {
				return errf("item %d effectValue must be > 0", item.ID)
			}
		}
	}
	return nil
}

// itemIDs 道具 ID 集合（任务奖励交叉校验用）
func (d *ItemData) itemIDs() map[int64]bool {
	out := make(map[int64]bool, len(d.Items))
	for _, item := range d.Items {
		out[item.ID] = true
	}
	return out
}

// TaskData 任务配置（game 专属）
type TaskData struct {
	Tasks []TaskConfig `yaml:"tasks"`
}

// TaskConfig 单个任务定义
type TaskConfig struct {
	ID         string              `yaml:"id"`
	Name       string              `yaml:"name"`
	Desc       string              `yaml:"desc"`
	Condition  TaskConditionConfig `yaml:"condition"`
	Rewards    []TaskRewardConfig  `yaml:"rewards"`
	PrevTaskID string              `yaml:"prevTaskId"` // 前置任务完成后解锁（空=初始可接）
}

// TaskConditionConfig 任务条件（type=level，target=等级）
type TaskConditionConfig struct {
	Type   string `yaml:"type"`
	Target int64  `yaml:"target"`
}

// TaskRewardConfig 任务奖励（道具系统预留）：type=item|currency
type TaskRewardConfig struct {
	Type  string `yaml:"type"`
	ID    int64  `yaml:"id"`
	Count int64  `yaml:"count"`
}

// validate 基础校验（条件类型支持性由 service.TaskEngine 启动时校验）
func (t *TaskData) validate() error {
	seen := make(map[string]bool, len(t.Tasks))
	for _, task := range t.Tasks {
		if task.ID == "" {
			return errf("task.id required")
		}
		if seen[task.ID] {
			return errf("duplicate task.id %q", task.ID)
		}
		seen[task.ID] = true
		if task.Condition.Type == "" {
			return errf("task %q condition.type required", task.ID)
		}
		if task.Condition.Target <= 0 {
			return errf("task %q condition.target must be > 0", task.ID)
		}
		if len(task.Rewards) == 0 {
			return errf("task %q rewards required", task.ID)
		}
		for _, r := range task.Rewards {
			switch r.Type {
			case "item", "currency":
			default:
				return errf("task %q reward type must be item|currency, got %q", task.ID, r.Type)
			}
			if r.ID < 0 {
				return errf("task %q reward id must be >= 0", task.ID)
			}
			if r.Count <= 0 {
				return errf("task %q reward count must be > 0", task.ID)
			}
		}
	}
	for _, task := range t.Tasks {
		if task.PrevTaskID != "" && !seen[task.PrevTaskID] {
			return errf("task %q prevTaskId %q not found", task.ID, task.PrevTaskID)
		}
	}
	return nil
}

type RoleData struct {
	ExpBase       int64 `yaml:"expBase"`
	PowerPerLevel int64 `yaml:"powerPerLevel"`
	MaxLevel      int32 `yaml:"maxLevel"`
}

func (r *RoleData) ApplyDefaults() {
	if r.ExpBase <= 0 {
		r.ExpBase = 100
	}
	if r.PowerPerLevel <= 0 {
		r.PowerPerLevel = 100
	}
	if r.MaxLevel <= 0 {
		r.MaxLevel = 100
	}
}

// UserData 用户数据（game 专属）：Redis 缓存与角色开关
type UserData struct {
	// 缓存键前缀，默认 mgame:user:
	Prefix string `yaml:"prefix"`
	// 缓存过期秒数，0 = 不过期
	TTL int `yaml:"ttl"`
	// 角色列表为空时，是否允许 EnterGame(role_id=0) 由服务端默认创建角色；
	// false = 客户端须先 CreateRole 再 EnterGame
	AutoCreateRole bool `yaml:"autoCreateRole"`
}

// ApplyDefaults 填充默认值
func (u *UserData) ApplyDefaults() {
	if u.Prefix == "" {
		u.Prefix = "mgame:user:"
	}
}

// validateTaskItems 任务奖励中的道具必须在道具表中定义
func (c *Game) validateTaskItems() error {
	ids := c.Item.itemIDs()
	for _, task := range c.Task.Tasks {
		for _, r := range task.Rewards {
			if r.Type == "item" && !ids[r.ID] {
				return errf("task %q reward item %d not found in item.items", task.ID, r.ID)
			}
		}
	}
	return nil
}

// LoadGame 加载游戏服务配置
func LoadGame(path string) (*Game, error) {
	cfg := &Game{}
	if err := LoadYAML(path, cfg); err != nil {
		return nil, err
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8901"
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
	cfg.User.ApplyDefaults()
	cfg.Role.ApplyDefaults()
	if err := cfg.Task.validate(); err != nil {
		return nil, err
	}
	if err := cfg.Item.validate(); err != nil {
		return nil, err
	}
	if err := cfg.validateTaskItems(); err != nil {
		return nil, err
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
	if cfg.ServerOpenAt != "" {
		t, err := time.Parse(time.RFC3339, cfg.ServerOpenAt)
		if err != nil {
			return nil, errf("serverOpenAt invalid: %v", err)
		}
		cfg.ServerOpenAtTime = t
	}
	if cfg.Advertise == "" {
		cfg.Advertise = cfg.Listen
	}
	if cfg.GameID == "" {
		cfg.GameID = fmt.Sprintf("game-%d", os.Getpid())
	}
	return cfg, nil
}
