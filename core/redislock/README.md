# redislock

基于 Redis 的分布式互斥锁，供多进程/多实例之间串行化同一项任务。

- 获取：`SET key token NX PX ttl`，单命令原子抢锁。
- 释放：Lua 校验 token 后 `DEL`，不会误删其他持有者的锁。
- 续期：Lua 校验 token 后 `PEXPIRE`，只允许当前持有者延长 TTL。
- 崩溃恢复：进程异常退出后，锁由 TTL 自动释放。
- 默认 key 前缀：`mgame:lock:`，默认阻塞重试间隔：`50ms`。

> 这是单 Redis 实例/主从语义的互斥锁，不是 Redlock 多主实现。
> 锁不可重入，也不会自动续期；长任务需要自行调用 `Refresh`，或保证 TTL 覆盖整个临界区。

## 安装与初始化

项目内直接引用：

```go
import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/zhenhuasu/mgame/core/redis"
	"github.com/zhenhuasu/mgame/core/redislock"
)
```

先创建共享 Redis 客户端，再创建 `Locker`：

```go
rdb, err := redis.New(cfg.Redis)
if err != nil {
	return err
}
defer rdb.Close()

locker, err := redislock.New(rdb,
	redislock.WithPrefix("mgame:lock:"),
	redislock.WithRetryInterval(50*time.Millisecond),
)
if err != nil {
	return err
}
```

`Locker` 创建后可以复用，配置只读，可并发调用。

## 推荐用法：WithLock

`WithLock` 会阻塞获取锁，执行回调，并在回调返回或 panic 时自动释放锁：

```go
err := locker.WithLock(ctx, "mail:distribute", 30*time.Second, func(ctx context.Context) error {
	return distributeAllMail(ctx)
})
if err != nil {
	return err
}
```

说明：

- `fn` 返回错误时仍会释放锁；业务错误会保留，可用 `errors.Is` 判断。
- 如果 `fn` 和释放都失败，`WithLock` 使用 `errors.Join` 合并返回。
- `fn` panic 时仍会释放锁，panic 继续向上传播。
- 释放使用独立的 3 秒后台超时，不依赖传入的 `ctx` 是否已取消。
- 如果回调成功但释放失败，`WithLock` 会返回释放错误，可用 `errors.Is(err, redislock.ErrNotHeld)` 判断锁是否已经丢失。

## 非阻塞获取：TryLock

拿不到锁时立即返回，适合“抢到就做，抢不到就跳过”的任务：

```go
lock, ok, err := locker.TryLock(ctx, "job:sync", 30*time.Second)
if err != nil {
	return err
}
if !ok {
	// 锁已被其他实例持有，本轮跳过。
	return nil
}
defer unlock(lock)
```

注意：

- `ok=false` 且 `err=nil` 表示锁被占用，不是错误。
- 锁被占用时返回的 `lock` 为 `nil`。
- `key` 为空返回 `ErrEmptyKey`，`ttl<=0` 返回 `ErrInvalidTTL`。

## 阻塞获取：Lock

需要等待其他实例释放锁时使用 `Lock`，它会按重试间隔轮询，直到成功或 `ctx` 取消：

```go
lock, err := locker.Lock(ctx, "job:settle", 30*time.Second)
if err != nil {
	return err
}
defer unlock(lock)

return settle(ctx)
```

`ctx` 取消时返回 `ctx.Err()`，例如 `context.DeadlineExceeded` 或 `context.Canceled`。

手动释放时建议使用独立的清理 context，避免业务 `ctx` 已取消导致释放失败：

```go
func unlock(lock *redislock.Lock) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := lock.Unlock(ctx); err != nil &&
		!errors.Is(err, redislock.ErrNotHeld) {
		log.Printf("unlock %s: %v", lock.Key(), err)
	}
}
```

`ErrNotHeld` 表示锁已经过期或被其他持有者接管；它不会删除别人的锁，但说明当前临界区可能已经失去互斥保护。

## 长任务续期：Refresh

`Refresh` 会把 TTL 重置为获取锁时传入的 TTL。库本身不会在后台自动续期，超过 TTL 的任务必须自行续期：

```go
func keepLockAlive(ctx context.Context, lock *redislock.Lock, ttl time.Duration) {
	interval := ttl / 3
	if interval <= 0 {
		interval = time.Second
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := lock.Refresh(ctx); err != nil {
				log.Printf("refresh %s: %v", lock.Key(), err)
				return
			}
		}
	}
}
```

使用示例：

```go
lock, err := locker.Lock(ctx, "job:long-task", 15*time.Second)
if err != nil {
	return err
}
defer unlock(lock)

refreshCtx, stop := context.WithCancel(ctx)
defer stop()
go keepLockAlive(refreshCtx, lock, lock.TTL())

return runLongTask(ctx)
```

建议续期间隔为 TTL 的 `1/3`。收到 `ErrNotHeld` 后应立即停止继续执行独占逻辑，并视为锁已丢失。

## 完整示例

```go
func RunOnce(ctx context.Context, locker *redislock.Locker) error {
	lock, ok, err := locker.TryLock(ctx, "mail:distribute", 30*time.Second)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}

	// 手动获取锁时，必须确保所有返回路径都会释放。
	defer unlock(lock)

	return distributeAllMail(ctx)
}

func unlock(lock *redislock.Lock) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := lock.Unlock(ctx); err != nil &&
		!errors.Is(err, redislock.ErrNotHeld) {
		log.Printf("unlock %s: %v", lock.Key(), err)
	}
}
```

如果不需要非阻塞语义，优先使用 `WithLock`：

```go
func RunOnce(ctx context.Context, locker *redislock.Locker) error {
	return locker.WithLock(ctx, "mail:distribute", 30*time.Second, distributeAllMail)
}
```

## 配置

```go
locker, err := redislock.New(rdb,
	redislock.WithPrefix("mgame:lock:"),
	redislock.WithRetryInterval(50*time.Millisecond),
)
```

| 选项 | 默认值 | 说明 |
| --- | --- | --- |
| `WithPrefix` | `mgame:lock:` | 锁 key 前缀；传空串表示不加前缀 |
| `WithRetryInterval` | `50ms` | `Lock` 阻塞重试间隔；`<=0` 会被忽略并回退默认值 |

TTL 不提供默认值，必须在调用 `TryLock` / `Lock` / `WithLock` 时传入，且必须大于 `0`。

## API

### Locker

```go
func New(c *redis.Client, opts ...Option) (*Locker, error)
func (l *Locker) TryLock(ctx context.Context, key string, ttl time.Duration) (*Lock, bool, error)
func (l *Locker) Lock(ctx context.Context, key string, ttl time.Duration) (*Lock, error)
func (l *Locker) WithLock(ctx context.Context, key string, ttl time.Duration, fn func(context.Context) error) error
```

| 方法 | 行为 |
| --- | --- |
| `TryLock` | 尝试一次，不等待；`ok=false` 表示锁被占用 |
| `Lock` | 阻塞重试，直到成功或 `ctx` 取消 |
| `WithLock` | 获取锁后执行回调，并在返回或 panic 时自动释放 |

### Lock

```go
func (l *Lock) Key() string
func (l *Lock) Token() string
func (l *Lock) TTL() time.Duration
func (l *Lock) Refresh(ctx context.Context) error
func (l *Lock) Unlock(ctx context.Context) error
```

| 方法 | 行为 |
| --- | --- |
| `Key` | 返回带前缀的完整锁 key |
| `Token` | 返回当前持有者的唯一 token |
| `TTL` | 返回获取锁时使用的 TTL |
| `Refresh` | 仍持有时重置 TTL；已丢失返回 `ErrNotHeld` |
| `Unlock` | 释放锁；已过期或 token 不匹配返回 `ErrNotHeld` |

### 错误

| 错误 | 含义 |
| --- | --- |
| `ErrEmptyKey` | 锁 key 为空 |
| `ErrInvalidTTL` | TTL 小于等于 0 |
| `ErrNotHeld` | 锁已过期或已被其他持有者接管 |

Redis 操作失败时会返回带 key 上下文的包装错误，例如：

```go
fmt.Errorf("redislock acquire %s: %w", key, err)
```

可以用 `errors.Is` / `errors.As` 判断底层原因。

## key 约定

建议使用稳定的业务标识，避免不同任务共用同一个 key：

```go
locker.WithLock(ctx, "mail:distribute", 30*time.Second, doWork)
locker.WithLock(ctx, "rank:settle:power", 30*time.Second, doWork)
locker.WithLock(ctx, "guild:create:"+name, 30*time.Second, doWork)
```

实际 Redis key 为：

```text
mgame:lock:mail:distribute
mgame:lock:rank:settle:power
mgame:lock:guild:create:<name>
```

## 限制与注意事项

- 单 Redis 实例/主从语义，不提供 Redlock 多主容错；故障切换期间不保证互斥。
- 锁不可重入；同一实例重复获取同一 key 也会阻塞或失败。
- TTL 到期后锁会自动释放，即使业务仍在执行。长任务必须续期或保证 TTL 覆盖。
- `Refresh` 失败返回 `ErrNotHeld` 时，说明锁已丢失，应停止继续修改共享状态。
- Lua 校验只能保证“不误删别人的锁”，不能阻止 TTL 过期后的并发执行。
- 对强一致要求极高的场景，应额外使用 fencing token、版本号或数据库条件更新。
- Redis 不可用或操作超时会直接返回错误，调用方需决定跳过、重试或失败。
- 本包不输出日志，也不注册 Prometheus 指标。

## 测试

```bash
go test ./core/redislock
```

包内单元测试使用内存 fake store，不依赖本地 Redis。
