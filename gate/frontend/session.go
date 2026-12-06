package frontend

import (
	stdnet "net"

	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

// onAccepted 客户端连接建立
func (s *Server) onAccepted(ev cellnet.Event) {
	log.Infof("session accepted id=%d", ev.Session().ID())
}

// onClosed 客户端断开。SessionClosed 为全局 key（game 连接断开也命中），
// 按 peer 类型分流，只处理 ws 客户端会话。
func (s *Server) onClosed(ev cellnet.Event) {
	if ev.Session().Peer().TypeName() != "gorillaws.Acceptor" {
		return
	}
	msg := ev.Message().(*cellnet.SessionClosed)
	sid := ev.Session().ID()

	if uid, ok := s.mgr.UIDBySession(sid); ok {
		unlock := s.mgr.LockUID(uid)
		defer unlock()

		// 顶号后旧会话的 SessionClosed 可能晚到，重新确认仍是该 uid 的当前会话。
		if cur, still := s.mgr.UIDBySession(sid); still && cur == uid {
			if addr, ok := s.games.Unassign(uid); ok {
				s.games.SendTo(addr, &pb.PlayerOffline{Uid: uid, Reason: 1})
			}
			s.mgr.RemoveBySession(sid)
		}
	} else {
		s.mgr.CancelLoginAttemptsBySession(sid)
	}
	log.Infof("session closed id=%d reason=%v", sid, msg.Reason)
}

// clientIP 从会话底层连接取客户端出口 IP（取不到返回空）
func clientIP(ses cellnet.Session) string {
	c, ok := ses.Raw().(interface{ RemoteAddr() stdnet.Addr })
	if !ok || c.RemoteAddr() == nil {
		return ""
	}
	addr := c.RemoteAddr().String()
	if host, _, err := stdnet.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}

// requireLogin 校验会话已登录且未过期；过期则踢下线。通过时刷新活跃时间。
func (s *Server) requireLogin(ev cellnet.Event) (int64, bool) {
	ses := ev.Session()
	sid := ses.ID()
	uid, ok := s.mgr.UIDBySession(sid)
	if !ok {
		return 0, false
	}
	if s.mgr.Expired(sid) {
		unlock := s.mgr.LockUID(uid)
		defer unlock()

		// 加锁后重新确认，避免误踢刚完成顶号的新会话。
		cur, ok := s.mgr.UIDBySession(sid)
		if !ok || cur != uid {
			return 0, false
		}
		if !s.mgr.Expired(sid) {
			s.mgr.Touch(sid)
			return uid, true
		}

		log.Infof("session expired id=%d uid=%d", sid, uid)
		if addr, ok := s.games.Unassign(uid); ok {
			s.games.SendTo(addr, &pb.PlayerOffline{Uid: uid, Reason: 1})
		}
		s.mgr.RemoveBySession(sid)
		ses.Send(&pb.KickNtf{Reason: "session expired"})
		ses.Close()
		return 0, false
	}
	s.mgr.Touch(sid)
	return uid, true
}
