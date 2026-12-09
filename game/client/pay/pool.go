// Package pay game→pay 内网连接：握手、客户端回包与在线发货请求。
package pay

import (
	"context"
	"sync"

	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/discover"
	"github.com/zhenhuasu/mgame/game/client"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("game.payclient")

// Forwarder 支付下行回调（game handler 实现）。
type Forwarder interface {
	ForwardPayS2C(uid int64, msgID uint32, payload []byte)
	HandlePayDeliver(req *pb.PayDeliverReq, reply func(online bool, code int32, reason string))
}

type Pool struct {
	*client.Pool

	mu  sync.RWMutex
	fwd Forwarder
}

func New(gameID, serverID, secret string, dis discover.Discovery) *Pool {
	return &Pool{
		Pool: client.NewPool(client.Options{
			Service:         "pay",
			Logger:          log,
			Discovery:       dis,
			MarkUpOnConnect: true,
			RequireAuth:     true,
			OnConnected: func(ses cellnet.Session, addr string) {
				ses.Send(signRegisterPay(secret, gameID, serverID))
			},
		}),
	}
}

func (p *Pool) Start(ctx context.Context) {
	p.Pool.Start(ctx, func() { registerHandlers(p) })
}

func (p *Pool) SetForwarder(f Forwarder) {
	p.mu.Lock()
	p.fwd = f
	p.mu.Unlock()
}

func (p *Pool) forwarder() Forwarder {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.fwd
}

// Send 发送客户端支付请求（Transmit）。
func (p *Pool) Send(t *pb.Transmit) bool { return p.Pool.Send(t) }
