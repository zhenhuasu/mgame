package game

import (
	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/net"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("gate.backend.game")

// registerPoolHandlers 注册对内（game 连接侧）处理函数，须在起循环前调用
func registerPoolHandlers(g *Pool) {
	net.Register("SessionConnected", g.onConnected)
	net.Register("SessionClosed", g.onClosed)
	net.Register(&pb.RegisterAck{}, g.onRegisterAck)
	net.Register(&pb.PlayerLoginAck{}, g.onPlayerLoginAck)
	net.Register(&pb.ForwardS2C{}, g.onForwardS2C)
}

// onConnected game 连接建立/重连。peer 名即 game 地址。
func (g *Pool) onConnected(ev cellnet.Event) {
	addr := ev.Session().Peer().(cellnet.PeerProperty).Name()
	if !g.owns(addr) {
		return
	}
	// 连接刚建立时还不能发送业务消息，等 RegisterAck code=0 后再标记可用。
	g.setUp(addr, false)
	log.Infof("game connected addr=%s", addr)
	ev.Session().Send(signRegisterGate(g.gateID, g.serverID))
	// 断线重连后 game 状态已丢，补发路由中玩家的在线状态。
	// 与 RegisterGate 走同一发送队列，game 按序处理。
	for _, r := range g.routesOn(addr) {
		ev.Session().Send(&pb.PlayerOnline{Uid: r.UID, Account: r.Account})
		log.Infof("re-register player uid=%d addr=%s", r.UID, addr)
	}
}

// onClosed game 连接断开。SessionClosed 为全局 key（ws 客户端断开也命中），
// 按 peer 类型分流，只处理 game Connector。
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
	log.Warnf("game disconnected addr=%s reason=%v", addr, msg.Reason)
}

// onRegisterAck game 确认注册
func (g *Pool) onRegisterAck(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterAck)
	addr := ev.Session().Peer().(cellnet.PeerProperty).Name()
	if !g.owns(addr) {
		return
	}
	if msg.Code != 0 {
		g.setUp(addr, false)
		log.Warnf("game register rejected addr=%s code=%d", addr, msg.Code)
		return
	}
	g.setUp(addr, true)
	log.Infof("game registered addr=%s", addr)
}

// onPlayerLoginAck game 回登录结果 → 投递 LoginAck（含角色列表）给客户端。
// 先按 login_id 取回 pending，再校验 uid/session 仍是当前登录，丢弃旧回包。
func (g *Pool) onPlayerLoginAck(ev cellnet.Event) {
	msg := ev.Message().(*pb.PlayerLoginAck)
	p, ok := g.hub.TakeLoginAttempt(msg.LoginId)
	if !ok {
		loginAcks.WithLabelValues("stale").Inc()
		log.Warnf("login ack drop uid=%d login_id=%d: stale", msg.Uid, msg.LoginId)
		return
	}

	unlock := g.hub.LockUID(p.UID)
	defer unlock()

	if msg.Uid != p.UID {
		loginAcks.WithLabelValues("stale").Inc()
		log.Warnf("login ack drop uid=%d login_id=%d: uid mismatch pending=%d", msg.Uid, msg.LoginId, p.UID)
		return
	}
	if cur, ok := g.hub.SessionIDByUID(p.UID); !ok || cur != p.SessionID {
		loginAcks.WithLabelValues("stale").Inc()
		log.Warnf("login ack drop uid=%d login_id=%d: session changed", msg.Uid, msg.LoginId)
		return
	}
	ses := g.hub.SessionByUID(p.UID)
	if ses == nil || ses.ID() != p.SessionID {
		loginAcks.WithLabelValues("offline").Inc()
		log.Warnf("login ack drop uid=%d login_id=%d: client offline", msg.Uid, msg.LoginId)
		return
	}

	if msg.Code != 0 {
		loginAcks.WithLabelValues("failed").Inc()
		// 登录失败：回滚路由与登录态，避免半开
		if addr, ok := g.Unassign(p.UID); ok {
			g.SendTo(addr, &pb.PlayerOffline{Uid: p.UID, Reason: 1})
		}
		g.hub.RemoveBySession(p.SessionID)
	} else {
		loginAcks.WithLabelValues("ok").Inc()
	}
	log.Infof("login ack uid=%d login_id=%d code=%d reason=%q roles=%d",
		p.UID, p.LoginID, msg.Code, msg.Reason, len(msg.Roles))
	ses.Send(&pb.LoginAck{Code: msg.Code, Reason: msg.Reason, Uid: p.UID, Roles: msg.Roles})
}

// onForwardS2C game → 客户端业务回包，按 uid 投递
func (g *Pool) onForwardS2C(ev cellnet.Event) {
	msg := ev.Message().(*pb.ForwardS2C)
	ses := g.hub.SessionByUID(msg.Uid)
	if ses == nil {
		log.Warnf("forward s2c drop uid=%d: client offline", msg.Uid)
		return
	}
	ses.Send(&cellnet.RawPacket{MsgID: int(msg.MsgId), MsgData: msg.Payload})
}
