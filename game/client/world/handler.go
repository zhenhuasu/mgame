package world

import (
	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/game/client"

	pb "github.com/zhenhuasu/mgame/proto"
)

// registerHandlers 注册 world 协议处理函数，须在起循环前调用。
func registerHandlers(g *Pool) {
	net.Register(&pb.RegisterWorldAck{}, g.onRegisterAck)
	net.Register(&pb.WorldS2C{}, g.onWorldS2C)
	net.Register(&pb.WorldPush{}, g.onWorldPush)
	net.Register(&pb.WorldEvent{}, g.onWorldEvent)
}

// onRegisterAck world 确认握手后启用发送，并补同步在线角色主城。
func (g *Pool) onRegisterAck(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterWorldAck)
	addr := client.PeerAddr(ev)
	if msg.Code != 0 {
		log.Warnf("world register rejected addr=%s code=%d", addr, msg.Code)
		return
	}
	g.SetAuthed(addr, true)
	log.Infof("world registered addr=%s", addr)
	if fn := g.resyncFn(); fn != nil {
		fn()
	}
}

// onWorldS2C world 回包 → 客户端（经 gate 的 ForwardS2C）。
func (g *Pool) onWorldS2C(ev cellnet.Event) {
	msg := ev.Message().(*pb.WorldS2C)
	fwd := g.forwarder()
	if fwd == nil {
		log.Warnf("world s2c drop uid=%d msgid=%d: no forwarder", msg.Uid, msg.MsgId)
		return
	}
	fwd.ForwardWorldS2C(msg.Uid, msg.MsgId, msg.Payload)
}

// onWorldPush world 推送 → game 按 role_ids 或全量在线下发。
func (g *Pool) onWorldPush(ev cellnet.Event) {
	msg := ev.Message().(*pb.WorldPush)
	fwd := g.forwarder()
	if fwd == nil {
		return
	}
	fwd.PushWorld(msg.RoleIds, msg.MsgId, msg.Payload)
}

// onWorldEvent 可靠结算事件 → game 业务结算后回 ACK。
func (g *Pool) onWorldEvent(ev cellnet.Event) {
	msg := ev.Message().(*pb.WorldEvent)
	code := int32(1)
	if fwd := g.forwarder(); fwd != nil {
		code = fwd.ApplyWorldEvent(msg)
	}
	g.Pool.Send(&pb.WorldEventAck{EventId: msg.EventId, Code: code})
}
