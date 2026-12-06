package frontend

import (
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/gate/session"

	pb "github.com/zhenhuasu/mgame/proto"
)

func (s *Server) handleLogin(ev cellnet.Event, req *pb.LoginReq) {
	ses := ev.Session()

	// uid/account 以校验结果为准，不信任客户端自报的 uid
	uid, account, err := VerifyToken(req.Account, req.Uid, req.Token)
	if err != nil {
		gateLogins.WithLabelValues("rejected").Inc()
		log.Infof("login rejected session=%d account=%s uid=%d: %v", ses.ID(), req.Account, req.Uid, err)
		ses.Send(&pb.LoginAck{Code: 1, Reason: err.Error()})
		return
	}

	// 同一 uid 的登录/退出/断线/回包串行化，避免顶号与旧回包交错。
	unlock := s.mgr.LockUID(uid)
	defer unlock()

	old := s.mgr.Login(ses, &session.LoginInfo{
		Account: account,
		UID:     uid,
	})

	// 顶号：先通知旧连接再关闭（Send 走发送队列，KickNtf 会先于 Close 冲刷）
	if old != nil {
		log.Infof("duplicate login uid=%d, kick old session=%d", uid, old.ID())
		old.Send(&pb.KickNtf{Reason: "duplicate login"})
		old.Close()
	}

	// 分配 game 实例；顶号迁移到不同实例时先向旧实例下线
	addr, prev, ok := s.games.Assign(uid, account)
	if !ok {
		gateLogins.WithLabelValues("no_game").Inc()
		log.Warnf("no game available uid=%d", uid)
		s.mgr.RemoveBySession(ses.ID())
		ses.Send(&pb.LoginAck{Code: 1, Reason: "no game available"})
		return
	}
	if prev != "" && prev != addr {
		s.games.SendTo(prev, &pb.PlayerOffline{Uid: uid, Reason: 2})
	}

	sid := ses.ID()
	loginID := s.mgr.NewLoginAttempt(uid, sid)

	// 登录握手：由 game 加载用户并回 PlayerLoginAck，成功后经 backend 回 LoginAck（含角色）
	if !s.games.SendTo(addr, &pb.PlayerLogin{
		Uid:     uid,
		Account: account,
		Ip:      clientIP(ses),
		Version: req.Version,
		LoginId: loginID,
	}) {
		gateLogins.WithLabelValues("game_unavailable").Inc()
		log.Warnf("send PlayerLogin failed uid=%d addr=%s", uid, addr)
		s.mgr.CancelLoginAttemptsByUID(uid)
		s.games.Unassign(uid)
		s.mgr.RemoveBySession(sid)
		ses.Send(&pb.LoginAck{Code: 1, Reason: "game unavailable"})
		return
	}
	time.AfterFunc(loginTimeout, func() {
		s.failLoginTimeout(uid, sid, loginID)
	})

	gateLogins.WithLabelValues("accepted").Inc()
	log.Infof("login accepted session=%d account=%s uid=%d addr=%s version=%q online=%d",
		sid, account, uid, addr, req.Version, s.mgr.OnlineCount())
}

// failLoginTimeout game 未在时限内回包时回滚登录态，避免会话永久等待。
func (s *Server) failLoginTimeout(uid, sid, loginID int64) {
	unlock := s.mgr.LockUID(uid)
	defer unlock()

	p, ok := s.mgr.TakeLoginAttempt(loginID)
	if !ok || p.UID != uid || p.SessionID != sid {
		return
	}
	if cur, ok := s.mgr.SessionIDByUID(uid); !ok || cur != sid {
		return
	}
	ses := s.mgr.SessionByUID(uid)
	if ses == nil || ses.ID() != sid {
		return
	}

	if addr, ok := s.games.Unassign(uid); ok {
		s.games.SendTo(addr, &pb.PlayerOffline{Uid: uid, Reason: 1})
	}
	s.mgr.RemoveBySession(sid)
	gateLogins.WithLabelValues("timeout").Inc()
	log.Warnf("login timeout session=%d uid=%d", sid, uid)
	ses.Send(&pb.LoginAck{Code: 1, Reason: "login timeout"})
}
