package service

import (
	"context"
	"strconv"
	"time"
)

const (
	loginFailTTL    = 5 * time.Minute
	loginFailMax    = 10
	loginFailPrefix = "admin:login:fail:"
)

func (a *Auth) failKey(ip string) string {
	if ip == "" {
		ip = "unknown"
	}
	return a.prefix + loginFailPrefix + ip
}

func (a *Auth) tooManyFailures(ctx context.Context, ip string) bool {
	if a.kv == nil {
		return false
	}
	raw, ok, err := a.kv.Get(ctx, a.failKey(ip))
	if err != nil || !ok {
		return false
	}
	n, err := strconv.Atoi(string(raw))
	return err == nil && n >= loginFailMax
}

func (a *Auth) recordFailure(ctx context.Context, ip string) {
	if a.kv == nil {
		return
	}
	key := a.failKey(ip)
	n, err := a.kv.Raw().IncrBy(ctx, key, 1).Result()
	if err != nil {
		authLog.Warnf("record login failure ip=%s: %v", ip, err)
		return
	}
	if n == 1 {
		_ = a.kv.Raw().Expire(ctx, key, loginFailTTL).Err()
	}
}

func (a *Auth) clearFailures(ctx context.Context, ip string) {
	if a.kv == nil {
		return
	}
	_ = a.kv.Del(ctx, a.failKey(ip))
}
