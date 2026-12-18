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

	syncCh   chan mq.Message
	syncOnce sync.Once
}

// NewMQ 创建 MQ chat 后端；timeout<=0 回退 3s。
func NewMQ(conn mq.Client, topo link.Topology, timeout time.Duration) *MQPool {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return &MQPool{
		conn:    conn,
		topo:    topo,
		timeout: timeout,
		post:    net.Post,
		syncCh:  make(chan mq.Message, 1024),
	}
}

// Start 创建 stream 并订阅推送；每个 game 实例使用临时 DeliverNew 消费者，
// 断线期间的消息不重放，由客户端历史接口补齐。
func (g *MQPool) Start(ctx context.Context) error {
	if g.conn == nil {
		return fmt.Errorf("chat mq client required")
	}
	if err := g.conn.EnsureStream(ctx, g.topo.StreamConfig()); err != nil {
		return fmt.Errorf("ensure chat stream: %w", err)
	}
	if _, err := g.conn.Subscribe(ctx, mq.SubscribeOptions{
		Subject:    g.topo.PushSubject(),
		Stream:     g.topo.Stream(),
		Ephemeral:  true,
		DeliverNew: true,
		Handler:    g.onPush,
	}); err != nil {
		return fmt.Errorf("subscribe chat push: %w", err)
	}
	g.syncOnce.Do(func() { go g.syncLoop(ctx) })
	if fn := g.resyncFn(); fn != nil {
		fn()
	}
	log.Infof("chat mq ready rpc=%s push=%s stream=%s", g.topo.RPCSubject(), g.topo.PushSubject(), g.topo.Stream())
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
	if err := g.conn.Health(context.Background()); err != nil {
		log.Warnf("chat mq unavailable uid=%d: %v", t.GetUid(), err)
		return false
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), g.timeout)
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

// SyncGuild 将公会同步写入 JetStream；单 worker 顺序发布，避免事件队列等待网络。
func (g *MQPool) SyncGuild(roleID, oldGuildID, newGuildID int64) bool {
	if roleID <= 0 {
		return false
	}
	data, err := link.EncodeGuildSync(&pb.ChatGuildSync{
		RoleId:     roleID,
		OldGuildId: oldGuildID,
		NewGuildId: newGuildID,
	})
	if err != nil {
		log.Errorf("encode chat guild sync role=%d: %v", roleID, err)
		return false
	}
	header, err := g.topo.SignHeaders(time.Now())
	if err != nil {
		log.Errorf("sign chat guild sync role=%d: %v", roleID, err)
		return false
	}
	msg := mq.Message{
		Subject: g.topo.GuildSyncSubject(roleID),
		Header:  header,
		Payload: data,
	}
	select {
	case g.syncCh <- msg:
		return true
	default:
		log.Warnf("chat guild sync queue full role=%d", roleID)
		return false
	}
}

func (g *MQPool) syncLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-g.syncCh:
			pctx, cancel := context.WithTimeout(context.Background(), g.timeout)
			err := g.conn.Publish(pctx, msg)
			cancel()
			if err != nil {
				log.Warnf("publish chat guild sync subject=%s: %v", msg.Subject, err)
			}
		}
	}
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
