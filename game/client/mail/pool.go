// Package mail game→mail 内网：连接池、HMAC 握手、邮件回包/推送与附件领取 RPC。
package mail

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/discover"
	"github.com/zhenhuasu/mgame/game/client"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("game.mailclient")

// Forwarder 下行投递回调（game handler 实现）
type Forwarder interface {
	ForwardMailS2C(uid int64, msgID uint32, payload []byte)
	PushMail(roleIDs []int64, mail *pb.MailInfo)
}

// Pool game→mail 连接池：公共连接管理来自 client.Pool，
// 仅向已握手的 mail 连接发送。
type Pool struct {
	*client.Pool

	mu  sync.RWMutex
	fwd Forwarder
}

// New 创建连接池
func New(gameID, serverID, secret string, dis discover.Discovery) *Pool {
	return &Pool{
		Pool: client.NewPool(client.Options{
			Service:         "mail",
			Logger:          log,
			Discovery:       dis,
			MarkUpOnConnect: true,
			RequireAuth:     true,
			OnConnected: func(ses cellnet.Session, addr string) {
				ses.Send(signRegisterMail(secret, gameID, serverID))
			},
		}),
	}
}

// Start 注册 mail 协议并订阅 mail 实例发现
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

// SendMail 选择就绪连接发送列表/详情/已读请求；无可用连接返回 false
func (g *Pool) SendMail(t *pb.Transmit) bool {
	return g.Pool.Send(t)
}

// Send 通过 RPC 发送内部邮件请求（如支付离线补发），等待邮件服确认。
func (g *Pool) Send(req *pb.MailSendReq, timeout time.Duration, cb func(*pb.MailSendAck, error)) bool {
	return g.Pool.Call(req, timeout, func(raw interface{}) {
		if err, ok := raw.(error); ok {
			cb(nil, err)
			return
		}
		ack, ok := raw.(*pb.MailSendAck)
		if !ok {
			cb(nil, fmt.Errorf("unexpected mail send ack %T", raw))
			return
		}
		cb(ack, nil)
	})
}

// Claim 调邮件服原子领取附件
func (g *Pool) Claim(roleID, mailID int64, timeout time.Duration, cb func(*pb.MailClaimAttachmentAck, error)) bool {
	req := &pb.MailClaimAttachmentReq{RoleId: roleID, MailId: mailID}
	return g.Pool.Call(req, timeout, func(raw interface{}) {
		if err, ok := raw.(error); ok {
			cb(nil, err)
			return
		}
		ack, ok := raw.(*pb.MailClaimAttachmentAck)
		if !ok {
			cb(nil, fmt.Errorf("unexpected mail claim ack %T", raw))
			return
		}
		cb(ack, nil)
	})
}

// Unclaim 附件发放失败补偿
func (g *Pool) Unclaim(roleID, mailID int64, token string, timeout time.Duration, cb func(*pb.MailUnclaimAck, error)) bool {
	req := &pb.MailUnclaimReq{RoleId: roleID, MailId: mailID, ClaimToken: token}
	return g.Pool.Call(req, timeout, func(raw interface{}) {
		if err, ok := raw.(error); ok {
			cb(nil, err)
			return
		}
		ack, ok := raw.(*pb.MailUnclaimAck)
		if !ok {
			cb(nil, fmt.Errorf("unexpected mail unclaim ack %T", raw))
			return
		}
		cb(ack, nil)
	})
}
