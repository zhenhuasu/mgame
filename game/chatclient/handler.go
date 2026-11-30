package chatclient

import (
	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/net"

	pb "github.com/zhenhuasu/mgame/proto"
)

// registerHandlers 注册 chat 连接侧处理函数，须在起循环前调用
func registerHandlers(g *Pool) {
	net.Register("SessionConnected", g.onConnected)
	net.Register("SessionClosed", g.onClosed)
	net.Register(&pb.RegisterChatAck{}, g.onRegisterAck)
	net.Register(&pb.ChatS2C{}, g.onChatS2C)
	net.Register(&pb.ChatPush{}, g.onChatPush)
}

// onConnected chat 连接建立/重连。peer 名即 chat 地址。
func (g *Pool) onConnected(ev cellnet.Event) {
	if ev.Session().Peer().TypeName() != "tcp.Connector" {
		return
	}
	addr := ev.Session().Peer().(cellnet.PeerProperty).Name()
	if !g.owns(addr) {
		return
	}
	g.setUp(addr, true)
	log.Infof("chat connected addr=%s", addr)
	ev.Session().Send(signRegisterChat(g.gameID))
}

// onClosed chat 连接断开（只处理 Connector，gate/guild/rank 连接由各自池处理）
func (g *Pool) onClosed(ev cellnet.Event) {
	if ev.Session().Peer().TypeName() != "tcp.Connector" {
		return
	}
	msg := ev.Message().(*cellnet.SessionClosed)
	addr := ev.Session().Peer().(cellnet.PeerProperty).Name()
	if !g.owns(addr) {
		return
	}
	g.setUp(addr, false)
	log.Warnf("chat disconnected addr=%s reason=%v", addr, msg.Reason)
}

// onRegisterAck chat 确认注册后补同步在线角色公会房间
func (g *Pool) onRegisterAck(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterChatAck)
	addr := ev.Session().Peer().(cellnet.PeerProperty).Name()
	if msg.Code != 0 {
		log.Warnf("chat register rejected addr=%s code=%d", addr, msg.Code)
		return
	}
	g.setAuthed(addr, true)
	log.Infof("chat registered addr=%s", addr)
	g.mu.Lock()
	fn := g.resync
	g.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// onChatS2C chat 回包 → 客户端（经 gate 的 ForwardS2C）
func (g *Pool) onChatS2C(ev cellnet.Event) {
	msg := ev.Message().(*pb.ChatS2C)
	g.mu.Lock()
	fwd := g.fwd
	g.mu.Unlock()
	if fwd == nil {
		log.Warnf("chat s2c drop uid=%d msgid=%d: no forwarder", msg.Uid, msg.MsgId)
		return
	}
	fwd.ForwardChatS2C(msg.Uid, msg.MsgId, msg.Payload)
}

// onChatPush chat 推送 → game 按目标下发
func (g *Pool) onChatPush(ev cellnet.Event) {
	msg := ev.Message().(*pb.ChatPush)
	g.mu.Lock()
	fwd := g.fwd
	g.mu.Unlock()
	if fwd == nil {
		return
	}
	fwd.PushChat(msg.All, msg.RoleIds, msg.ExcludeRoleId, msg.Message)
}
