package mail

import (
	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/game/client"

	pb "github.com/zhenhuasu/mgame/proto"
)

// registerHandlers 注册 mail 协议处理函数，须在起循环前调用
func registerHandlers(g *Pool) {
	net.Register(&pb.RegisterMailAck{}, g.onRegisterAck)
	net.Register(&pb.MailS2C{}, g.onMailS2C)
	net.Register(&pb.MailPush{}, g.onMailPush)
}

// onRegisterAck mail 确认注册后启用发送
func (g *Pool) onRegisterAck(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterMailAck)
	addr := client.PeerAddr(ev)
	if msg.Code != 0 {
		log.Warnf("mail register rejected addr=%s code=%d", addr, msg.Code)
		return
	}
	g.SetAuthed(addr, true)
	log.Infof("mail registered addr=%s", addr)
}

// onMailS2C mail 回包 → 客户端（经 gate 的 ForwardS2C）
func (g *Pool) onMailS2C(ev cellnet.Event) {
	msg := ev.Message().(*pb.MailS2C)
	fwd := g.forwarder()
	if fwd == nil {
		log.Warnf("mail s2c drop uid=%d msgid=%d: no forwarder", msg.Uid, msg.MsgId)
		return
	}
	fwd.ForwardMailS2C(msg.Uid, msg.MsgId, msg.Payload)
}

// onMailPush 新邮件推送 → game 按在线角色下发
func (g *Pool) onMailPush(ev cellnet.Event) {
	msg := ev.Message().(*pb.MailPush)
	fwd := g.forwarder()
	if fwd == nil {
		return
	}
	fwd.PushMail(msg.RoleIds, msg.Mail)
}
