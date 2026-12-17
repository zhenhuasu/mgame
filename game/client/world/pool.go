// Package world game→world 内网：连接池、HMAC 握手、世界回包与推送。
package world

import (
	"context"
	"sync"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/discover"
	"github.com/zhenhuasu/mgame/game/client"
	"github.com/zhenhuasu/mgame/game/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("game.worldclient")

// Forwarder 下行投递回调（game handler 实现）。
type Forwarder interface {
	ForwardWorldS2C(uid int64, msgID uint32, payload []byte)
	PushWorld(roleIDs []int64, msgID uint32, payload []byte)
	ApplyWorldEvent(ev *pb.WorldEvent) int32
}

// Pool game→world 连接池：公共连接管理来自 client.Pool，
// 仅向已完成 RegisterWorld 握手的 world 连接发送。
type Pool struct {
	*client.Pool

	mu     sync.RWMutex
	fwd    Forwarder
	resync func()
}

// New 创建连接池。
func New(gameID, serverID, secret string, dis discover.Discovery) *Pool {
	return &Pool{
		Pool: client.NewPool(client.Options{
			Service:         "world",
			Logger:          log,
			Discovery:       dis,
			MarkUpOnConnect: true,
			RequireAuth:     true,
			OnConnected: func(ses cellnet.Session, addr string) {
				ses.Send(signRegisterWorld(secret, gameID, serverID))
			},
		}),
	}
}

// Start 注册 world 协议并订阅 world 实例发现。
func (g *Pool) Start(ctx context.Context) {
	g.Pool.Start(ctx, func() { registerHandlers(g) })
}

// SetForwarder 注入下行投递回调，须在 Start 之前调用。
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

// SetResync 设置 world 重连后的在线角色主城补同步回调。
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

// Send 发送已封装的 world 请求；无可用连接返回 false。
func (g *Pool) Send(t *pb.Transmit) bool {
	return g.Pool.Send(t)
}

// SyncGuild 通知 world 角色公会归属变化；解散或最后成员离开时由 world 清理公会领地。
func (g *Pool) SyncGuild(roleID, oldGuildID, newGuildID int64, event, remaining int32) bool {
	msg := &pb.WorldGuildSync{RoleId: roleID, OldGuildId: oldGuildID, NewGuildId: newGuildID, Event: event, Remaining: remaining}
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		log.Errorf("encode world guild sync role=%d: %v", roleID, err)
		return false
	}
	return g.Pool.Send(&pb.Transmit{
		RoleId:  roleID,
		MsgId:   uint32(meta.ID),
		Payload: data,
	})
}

// SyncRole 为在线角色发起主城同步，world 首次收到时会分配落点。
// uid 必须随 Transmit 带到 world，回包才能经 gate 找回客户端会话。
func (g *Pool) SyncRole(uid int64, role *model.Role) bool {
	if role == nil {
		return false
	}
	data, meta, err := codec.EncodeMessage(&pb.WorldSyncReq{}, nil)
	if err != nil {
		log.Errorf("encode world sync role=%d: %v", role.ID, err)
		return false
	}
	return g.Pool.Send(&pb.Transmit{
		Uid:       uid,
		RoleId:    role.ID,
		RoleName:  role.Name,
		RoleLevel: role.Level,
		MsgId:     uint32(meta.ID),
		Payload:   data,
	})
}
