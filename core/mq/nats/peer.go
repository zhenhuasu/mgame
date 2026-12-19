// Package nats 提供基于 JetStream 的 cellnet MQ 连接器。
//
// 用法：
//
//	conn, err := nats.Open(ctx, nats.Options{Config: cfg.MQ, Queue: net.Queue(), OnEvent: nil})
//	if err != nil { ... }
//	defer conn.Close()
//	_ = conn.EnsureStream(ctx, mq.StreamConfig{...})
//	sub, _ := conn.Subscribe(ctx, mq.SubscribeOptions{...})
//
// 连接器实现 cellnet.TCPConnector 以便复用现有 peer 生命周期，但不使用 LTV 帧，
// 业务消息必须通过 mq.Message 订阅回调处理，不能走 net.dispatch protobuf 分发。
package nats

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/peer"
	"github.com/nats-io/nats.go"

	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/mq"
)

const (
	// PeerType cellnet peer 类型。
	PeerType = "nats.Connector"
	// ProcName NATS connector 绑定的 cellnet proc。
	ProcName = "mq.nats"
)

// Options 打开连接器参数。
type Options struct {
	// Config MQ 连接配置。
	Config config.MQ
	// Queue cellnet 事件队列；nil 表示直接在当前 goroutine 回调。
	Queue cellnet.EventQueue
	// OnEvent 可选事件回调；为空时使用 ProcEvent 内部 handler。
	OnEvent cellnet.EventCallback
}

// Connector 是 NATS JetStream 的 cellnet connector。
//
// 注意：Open 会立即建立 NATS 连接；Start 仅用于直接通过 peer.NewGenericPeer
// 创建后的 cellnet 生命周期兼容。
type Connector struct {
	peer.SessionManager // interface

	//5个struct
	peer.CorePeerProperty
	peer.CoreContextSet
	peer.CoreRunningTag
	peer.CoreProcBundle
	peer.CoreTCPSocketOption

	cfg config.MQ
	log *logx.Logger

	onEvent cellnet.EventCallback

	mu     sync.Mutex
	nc     *nats.Conn
	js     nats.JetStreamContext
	ses    *session
	subs   map[string]*subscription
	closed bool

	reconnectHooks []func()

	connected   bool
	loopStarted bool

	sendCh   chan *mq.Message
	stopCh   chan struct{}
	sendDone chan struct{}

	reconDur time.Duration

	stopOnce sync.Once
}

func newConnector() *Connector {
	c := &Connector{
		SessionManager: &peer.CoreSessionManager{},
		log:            logx.New("mq.nats"),
		subs:           map[string]*subscription{},
		sendCh:         make(chan *mq.Message, 256),
		stopCh:         make(chan struct{}),
		sendDone:       make(chan struct{}),
	}
	c.Init()
	return c
}

func init() {
	peer.RegisterPeerCreator(func() cellnet.Peer {
		return newConnector()
	})
}

// Open 创建并连接 NATS。cfg 未启用时返回 (nil, nil)。
func Open(ctx context.Context, opt Options) (*Connector, error) {
	if err := opt.Config.Validate(); err != nil {
		return nil, err
	}
	if !opt.Config.Active() {
		return nil, nil
	}

	p := peer.NewGenericPeer(PeerType, "nats", strings.Join(opt.Config.Addrs, ","), opt.Queue)
	c, ok := p.(*Connector)
	if !ok {
		return nil, fmt.Errorf("mq/nats: unexpected peer type %T", p)
	}
	c.cfg = opt.Config
	c.onEvent = opt.OnEvent
	if err := c.connect(ctx); err != nil {
		c.Stop()
		return nil, err
	}
	return c, nil
}

// Start 实现 cellnet.Peer；正常使用应调用 Open。
func (c *Connector) Start() cellnet.Peer {
	if c.IsRunning() {
		return c
	}
	if !c.cfg.Active() {
		c.log.Warnf("nats start skipped: mq not active")
		return c
	}
	go func() {
		if err := c.connect(context.Background()); err != nil {
			c.log.Errorf("nats connect failed: %v", err)
			c.SetRunning(false)
		}
	}()
	return c
}

// Stop 关闭订阅和 NATS 连接。
func (c *Connector) Stop() {
	c.stopOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		subs := make([]*subscription, 0, len(c.subs))
		for _, sub := range c.subs {
			subs = append(subs, sub)
		}
		c.subs = map[string]*subscription{}
		nc := c.nc
		ses := c.ses
		loopStarted := c.loopStarted
		c.mu.Unlock()

		close(c.stopCh)
		if loopStarted {
			select {
			case <-c.sendDone:
			case <-time.After(time.Second):
			}
		}
		for _, sub := range subs {
			_ = sub.Unsubscribe()
		}

		if nc != nil {
			done := make(chan struct{})
			go func() {
				_ = nc.Drain()
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				nc.Close()
			}
		}

		c.emitClosed()

		c.mu.Lock()
		c.nc = nil
		c.js = nil
		c.ses = nil
		c.mu.Unlock()

		c.SetRunning(false)
		mqUp.WithLabelValues(c.Address()).Set(0)
		if ses != nil {
			c.SessionManager.Remove(ses)
		}
	})
}

// Close 实现 io.Closer。
func (c *Connector) Close() error {
	c.Stop()
	return nil
}

func (c *Connector) connect(ctx context.Context) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return mq.ErrClosed
	}
	c.mu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}

	opts := []nats.Option{
		nats.Name("mgame-" + c.cfg.Prefix),
		nats.Timeout(time.Duration(c.cfg.ConnectTimeoutMs) * time.Millisecond),
		nats.ReconnectWait(time.Duration(c.cfg.ReconnectWaitMs) * time.Millisecond),
		nats.MaxReconnects(c.cfg.MaxReconnects),
		nats.DisconnectErrHandler(c.onDisconnect),
		nats.ReconnectHandler(c.onReconnect),
		nats.ClosedHandler(c.onClosed),
		nats.ErrorHandler(c.onError),
	}
	if c.cfg.Token != "" {
		opts = append(opts, nats.Token(c.cfg.Token))
	} else if c.cfg.User != "" {
		opts = append(opts, nats.UserInfo(c.cfg.User, c.cfg.Password))
	}
	if c.cfg.TLS.Enabled {
		tlsCfg, err := c.tlsConfig()
		if err != nil {
			mqConnectTotal.WithLabelValues(c.Address(), "error").Inc()
			return err
		}
		opts = append(opts, nats.Secure(tlsCfg))
	}

	nc, err := nats.Connect(strings.Join(c.cfg.Addrs, ","), opts...)
	if err != nil {
		mqConnectTotal.WithLabelValues(c.Address(), "error").Inc()
		return fmt.Errorf("mq/nats: connect %s: %w", c.Address(), err)
	}

	js, err := nc.JetStream(nats.MaxWait(5 * time.Second))
	if err != nil {
		nc.Close()
		mqConnectTotal.WithLabelValues(c.Address(), "error").Inc()
		return fmt.Errorf("mq/nats: jetstream: %w", err)
	}
	if _, err := js.AccountInfo(); err != nil {
		nc.Close()
		mqConnectTotal.WithLabelValues(c.Address(), "error").Inc()
		return fmt.Errorf("mq/nats: account info: %w", err)
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		nc.Close()
		return mq.ErrClosed
	}
	ses := newSession(c, nc)
	c.nc = nc
	c.js = js
	c.ses = ses
	c.SessionManager.Add(ses)
	c.mu.Unlock()

	bindProcessor(c)
	c.SetRunning(true)
	mqUp.WithLabelValues(c.Address()).Set(1)
	mqConnectTotal.WithLabelValues(c.Address(), "ok").Inc()

	c.mu.Lock()
	c.loopStarted = true
	c.mu.Unlock()
	go c.sendLoop()
	c.emitConnected()
	return nil
}

func (c *Connector) sendLoop() {
	defer close(c.sendDone)
	for {
		select {
		case <-c.stopCh:
			return
		case msg := <-c.sendCh:
			if msg == nil {
				continue
			}
			c.SendMessage(&cellnet.SendMsgEvent{Ses: c.sessionOrNil(), Msg: msg})
		}
	}
}

func (c *Connector) onDisconnect(_ *nats.Conn, err error) {
	if err != nil {
		c.log.Warnf("nats disconnected: %v", err)
	}
	mqUp.WithLabelValues(c.Address()).Set(0)
	c.emitClosed()
}

func (c *Connector) onReconnect(_ *nats.Conn) {
	mqReconnectTotal.WithLabelValues(c.Address()).Inc()
	mqUp.WithLabelValues(c.Address()).Set(1)
	c.emitConnected()
	c.mu.Lock()
	hooks := append([]func(){}, c.reconnectHooks...)
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return
	}
	for _, fn := range hooks {
		go fn()
	}
}

// OnReconnect 注册连接恢复回调；回调在独立 goroutine 执行，避免阻塞 NATS 事件处理。
// 用于重建长时间 Pull 消费循环或补偿离线期间的业务同步。
func (c *Connector) OnReconnect(fn func()) {
	if fn == nil {
		return
	}
	c.mu.Lock()
	c.reconnectHooks = append(c.reconnectHooks, fn)
	c.mu.Unlock()
}

func (c *Connector) tlsConfig() (*tls.Config, error) {
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: c.cfg.TLS.ServerName,
	}
	if c.cfg.TLS.CAFile != "" {
		pemData, err := os.ReadFile(c.cfg.TLS.CAFile)
		if err != nil {
			return nil, fmt.Errorf("mq/nats: read ca: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, fmt.Errorf("mq/nats: invalid ca file %s", c.cfg.TLS.CAFile)
		}
		tlsCfg.RootCAs = pool
	}
	if c.cfg.TLS.CertFile != "" {
		cert, err := tls.LoadX509KeyPair(c.cfg.TLS.CertFile, c.cfg.TLS.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("mq/nats: load client cert: %w", err)
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}
	return tlsCfg, nil
}

func (c *Connector) onClosed(_ *nats.Conn) {
	mqUp.WithLabelValues(c.Address()).Set(0)
	c.emitClosed()
}

func (c *Connector) onError(_ *nats.Conn, _ *nats.Subscription, err error) {
	if err != nil {
		c.log.Warnf("nats async error: %v", err)
	}
}

func (c *Connector) emitConnected() {
	c.mu.Lock()
	if c.closed || c.connected {
		c.mu.Unlock()
		return
	}
	c.connected = true
	ses := c.ses
	c.mu.Unlock()

	if ses != nil {
		c.emitEvent(&cellnet.RecvMsgEvent{Ses: ses, Msg: &cellnet.SessionConnected{}})
	}
}

func (c *Connector) emitClosed() {
	c.mu.Lock()
	if !c.connected {
		c.mu.Unlock()
		return
	}
	c.connected = false
	ses := c.ses
	c.mu.Unlock()

	if ses != nil {
		c.emitEvent(&cellnet.RecvMsgEvent{Ses: ses, Msg: &cellnet.SessionClosed{}})
	}
}

func (c *Connector) emitEvent(ev cellnet.Event) {
	cellnet.QueuedCall(c.Queue(), func() {
		c.ProcEvent(ev)
	})
}

func (c *Connector) sessionOrNil() cellnet.Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ses == nil {
		return nil
	}
	return c.ses
}

// Publish 发布 JetStream 消息。
func (c *Connector) Publish(ctx context.Context, msg mq.Message) error {
	if msg.Subject == "" {
		return fmt.Errorf("mq/nats: subject required")
	}
	c.mu.Lock()
	nc, js := c.nc, c.js
	closed := c.closed
	c.mu.Unlock()
	if closed || nc == nil || js == nil || nc.IsClosed() {
		return mq.ErrUnavailable
	}

	nm := &nats.Msg{
		Subject: msg.Subject,
		Header:  nats.Header{},
		Data:    msg.Payload,
	}
	if msg.ID != "" {
		nm.Header.Set(nats.MsgIdHdr, msg.ID)
	}
	if msg.Key != "" {
		nm.Header.Set("X-Mgame-Key", msg.Key)
	}
	for k, v := range msg.Header {
		nm.Header.Set(k, v)
	}

	pubOpts := []nats.PubOpt{}
	if msg.ID != "" {
		pubOpts = append(pubOpts, nats.MsgId(msg.ID))
	}
	if ctx != nil {
		pubOpts = append(pubOpts, nats.Context(ctx))
	}

	start := time.Now()
	ack, err := js.PublishMsg(nm, pubOpts...)
	if err != nil {
		observePublish(msg.Subject, start, err)
		return fmt.Errorf("mq/nats: publish %s: %w", msg.Subject, err)
	}
	_ = ack
	observePublish(msg.Subject, start, nil)
	return nil
}

// Request 发送同步 Request/Reply 请求。
func (c *Connector) Request(ctx context.Context, msg mq.Message) (mq.Message, error) {
	if msg.Subject == "" {
		return mq.Message{}, fmt.Errorf("mq/nats: subject required")
	}
	c.mu.Lock()
	nc := c.nc
	closed := c.closed
	c.mu.Unlock()
	if closed || nc == nil || nc.IsClosed() {
		return mq.Message{}, mq.ErrUnavailable
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(c.cfg.RequestTimeoutMs)*time.Millisecond)
		defer cancel()
	}

	nm := &nats.Msg{
		Subject: msg.Subject,
		Header:  nats.Header{},
		Data:    msg.Payload,
	}
	if msg.ID != "" {
		nm.Header.Set(nats.MsgIdHdr, msg.ID)
	}
	if msg.Key != "" {
		nm.Header.Set("X-Mgame-Key", msg.Key)
	}
	for k, v := range msg.Header {
		nm.Header.Set(k, v)
	}

	start := time.Now()
	resp, err := nc.RequestMsgWithContext(ctx, nm)
	if err != nil {
		observeRequest(msg.Subject, start, err)
		return mq.Message{}, fmt.Errorf("mq/nats: request %s: %w", msg.Subject, err)
	}
	observeRequest(msg.Subject, start, nil)
	return messageOf(resp), nil
}

// Health 检查连接状态。
func (c *Connector) Health(_ context.Context) error {
	c.mu.Lock()
	nc := c.nc
	closed := c.closed
	c.mu.Unlock()
	if closed || nc == nil || nc.IsClosed() {
		return mq.ErrUnavailable
	}
	if nc.Status() != nats.CONNECTED {
		return fmt.Errorf("mq/nats: status %s: %w", nc.Status(), mq.ErrUnavailable)
	}
	return nil
}

// IsReady 实现 cellnet.PeerReadyChecker。
func (c *Connector) IsReady() bool {
	return c.Health(context.Background()) == nil
}

// TypeName 实现 cellnet.Peer。
func (c *Connector) TypeName() string {
	return PeerType
}

// Session 实现 cellnet.TCPConnector。
func (c *Connector) Session() cellnet.Session {
	return c.sessionOrNil()
}

// SetSessionManager 实现 cellnet.TCPConnector。
func (c *Connector) SetSessionManager(raw interface{}) {
	c.SessionManager = raw.(peer.SessionManager)
}

// ReconnectDuration 实现 cellnet.TCPConnector。
func (c *Connector) ReconnectDuration() time.Duration {
	return c.reconDur
}

// SetReconnectDuration 实现 cellnet.TCPConnector。
func (c *Connector) SetReconnectDuration(v time.Duration) {
	c.reconDur = v
}

// Port 实现 cellnet.TCPConnector；NATS 没有本地监听端口。
func (c *Connector) Port() int {
	return 0
}
