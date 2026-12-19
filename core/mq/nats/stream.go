package nats

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/nats-io/nats.go"

	"github.com/zhenhuasu/mgame/core/mq"
)

// EnsureStream 创建或更新 JetStream stream。
// 阶段 0 不自动调用；业务按需在启动时显式创建。
func (c *Connector) EnsureStream(ctx context.Context, cfg mq.StreamConfig) error {
	if cfg.Name == "" {
		return fmt.Errorf("mq/nats: stream name required")
	}
	if len(cfg.Subjects) == 0 {
		cfg.Subjects = []string{cfg.Name}
	}
	if ctx == nil {
		ctx = context.Background()
	}

	c.mu.Lock()
	js := c.js
	c.mu.Unlock()
	if js == nil {
		return mq.ErrUnavailable
	}

	sc := &nats.StreamConfig{
		Name:        cfg.Name,
		Description: cfg.Description,
		Subjects:    cfg.Subjects,
		Retention:   retentionOf(cfg.Retention),
		Storage:     storageOf(cfg.Storage),
		MaxAge:      cfg.MaxAge,
		MaxBytes:    cfg.MaxBytes,
		Replicas:    cfg.Replicas,
	}
	if sc.Replicas <= 0 {
		sc.Replicas = c.cfg.StreamReplicas
	}

	info, err := js.StreamInfo(cfg.Name, nats.Context(ctx))
	switch {
	case err == nil:
		// 配置未变化时不 Update，避免每次 game 启动都触发 stream 更新并干扰消费者/元数据。
		if !streamNeedsUpdate(info.Config, sc) {
			return nil
		}
		_, err = js.UpdateStream(sc, nats.Context(ctx))
		if err != nil {
			return fmt.Errorf("mq/nats: update stream %s: %w", cfg.Name, err)
		}
		return nil
	case errors.Is(err, nats.ErrStreamNotFound):
		_, err = js.AddStream(sc, nats.Context(ctx))
		if err == nil {
			return nil
		}
		// 多服务实例同时启动时可能都观察到 not found 后并发创建；
		// 竞争失败的一方改为比较配置后按需更新，避免启动竞态导致 fail-fast。
		if errors.Is(err, nats.ErrStreamNameAlreadyInUse) {
			cur, ierr := js.StreamInfo(cfg.Name, nats.Context(ctx))
			if ierr != nil {
				return fmt.Errorf("mq/nats: stream %s info after race: %w", cfg.Name, ierr)
			}
			if !streamNeedsUpdate(cur.Config, sc) {
				return nil
			}
			if _, uerr := js.UpdateStream(sc, nats.Context(ctx)); uerr != nil {
				return fmt.Errorf("mq/nats: update raced stream %s: %w", cfg.Name, uerr)
			}
			return nil
		}
		return fmt.Errorf("mq/nats: create stream %s: %w", cfg.Name, err)
	default:
		return fmt.Errorf("mq/nats: stream %s info: %w", cfg.Name, err)
	}
}

func streamNeedsUpdate(cur nats.StreamConfig, want *nats.StreamConfig) bool {
	if cur.Description != want.Description ||
		cur.Retention != want.Retention ||
		cur.Storage != want.Storage ||
		cur.MaxAge != want.MaxAge ||
		cur.MaxBytes != want.MaxBytes ||
		cur.Replicas != want.Replicas {
		return true
	}
	return !equalStrings(cur.Subjects, want.Subjects)
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	aa := append([]string(nil), a...)
	bb := append([]string(nil), b...)
	sort.Strings(aa)
	sort.Strings(bb)
	for i := range aa {
		if aa[i] != bb[i] {
			return false
		}
	}
	return true
}

func retentionOf(v mq.Retention) nats.RetentionPolicy {
	switch v {
	case mq.RetentionWorkQueue:
		return nats.WorkQueuePolicy
	case mq.RetentionInterest:
		return nats.InterestPolicy
	default:
		return nats.LimitsPolicy
	}
}

func storageOf(v mq.Storage) nats.StorageType {
	if v == mq.StorageMemory {
		return nats.MemoryStorage
	}
	return nats.FileStorage
}
