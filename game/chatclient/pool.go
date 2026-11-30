package chatclient

import (
	"context"
	"sync"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/golog"

	"github.com/zhenhuasu/mgame/core/discover"
	"github.com/zhenhuasu/mgame/core/net"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = golog.New("game.chatclient")

// Forwarder 下行投递回调（game handler 实现）
type Forwarder interface {
	ForwardChatS2C(uid int64, msgID uint32, payload []byte)
	PushChat(all bool, roleIDs []int64, excludeRoleID int64, msg *pb.ChatMessage)
}

// Pool game→chat 连接池：每个 chat 地址一个 tcp.Connector（自动重连），
// 消息发送轮询任一就绪连接；chat 无状态，数据落 Redis/Mongo。
type Pool struct {
	gameID string
	dis    discover.Discovery
	fwd    Forwarder
	resync func()

	mu     sync.Mutex
	conns  map[string]cellnet.Peer
	up     map[string]bool
	authed map[string]bool
	rr     int
}

// New 创建连接池
func New(gameID string, dis discover.Discovery) *Pool {
	return &Pool{
		gameID: gameID,
		dis:    dis,
		conns:  make(map[string]cellnet.Peer),
		up:     make(map[string]bool),
		authed: make(map[string]bool),
	}
}

// SetForwarder 注入下行投递回调，须在 Start 之前调用
func (g *Pool) SetForwarder(f Forwarder) {
	g.mu.Lock()
	g.fwd = f
	g.mu.Unlock()
}

// SetResync 设置 chat 重连后的公会房间全量补同步回调
func (g *Pool) SetResync(fn func()) {
	g.mu.Lock()
	g.resync = fn
	g.mu.Unlock()
}

// Start 注册处理函数并订阅 chat 实例发现
func (g *Pool) Start(ctx context.Context) {
	registerHandlers(g)
	g.dis.Watch(ctx, g.reconcile)
}

func (g *Pool) reconcile(addrs []string) {
	want := make(map[string]bool, len(addrs))
	for _, a := range addrs {
		if a != "" {
			want[a] = true
		}
	}

	g.mu.Lock()
	var added, removed []string
	for a := range want {
		if _, ok := g.conns[a]; !ok {
			added = append(added, a)
		}
	}
	for a := range g.conns {
		if !want[a] {
			removed = append(removed, a)
		}
	}
	g.mu.Unlock()

	for _, addr := range added {
		g.connect(addr)
	}
	for _, addr := range removed {
		g.disconnect(addr)
	}
	if len(added) > 0 || len(removed) > 0 {
		log.Infof("chat discovery updated total=%d added=%v removed=%v", len(want), added, removed)
	}
}

func (g *Pool) connect(addr string) {
	p := net.Connect(net.Options{
		Name:      addr,
		Addr:      addr,
		Reconnect: time.Second,
	})

	g.mu.Lock()
	if _, dup := g.conns[addr]; dup {
		g.mu.Unlock()
		if gp, ok := p.(cellnet.GenericPeer); ok {
			gp.Stop()
		}
		return
	}
	g.conns[addr] = p
	g.mu.Unlock()

	log.Infof("chat connector start addr=%s", addr)
}

func (g *Pool) disconnect(addr string) {
	g.mu.Lock()
	p, ok := g.conns[addr]
	delete(g.conns, addr)
	delete(g.up, addr)
	delete(g.authed, addr)
	g.mu.Unlock()
	if !ok {
		return
	}
	if gp, ok2 := p.(cellnet.GenericPeer); ok2 {
		gp.Stop()
	}
	log.Infof("chat connector stop addr=%s", addr)
}

func (g *Pool) owns(addr string) bool {
	g.mu.Lock()
	_, ok := g.conns[addr]
	g.mu.Unlock()
	if ok {
		return true
	}
	for _, a := range g.dis.Addrs() {
		if a == addr {
			return true
		}
	}
	return false
}

func (g *Pool) setUp(addr string, up bool) {
	g.mu.Lock()
	g.up[addr] = up
	if !up {
		g.authed[addr] = false
	}
	g.mu.Unlock()
}

func (g *Pool) setAuthed(addr string, ok bool) {
	g.mu.Lock()
	g.authed[addr] = ok
	g.mu.Unlock()
}

// SendChat 选择就绪连接发送聊天请求；无可用连接返回 false
func (g *Pool) SendChat(t *pb.Transmit) bool {
	g.mu.Lock()
	ses, ok := g.pickLocked()
	g.mu.Unlock()
	if !ok {
		return false
	}
	ses.Send(t)
	return true
}

// SyncGuild 发送公会房间同步；无可用连接返回 false
func (g *Pool) SyncGuild(roleID, oldGuildID, newGuildID int64) bool {
	g.mu.Lock()
	ses, ok := g.pickLocked()
	g.mu.Unlock()
	if !ok {
		return false
	}
	ses.Send(&pb.ChatGuildSync{RoleId: roleID, OldGuildId: oldGuildID, NewGuildId: newGuildID})
	return true
}

// pickLocked 轮询选择一个已就绪的 chat 会话
func (g *Pool) pickLocked() (cellnet.Session, bool) {
	addrs := g.dis.Addrs()
	if len(addrs) == 0 {
		return nil, false
	}
	for i := 0; i < len(addrs); i++ {
		idx := (g.rr + i) % len(addrs)
		addr := addrs[idx]
		p, ok := g.conns[addr]
		if !ok || !g.up[addr] || !g.authed[addr] {
			continue
		}
		ses := p.(cellnet.TCPConnector).Session()
		if ses == nil {
			continue
		}
		g.rr = (idx + 1) % len(addrs)
		return ses, true
	}
	return nil, false
}
