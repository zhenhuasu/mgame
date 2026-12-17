// Package guild game→guild 内网：连接池、HMAC 握手、GuildS2C/GuildNotify 下行投递。
package guild

import (
	"context"
	"sync"

	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/discover"
	"github.com/zhenhuasu/mgame/game/client"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("game.guildclient")

// Forwarder 下行投递回调（game handler 实现：GuildS2C→客户端、GuildNotify→在线角色）
type Forwarder interface {
	ForwardGuildS2C(uid int64, msgID uint32, payload []byte)
	NotifyGuild(roleID int64, msgID uint32, payload []byte)
	GuildMembershipChanged(roleID, oldGuildID, newGuildID int64, event, remaining int32)
}

// Pool game→guild 连接池：公共连接管理来自 client.Pool，
// 本包只负责 guild 握手与业务消息。
type Pool struct {
	*client.Pool

	mu  sync.RWMutex
	fwd Forwarder
}

// New 创建连接池
func New(gameID, serverID, secret string, dis discover.Discovery) *Pool {
	return &Pool{
		Pool: client.NewPool(client.Options{
			Service:         "guild",
			Logger:          log,
			Discovery:       dis,
			MarkUpOnConnect: true,
			OnConnected: func(ses cellnet.Session, addr string) {
				ses.Send(signRegisterGame(secret, gameID, serverID))
			},
		}),
	}
}

// Start 注册 guild 协议并订阅 guild 实例发现
func (g *Pool) Start(ctx context.Context) {
	g.Pool.Start(ctx, func() { registerHandlers(g) })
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

// Send 选择就绪连接发送 Transmit；无可用连接返回 false（game 回 guild unavailable）
func (g *Pool) Send(t *pb.Transmit) bool {
	return g.Pool.Send(t)
}
