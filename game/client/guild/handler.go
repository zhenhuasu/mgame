package guild

import (
	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/game/client"

	pb "github.com/zhenhuasu/mgame/proto"
)

// registerHandlers 注册 guild 协议处理函数，须在起循环前调用
func registerHandlers(g *Pool) {
	net.Register(&pb.RegisterAck{}, g.onRegisterAck)
	net.Register(&pb.GuildS2C{}, g.onGuildS2C)
	net.Register(&pb.GuildNotify{}, g.onGuildNotify)
	net.Register(&pb.GuildMembershipNotify{}, g.onGuildMembership)
}

// onRegisterAck guild 确认注册（连接建立时已标记可发送）
func (g *Pool) onRegisterAck(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterAck)
	addr := client.PeerAddr(ev)
	if msg.Code != 0 {
		log.Warnf("guild register rejected addr=%s code=%d", addr, msg.Code)
		return
	}
	log.Infof("guild registered addr=%s", addr)
}

// onGuildS2C guild 回包 → 客户端（经 gate 的 ForwardS2C）
func (g *Pool) onGuildS2C(ev cellnet.Event) {
	msg := ev.Message().(*pb.GuildS2C)
	fwd := g.forwarder()
	if fwd == nil {
		log.Warnf("guild s2c drop uid=%d msgid=%d: no forwarder", msg.Uid, msg.MsgId)
		return
	}
	fwd.ForwardGuildS2C(msg.Uid, msg.MsgId, msg.Payload)
}

// onGuildNotify guild 推送 → 命中在线角色后转发
func (g *Pool) onGuildNotify(ev cellnet.Event) {
	msg := ev.Message().(*pb.GuildNotify)
	fwd := g.forwarder()
	if fwd == nil {
		return
	}
	fwd.NotifyGuild(msg.RoleId, msg.MsgId, msg.Payload)
}

// onGuildMembership guild 成员变化 → 持久化角色 guild_id 并同步 chat 房间
func (g *Pool) onGuildMembership(ev cellnet.Event) {
	msg := ev.Message().(*pb.GuildMembershipNotify)
	fwd := g.forwarder()
	if fwd == nil {
		return
	}
	fwd.GuildMembershipChanged(msg.RoleId, msg.OldGuildId, msg.NewGuildId, msg.Event, msg.Remaining)
}
