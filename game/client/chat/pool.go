// Package chat game→chat 内网：连接池、HMAC 握手、聊天回包与推送。
package chat

import (
	"context"
	"sync"

	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/discover"
	"github.com/zhenhuasu/mgame/game/client"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("game.chatclient")

// Forwarder 下行投递回调（game handler 实现）
type Forwarder interface {
	ForwardChatS2C(uid int64, msgID uint32, payload []byte)
	PushChat(all bool, roleIDs []int64, excludeRoleID int64, msg *pb.ChatMessage)
}

// Pool game→chat 连接池：公共连接管理来自 client.Pool，
// 仅向已握手的 chat 连接发送。
type Pool struct {
	*client.Pool

	mu     sync.RWMutex
	fwd    Forwarder
	resync func()
}

// New 创建连接池
func New(gameID, serverID, secret string, dis discover.Discovery) *Pool {
	return &Pool{
		Pool: client.NewPool(client.Options{
			Service:         "chat",
			Logger:          log,
			Discovery:       dis,
			MarkUpOnConnect: true,
			RequireAuth:     true,
			OnConnected: func(ses cellnet.Session, addr string) {
				ses.Send(signRegisterChat(secret, gameID, serverID))
			},
		}),
	}
}

// Start 注册 chat 协议并订阅 chat 实例发现（TCP 模式不会启动失败）。
func (g *Pool) Start(ctx context.Context) error {
	g.Pool.Start(ctx, func() { registerHandlers(g) })
	return nil
}

// SetForwarder 注入下行投递回调，须在 Start 之前调用
func (g *Pool) SetForwarder(f Forwarder) {
	g.mu.Lock()
	g.fwd = f
	g.mu.Unlock()
}

func (g *Pool) forwarder() Forwarder {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.fwd
}

// SetResync 设置 chat 重连后的公会房间全量补同步回调
func (g *Pool) SetResync(fn func()) {
	g.mu.Lock()
	g.resync = fn
	g.mu.Unlock()
}

func (g *Pool) resyncFn() func() {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.resync
}

// SendChat 选择就绪连接发送聊天请求；无可用连接返回 false。
// TCP 发送后断链无法可靠感知，onFail 不使用，保留既有超时语义。
func (g *Pool) SendChat(t *pb.Transmit, _ func()) bool {
	return g.Pool.Send(t)
}

// SyncGuild 发送公会房间同步；无可用连接返回 false
func (g *Pool) SyncGuild(roleID, oldGuildID, newGuildID int64, version uint64) bool {
	return g.Pool.Send(&pb.ChatGuildSync{
		RoleId:     roleID,
		OldGuildId: oldGuildID,
		NewGuildId: newGuildID,
		Version:    version,
	})
}
