// Package redislock 提供基于 Redis 的分布式互斥锁。
//
// 锁使用 SET key token NX PX ttl 获取，释放/续期通过 Lua 校验 token，
// 避免误删其他持有者的锁。进程崩溃时由 TTL 自动释放。
package redislock

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/zhenhuasu/mgame/core/redis"
)

var (
	// ErrEmptyKey 锁 key 为空。
	ErrEmptyKey = errors.New("redislock: empty key")
	// ErrInvalidTTL 锁 TTL 非正数。
	ErrInvalidTTL = errors.New("redislock: ttl must be > 0")
	// ErrNotHeld 锁已过期或已由其他持有者持有。
	ErrNotHeld = errors.New("redislock: lock not held or expired")
)

const (
	defaultPrefix        = "mgame:lock:"
	defaultRetryInterval = 50 * time.Millisecond
	unlockTimeout        = 3 * time.Second
)

var (
	releaseScript = goredis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
	return redis.call("DEL", KEYS[1])
end
return 0`)

	refreshScript = goredis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
	return redis.call("PEXPIRE", KEYS[1], ARGV[2])
end
return 0`)
)

// Option 配置 Locker。
type Option func(*Locker)

// WithPrefix 设置锁 key 前缀；默认 "mgame:lock:"，传空串表示不加前缀。
func WithPrefix(prefix string) Option {
	return func(l *Locker) { l.prefix = prefix }
}

// WithRetryInterval 设置 Lock 阻塞重试间隔；默认 50ms。
func WithRetryInterval(interval time.Duration) Option {
	return func(l *Locker) {
		if interval > 0 {
			l.retryInterval = interval
		}
	}
}

type store interface {
	SetNX(ctx context.Context, key, value string, ttl time.Duration) (bool, error)
	Release(ctx context.Context, key, token string) (bool, error)
	Refresh(ctx context.Context, key, token string, ttl time.Duration) (bool, error)
}

// Locker 分布式锁工厂，可复用于多个 key。
type Locker struct {
	store         store
	prefix        string
	retryInterval time.Duration
}

// New 创建 Locker。
func New(c *redis.Client, opts ...Option) (*Locker, error) {
	if c == nil {
		return nil, errors.New("redislock: nil redis client")
	}
	return newLocker(newRedisStore(c.Raw()), opts...), nil
}

func newLocker(s store, opts ...Option) *Locker {
	l := &Locker{
		store:         s,
		prefix:        defaultPrefix,
		retryInterval: defaultRetryInterval,
	}
	for _, opt := range opts {
		opt(l)
	}
	if l.retryInterval <= 0 {
		l.retryInterval = defaultRetryInterval
	}
	return l
}

// TryLock 尝试获取锁，不等待。ok=false 表示锁已被占用。
func (l *Locker) TryLock(ctx context.Context, key string, ttl time.Duration) (*Lock, bool, error) {
	if key == "" {
		return nil, false, ErrEmptyKey
	}
	if ttl <= 0 {
		return nil, false, ErrInvalidTTL
	}
	token, err := newToken()
	if err != nil {
		return nil, false, err
	}
	fullKey := l.prefix + key
	ok, err := l.store.SetNX(ctx, fullKey, token, ttl)
	if err != nil {
		return nil, false, fmt.Errorf("redislock acquire %s: %w", fullKey, err)
	}
	if !ok {
		return nil, false, nil
	}
	return &Lock{locker: l, key: fullKey, token: token, ttl: ttl}, true, nil
}

// Lock 阻塞获取锁，直到成功或 ctx 取消。
func (l *Locker) Lock(ctx context.Context, key string, ttl time.Duration) (*Lock, error) {
	ticker := time.NewTicker(l.retryInterval)
	defer ticker.Stop()
	for {
		lock, ok, err := l.TryLock(ctx, key, ttl)
		if err != nil {
			return nil, err
		}
		if ok {
			return lock, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

// WithLock 获取锁后执行 fn，并在返回（包括 panic）时释放锁。
func (l *Locker) WithLock(ctx context.Context, key string, ttl time.Duration, fn func(context.Context) error) (err error) {
	if fn == nil {
		return errors.New("redislock: nil function")
	}
	lock, err := l.Lock(ctx, key, ttl)
	if err != nil {
		return err
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), unlockTimeout)
		defer cancel()
		err = errors.Join(err, lock.Unlock(unlockCtx))
	}()
	return fn(ctx)
}

// Lock 已获取的锁句柄。
type Lock struct {
	locker *Locker
	key    string
	token  string
	ttl    time.Duration
}

// Key 返回带前缀的完整锁 key。
func (l *Lock) Key() string { return l.key }

// Token 返回当前持有者的唯一 token。
func (l *Lock) Token() string { return l.token }

// TTL 返回获取锁时使用的 TTL。
func (l *Lock) TTL() time.Duration { return l.ttl }

// Refresh 在仍持有锁时把 TTL 重置为获取时的值；锁已丢失返回 ErrNotHeld。
func (l *Lock) Refresh(ctx context.Context) error {
	ok, err := l.locker.store.Refresh(ctx, l.key, l.token, l.ttl)
	if err != nil {
		return fmt.Errorf("redislock refresh %s: %w", l.key, err)
	}
	if !ok {
		return ErrNotHeld
	}
	return nil
}

// Unlock 释放锁；锁已过期或 token 不匹配返回 ErrNotHeld。
func (l *Lock) Unlock(ctx context.Context) error {
	ok, err := l.locker.store.Release(ctx, l.key, l.token)
	if err != nil {
		return fmt.Errorf("redislock release %s: %w", l.key, err)
	}
	if !ok {
		return ErrNotHeld
	}
	return nil
}

func newToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("redislock token: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

type redisStore struct {
	c *goredis.Client
}

func newRedisStore(c *goredis.Client) *redisStore {
	return &redisStore{c: c}
}

func (s *redisStore) SetNX(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	return s.c.SetNX(ctx, key, value, ttl).Result()
}

func (s *redisStore) Release(ctx context.Context, key, token string) (bool, error) {
	n, err := releaseScript.Run(ctx, s.c, []string{key}, token).Int()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *redisStore) Refresh(ctx context.Context, key, token string, ttl time.Duration) (bool, error) {
	ms := ttl.Milliseconds()
	if ms < 1 {
		ms = 1
	}
	n, err := refreshScript.Run(ctx, s.c, []string{key}, token, ms).Int()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}
