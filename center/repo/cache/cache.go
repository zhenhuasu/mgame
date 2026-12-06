package cache

import (
	"context"
	"encoding/json"
	"time"

	"github.com/zhenhuasu/mgame/center/repo"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/redis"
)

const (
	cacheKindVersion   = "version"
	cacheKindHotUpdate = "hotupdate"
)

// Repo Redis 公开配置读缓存：读穿透 + 写后递增配置版本号，旧 key 自然过期。
type Repo struct {
	inner  repo.Repo
	kv     *redis.Client
	prefix string
	ttl    time.Duration
}

var _ repo.Repo = (*Repo)(nil)

var cacheLog = logx.New("center.repo")

// New 装饰仓储；公开读缓存，管理端读写直通 Mongo。
func New(inner repo.Repo, kv *redis.Client, prefix string, ttl time.Duration) repo.Repo {
	return &Repo{inner: inner, kv: kv, prefix: prefix, ttl: ttl}
}

func (c *Repo) configVersion(ctx context.Context, kind string) string {
	raw, ok, err := c.kv.Get(ctx, c.prefix+"cfgver:"+kind)
	if err != nil {
		cacheLog.Warnf("cache get cfgver %s: %v", kind, err)
		return "0"
	}
	if !ok {
		return "0"
	}
	return string(raw)
}

func (c *Repo) getJSON(ctx context.Context, key string, out any) bool {
	raw, ok, err := c.kv.Get(ctx, key)
	if err != nil {
		cacheLog.Warnf("cache get %s: %v", key, err)
		return false
	}
	if !ok {
		return false
	}
	if err := json.Unmarshal(raw, out); err != nil {
		cacheLog.Warnf("cache decode %s: %v", key, err)
		return false
	}
	return true
}

func (c *Repo) setJSON(ctx context.Context, key string, val any) {
	raw, err := json.Marshal(val)
	if err != nil {
		cacheLog.Warnf("cache marshal %s: %v", key, err)
		return
	}
	if err := c.kv.Set(ctx, key, raw, c.ttl); err != nil {
		cacheLog.Warnf("cache set %s: %v", key, err)
	}
}

func (c *Repo) bump(ctx context.Context, kind string) {
	if _, err := c.kv.Incr(ctx, c.prefix+"cfgver:"+kind, 1); err != nil {
		cacheLog.Warnf("cache bump cfgver %s: %v", kind, err)
	}
}

func (c *Repo) EnsureIndexes(ctx context.Context) error { return c.inner.EnsureIndexes(ctx) }
