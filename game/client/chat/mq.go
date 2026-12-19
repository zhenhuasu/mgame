package chat

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/zhenhuasu/mgame/chat/link"
	"github.com/zhenhuasu/mgame/core/mq"
	"github.com/zhenhuasu/mgame/core/net"

	pb "github.com/zhenhuasu/mgame/proto"
)

// MQPool game→chat 的 NATS 实现：RPC 走核心 NATS，推送走 JetStream。
// 保留与 TCP Pool 相同的 ChatBackend 接口，便于按配置切换。
type MQPool struct {
	conn    mq.Client
	topo    link.Topology
	timeout time.Duration
	post    func(func())

	mu     sync.RWMutex
	fwd    Forwarder
	resync func()

	syncOnce sync.Once

	syncMu      sync.Mutex
	pendingSync map[int64]*guildSyncJob
	syncWake    chan struct{}
}

// guildSyncJob 单个角色的最新公会同步状态；同角色覆盖合并，按版本只升不降。
type guildSyncJob struct {
	roleID     int64
	newGuildID int64
	version    uint64
	nextTry    time.Time
	attempts   int
}

// NewMQ 创建 MQ chat 后端；timeout<=0 回退 3s。
func NewMQ(conn mq.Client, topo link.Topology, timeout time.Duration) *MQPool {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return &MQPool{
		conn:        conn,
		topo:        topo,
		timeout:     timeout,
		post:        net.Post,
		pendingSync: make(map[int64]*guildSyncJob),
		syncWake:    make(chan struct{}, 1),
	}
}

// Start 创建 stream 并订阅推送；每个 game 实例使用临时 DeliverNew 消费者，
// 断线期间的消息不重放，由客户端历史接口补齐。
func (g *MQPool) Start(ctx context.Context) error {
	if g.conn == nil {
		return fmt.Errorf("chat mq client required")
	}
	for _, cfg := range g.topo.StreamConfigs() {
		if err := g.conn.EnsureStream(ctx, cfg); err != nil {
			return fmt.Errorf("ensure chat stream %s: %w", cfg.Name, err)
		}
	}
	if _, err := g.conn.Subscribe(ctx, mq.SubscribeOptions{
		Subject:    g.topo.PushSubject(),
		Stream:     g.topo.PushStream(),
		Ephemeral:  true,
		DeliverNew: true,
		Handler:    g.onPush,
	}); err != nil {
		return fmt.Errorf("subscribe chat push: %w", err)
	}
	g.syncOnce.Do(func() { go g.syncLoop(ctx) })
	if rn, ok := g.conn.(interface{ OnReconnect(func()) }); ok {
		// NATS 自动重连后重新拉取在线角色当前版本，补发断线期间可能失败的 GuildSync。
		rn.OnReconnect(func() {
			g.post(func() {
				if fn := g.resyncFn(); fn != nil {
					fn()
				}
			})
		})
	}
	if fn := g.resyncFn(); fn != nil {
		fn()
	}
	log.Infof("chat mq ready rpc=%s push=%s push_stream=%s guild_stream=%s",
		g.topo.RPCSubject(), g.topo.PushSubject(), g.topo.PushStream(), g.topo.GuildStream())
	return nil
}

// SetForwarder 注入下行投递回调，须在 Start 之前调用。
func (g *MQPool) SetForwarder(f Forwarder) {
	g.mu.Lock()
	g.fwd = f
	g.mu.Unlock()
}

func (g *MQPool) forwarder() Forwarder {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.fwd
}

// SetResync 设置 MQ 订阅建立后的公会房间全量补同步回调。
func (g *MQPool) SetResync(fn func()) {
	g.mu.Lock()
	g.resync = fn
	g.mu.Unlock()
}

func (g *MQPool) resyncFn() func() {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.resync
}

// SendChat 异步发起 RPC，避免阻塞 game 事件队列。
// 返回 true 表示请求已接受；失败/超时通过 onFail 回投事件队列。
func (g *MQPool) SendChat(t *pb.Transmit, onFail func()) bool {
	req, err := g.topo.RPCRequest(t)
	if err != nil {
		log.Errorf("encode chat mq request uid=%d: %v", t.GetUid(), err)
		return false
	}
	deadline := time.Now().Add(g.timeout)
	link.SetRPCDeadline(&req, deadline)
	if err := g.conn.Health(context.Background()); err != nil {
		log.Warnf("chat mq unavailable uid=%d: %v", t.GetUid(), err)
		return false
	}
	go func() {
		ctx, cancel := context.WithDeadline(context.Background(), deadline)
		defer cancel()
		resp, err := g.conn.Request(ctx, req)
		if err != nil {
			log.Warnf("chat mq request uid=%d role=%d: %v", t.GetUid(), t.GetRoleId(), err)
			g.fail(onFail)
			return
		}
		s2c, err := link.DecodeChatS2C(resp.Payload)
		if err != nil {
			log.Warnf("decode chat mq response uid=%d: %v", t.GetUid(), err)
			g.fail(onFail)
			return
		}
		g.post(func() {
			if fwd := g.forwarder(); fwd != nil {
				fwd.ForwardChatS2C(s2c.Uid, s2c.MsgId, s2c.Payload)
			}
		})
	}()
	return true
}

// fail 在事件队列内执行错误 Ack 回调，保证与连接/业务消息串行。
func (g *MQPool) fail(onFail func()) {
	if onFail == nil {
		return
	}
	g.post(onFail)
}

// SyncGuild 记录/合并角色公会同步并异步发布到 JetStream；失败自动重试，不会丢失最新状态。
// oldGuildID 仅兼容旧签名，chat Lua 以 Redis 当前映射为准清理旧房间。
func (g *MQPool) SyncGuild(roleID, _ int64, newGuildID int64, version uint64) bool {
	if roleID <= 0 {
		return false
	}
	g.syncMu.Lock()
	if cur, ok := g.pendingSync[roleID]; ok && cur.version > version {
		// 已有更新版本待发，旧版本直接忽略。
		g.syncMu.Unlock()
		return true
	} else if ok {
		cur.newGuildID = newGuildID
		cur.version = version
	} else {
		g.pendingSync[roleID] = &guildSyncJob{
			roleID:     roleID,
			newGuildID: newGuildID,
			version:    version,
		}
	}
	g.syncMu.Unlock()
	select {
	case g.syncWake <- struct{}{}:
	default:
	}
	return true
}

// syncLoop 单 worker 顺序发布待同步角色；版本由 chat 侧原子校验，重复/乱序消息安全跳过。
func (g *MQPool) syncLoop(ctx context.Context) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-g.syncWake:
		case <-ticker.C:
		}
		for _, job := range g.snapshotDueSync(time.Now()) {
			if ctx.Err() != nil {
				return
			}
			if err := g.publishGuildSync(ctx, job); err != nil {
				g.retryGuildSync(job, err)
				continue
			}
			g.completeGuildSync(job)
		}
	}
}

func (g *MQPool) snapshotDueSync(now time.Time) []guildSyncJob {
	g.syncMu.Lock()
	defer g.syncMu.Unlock()
	out := make([]guildSyncJob, 0, len(g.pendingSync))
	for _, job := range g.pendingSync {
		if job.nextTry.IsZero() || !now.Before(job.nextTry) {
			out = append(out, *job)
		}
	}
	return out
}

func (g *MQPool) publishGuildSync(ctx context.Context, job guildSyncJob) error {
	data, err := link.EncodeGuildSync(&pb.ChatGuildSync{
		RoleId:     job.roleID,
		OldGuildId: 0,
		NewGuildId: job.newGuildID,
		Version:    job.version,
	})
	if err != nil {
		return fmt.Errorf("encode role=%d: %w", job.roleID, err)
	}
	header, err := g.topo.SignHeaders(time.Now())
	if err != nil {
		return fmt.Errorf("sign role=%d: %w", job.roleID, err)
	}
	pctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	msg := mq.Message{
		Subject: g.topo.GuildSyncSubject(job.roleID),
		Header:  header,
		Payload: data,
	}
	if err := g.conn.Publish(pctx, msg); err != nil {
		return fmt.Errorf("publish role=%d guild=%d version=%d: %w", job.roleID, job.newGuildID, job.version, err)
	}
	return nil
}

func (g *MQPool) retryGuildSync(job guildSyncJob, err error) {
	g.syncMu.Lock()
	cur, ok := g.pendingSync[job.roleID]
	if ok && cur.version == job.version {
		cur.attempts++
		backoff := time.Duration(cur.attempts) * 500 * time.Millisecond
		if backoff > 5*time.Second {
			backoff = 5 * time.Second
		}
		cur.nextTry = time.Now().Add(backoff)
		job.attempts = cur.attempts
	}
	g.syncMu.Unlock()
	log.Warnf("chat guild sync retry role=%d guild=%d version=%d attempt=%d: %v",
		job.roleID, job.newGuildID, job.version, job.attempts, err)
}

func (g *MQPool) completeGuildSync(job guildSyncJob) {
	g.syncMu.Lock()
	if cur, ok := g.pendingSync[job.roleID]; ok && cur.version == job.version {
		delete(g.pendingSync, job.roleID)
	}
	g.syncMu.Unlock()
}

// onPush 由 NATS connector 的事件队列回调，直接投递给 game handler。
func (g *MQPool) onPush(_ context.Context, msg mq.Message) error {
	if err := g.topo.VerifyHeaders(msg.Header, time.Now()); err != nil {
		log.Warnf("drop chat push subject=%s: %v", msg.Subject, err)
		return nil
	}
	out, err := link.DecodePush(msg.Payload)
	if err != nil {
		log.Warnf("drop chat push subject=%s: decode: %v", msg.Subject, err)
		return nil
	}
	if fwd := g.forwarder(); fwd != nil {
		fwd.PushChat(out.All, out.RoleIds, out.ExcludeRoleId, out.Message)
	}
	return nil
}
