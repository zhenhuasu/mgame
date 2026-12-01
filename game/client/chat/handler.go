package chat

import (
	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/game/client"

	pb "github.com/zhenhuasu/mgame/proto"
)

// registerHandlers 注册 chat 协议处理函数，须在起循环前调用
func registerHandlers(g *Pool) {
	net.Register(&pb.RegisterChatAck{}, g.onRegisterAck)
	net.Register(&pb.ChatS2C{}, g.onChatS2C)
	net.Register(&pb.ChatPush{}, g.onChatPush)
}

// onRegisterAck chat 确认注册后启用发送并补同步在线角色公会房间
func (g *Pool) onRegisterAck(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterChatAck)
	addr := client.PeerAddr(ev)
	if msg.Code != 0 {
		log.Warnf("chat register rejected addr=%s code=%d", addr, msg.Code)
		return
	}
	g.SetAuthed(addr, true)
	log.Infof("chat registered addr=%s", addr)
	if fn := g.resyncFn(); fn != nil {
		fn()
	}
}

// onChatS2C chat 回包 → 客户端（经 gate 的 ForwardS2C）
func (g *Pool) onChatS2C(ev cellnet.Event) {
	msg := ev.Message().(*pb.ChatS2C)
	fwd := g.forwarder()
	if fwd == nil {
		log.Warnf("chat s2c drop uid=%d msgid=%d: no forwarder", msg.Uid, msg.MsgId)
		return
	}
	fwd.ForwardChatS2C(msg.Uid, msg.MsgId, msg.Payload)
}

// onChatPush chat 推送 → game 按目标下发
func (g *Pool) onChatPush(ev cellnet.Event) {
	msg := ev.Message().(*pb.ChatPush)
	fwd := g.forwarder()
	if fwd == nil {
		return
	}
	fwd.PushChat(msg.All, msg.RoleIds, msg.ExcludeRoleId, msg.Message)
}
