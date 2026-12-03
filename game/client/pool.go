// Package client 提供 game 连接后端服务的公共连接池：实例发现、自动重连、
// 轮询发送与 SessionConnected/SessionClosed 生命周期。
// 各服务握手与业务协议分别放在 guild、rank、chat 子包。
package client

import (
	"context"
	"sync"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/rpc"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/core/metrics"

	"github.com/zhenhuasu/mgame/core/discover"
	"github.com/zhenhuasu/mgame/core/net"
)

var log = logx.New("game.client")

const defaultReconnect = time.Second

var backendMetrics = metrics.Backends()

// Options 连接池配置
type Options struct {
	// Service 服务名（guild/rank/chat），用于连接日志
	Service string
	// Logger 子包的包级 logger；空 = game.client
	Logger *logx.Logger
	// Discovery 实例发现
	Discovery discover.Discovery
	// Reconnect 重连间隔；<=0 = 1s
	Reconnect time.Duration
	// MarkUpOnConnect 连接建立即标记可发送；rank 在 RegisterAck 后才标记
	MarkUpOnConnect bool
	// RequireAuth 仅向握手完成的连接发送（chat）
	RequireAuth bool
	// OnConnected 归属校验后回调，由子包发送各自握手包
	OnConnected func(ses cellnet.Session, addr string)
}

// Pool 公共连接池：每个后端地址一个 tcp.Connector，发送时轮询就绪连接。
type Pool struct {
	service         string
	log             *logx.Logger
	dis             discover.Discovery
	reconnect       time.Duration
	markUpOnConnect bool
	requireAuth     bool
	onConnected     func(ses cellnet.Session, addr string)

	mu     sync.Mutex
	conns  map[string]cellnet.Peer
	up     map[string]bool
	authed map[string]bool
	rr     int
}

// NewPool 创建公共连接池
func NewPool(opts Options) *Pool {
	if opts.Reconnect <= 0 {
		opts.Reconnect = defaultReconnect
	}
	if opts.Logger == nil {
		opts.Logger = log
	}
	return &Pool{
		service:         opts.Service,
		log:             opts.Logger,
		dis:             opts.Discovery,
		reconnect:       opts.Reconnect,
		markUpOnConnect: opts.MarkUpOnConnect,
		requireAuth:     opts.RequireAuth,
		onConnected:     opts.OnConnected,
		conns:           make(map[string]cellnet.Peer),
		up:              make(map[string]bool),
		authed:          make(map[string]bool),
	}
}

// PeerAddr 返回连接 peer 名（即后端地址）。
func PeerAddr(ev cellnet.Event) string {
	if p, ok := ev.Session().Peer().(cellnet.PeerProperty); ok {
		return p.Name()
	}
	return ""
}

// Start 注册公共生命周期 handler、注册子包协议并订阅实例发现。
// 须在事件循环启动前调用。
func (p *Pool) Start(ctx context.Context, registerProtocols func()) {
	net.Register("SessionConnected", p.onSessionConnected)
	net.Register("SessionClosed", p.onSessionClosed)
	if registerProtocols != nil {
		registerProtocols()
	}
	p.dis.Watch(ctx, p.reconcile)
}

func (p *Pool) onSessionConnected(ev cellnet.Event) {
	if ev.Session().Peer().TypeName() != "tcp.Connector" {
		return
	}
	addr := PeerAddr(ev)
	if !p.owns(addr) {
		return
	}
	backendMetrics.Connect(p.service)
	if p.markUpOnConnect {
		p.SetUp(addr, true)
	}
	p.log.Infof("%s connected addr=%s", p.service, addr)
	if p.onConnected != nil {
		p.onConnected(ev.Session(), addr)
	}
}

func (p *Pool) onSessionClosed(ev cellnet.Event) {
	if ev.Session().Peer().TypeName() != "tcp.Connector" {
		return
	}
	msg := ev.Message().(*cellnet.SessionClosed)
	addr := PeerAddr(ev)
	if !p.owns(addr) {
		return
	}
	p.SetUp(addr, false)
	p.log.Warnf("%s disconnected addr=%s reason=%v", p.service, addr, msg.Reason)
}

func (p *Pool) reconcile(addrs []string) {
	want := make(map[string]bool, len(addrs))
	for _, a := range addrs {
		if a != "" {
			want[a] = true
		}
	}

	p.mu.Lock()
	var added, removed []string
	for a := range want {
		if _, ok := p.conns[a]; !ok {
			added = append(added, a)
		}
	}
	for a := range p.conns {
		if !want[a] {
			removed = append(removed, a)
		}
	}
	p.mu.Unlock()

	for _, addr := range added {
		p.connect(addr)
	}
	for _, addr := range removed {
		p.disconnect(addr)
	}
	if len(added) > 0 || len(removed) > 0 {
		p.log.Infof("%s discovery updated total=%d added=%v removed=%v",
			p.service, len(want), added, removed)
	}
}

func (p *Pool) connect(addr string) {
	peer := net.Connect(net.Options{
		Name:      addr,
		Addr:      addr,
		Reconnect: p.reconnect,
	})

	p.mu.Lock()
	if _, dup := p.conns[addr]; dup {
		p.mu.Unlock()
		if gp, ok := peer.(cellnet.GenericPeer); ok {
			gp.Stop()
		}
		return
	}
	p.conns[addr] = peer
	p.mu.Unlock()

	p.log.Infof("%s connector start addr=%s", p.service, addr)
}

func (p *Pool) disconnect(addr string) {
	p.mu.Lock()
	peer, ok := p.conns[addr]
	delete(p.conns, addr)
	delete(p.up, addr)
	delete(p.authed, addr)
	p.mu.Unlock()
	backendMetrics.DeleteAddr(p.service, addr)
	if !ok {
		return
	}
	if gp, ok2 := peer.(cellnet.GenericPeer); ok2 {
		gp.Stop()
	}
	p.log.Infof("%s connector stop addr=%s", p.service, addr)
}

func (p *Pool) owns(addr string) bool {
	p.mu.Lock()
	_, ok := p.conns[addr]
	p.mu.Unlock()
	if ok {
		return true
	}
	for _, a := range p.dis.Addrs() {
		if a == addr {
			return true
		}
	}
	return false
}

// SetUp 标记地址是否已连通（rank 在 RegisterAck 后置 true）。
// 置 false 时同时清除握手状态。
func (p *Pool) SetUp(addr string, up bool) {
	p.mu.Lock()
	p.up[addr] = up
	if !up {
		p.authed[addr] = false
	}
	p.mu.Unlock()
	backendMetrics.SetUp(p.service, addr, up)
}

// SetAuthed 标记地址是否已完成内网握手（chat 发送前置条件）。
func (p *Pool) SetAuthed(addr string, ok bool) {
	p.mu.Lock()
	p.authed[addr] = ok
	p.mu.Unlock()
}

// Send 选择就绪连接发送消息；无可用连接返回 false。
func (p *Pool) Send(msg interface{}) bool {
	p.mu.Lock()
	ses, ok := p.pickLocked()
	p.mu.Unlock()
	if !ok {
		backendMetrics.Send(p.service, "send", "unavailable")
		return false
	}
	ses.Send(msg)
	backendMetrics.Send(p.service, "send", "ok")
	return true
}

// Call 选择就绪连接发起 cellnet RPC；无可用连接返回 false。
func (p *Pool) Call(req interface{}, timeout time.Duration, cb func(interface{})) bool {
	p.mu.Lock()
	ses, ok := p.pickLocked()
	p.mu.Unlock()
	if !ok {
		backendMetrics.Send(p.service, "rpc", "unavailable")
		return false
	}
	rpc.Call(ses, req, timeout, cb)
	backendMetrics.Send(p.service, "rpc", "ok")
	return true
}

// pickLocked 轮询选择一个已就绪会话，调用方须持有 p.mu。
func (p *Pool) pickLocked() (cellnet.Session, bool) {
	addrs := p.dis.Addrs()
	if len(addrs) == 0 {
		return nil, false
	}
	for i := 0; i < len(addrs); i++ {
		idx := (p.rr + i) % len(addrs)
		addr := addrs[idx]
		peer, ok := p.conns[addr]
		if !ok || !p.up[addr] {
			continue
		}
		if p.requireAuth && !p.authed[addr] {
			continue
		}
		ses := peer.(cellnet.TCPConnector).Session()
		if ses == nil {
			continue
		}
		p.rr = (idx + 1) % len(addrs)
		return ses, true
	}
	return nil, false
}
