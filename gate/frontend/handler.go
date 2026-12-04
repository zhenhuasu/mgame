package frontend

import (
	stdnet "net"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"

	"github.com/zhenhuasu/mgame/config"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/gate/session"

	pb "github.com/zhenhuasu/mgame/proto"
)

const loginTimeout = 5 * time.Second

// GameRouter 前端所需的后端路由能力（由 backend/game.Pool 实现）。
// frontend 只依赖此接口，不 import backend/game，避免循环依赖。
type GameRouter interface {
	// Assign 轮询分配 game 实例，返回 (新地址, 旧地址, 是否成功)
	Assign(uid int64, account string) (string, string, bool)
	// Unassign 移除路由，返回原地址
	Unassign(uid int64) (string, bool)
	// SendTo 向指定 game 地址发消息
	SendTo(addr string, msg interface{}) bool
	// SendToUID 向 uid 当前路由的 game 发消息（查路由与发送原子化）
	SendToUID(uid int64, msg interface{}) bool
}

type RankQuerier interface {
	Query(req *pb.RankListReq, timeout time.Duration, cb func(*pb.RankListAck, error)) bool
}

// Server 客户端侧处理单元：持有登录态与后端路由，handler 均为其方法，
// 由 net.Register 绑定到统一 dispatch。
type Server struct {
	cfg   *config.Gate
	mgr   *session.Manager
	games GameRouter
	rank  RankQuerier
}

// New 创建客户端侧处理单元
func New(cfg *config.Gate, mgr *session.Manager, games GameRouter, rank RankQuerier) *Server {
	return &Server{cfg: cfg, mgr: mgr, games: games, rank: rank}
}

// registerHandlers 注册 ws 侧处理函数（含 SessionClosed 分流，须在起循环前调用）
func (s *Server) registerHandlers() {
	net.Register("SessionAccepted", s.onAccepted)
	net.Register("SessionClosed", s.onClosed)
	net.Register(&pb.PingReq{}, s.onPing)
	net.Register(&pb.LoginReq{}, s.onLogin)
	net.Register(&pb.LogoutReq{}, s.onLogout)
	net.Register(&pb.RankListReq{}, s.onRankList)
	// 联调后门仅在 dev 模式注册；生产（jwt）不暴露客户端广播入口
	if debugHandlers {
		net.Register(&pb.BroadcastReq{}, s.onBroadcast)
	}
	// 未显式注册的业务消息 → 经所属 game 转发
	net.RegisterDefault(s.forwardC2S)
}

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

// onPing 心跳回包
func (s *Server) onPing(ev cellnet.Event) {
	msg := ev.Message().(*pb.PingReq)
	ses := ev.Session()
	log.Debugf("recv PingReq id=%d ts=%d", ses.ID(), msg.Timestamp)
	ses.Send(&pb.PingAck{
		Timestamp: msg.Timestamp,
		SessionId: ses.ID(),
	})
}

// onLogin 登录
func (s *Server) onLogin(ev cellnet.Event) {
	s.handleLogin(ev, ev.Message().(*pb.LoginReq))
}

// onLogout 退出登录
func (s *Server) onLogout(ev cellnet.Event) {
	s.handleLogout(ev)
}

// onBroadcast 联调用：客户端触发广播
func (s *Server) onBroadcast(ev cellnet.Event) {
	s.handleBroadcast(ev, ev.Message().(*pb.BroadcastReq))
}

func (s *Server) onRankList(ev cellnet.Event) {
	ses := ev.Session()
	req := ev.Message().(*pb.RankListReq)
	if _, ok := s.requireLogin(ev); !ok {
		gateRankQueries.WithLabelValues("not_logged_in").Inc()
		ses.Send(&pb.RankListAck{Code: 1, Reason: "not logged in"})
		return
	}
	if s.rank == nil {
		gateRankQueries.WithLabelValues("unavailable").Inc()
		ses.Send(&pb.RankListAck{Code: 1, Reason: "rank unavailable"})
		return
	}
	sid := ses.ID()
	ok := s.rank.Query(req, 2*time.Second, func(ack *pb.RankListAck, err error) {
		if _, ok := s.mgr.UIDBySession(sid); !ok {
			return
		}
		if err != nil {
			gateRankQueries.WithLabelValues("error").Inc()
			ses.Send(&pb.RankListAck{Code: 1, Reason: "rank unavailable"})
			return
		}
		gateRankQueries.WithLabelValues("ok").Inc()
		ses.Send(ack)
	})
	if !ok {
		gateRankQueries.WithLabelValues("unavailable").Inc()
		ses.Send(&pb.RankListAck{Code: 1, Reason: "rank unavailable"})
	}
}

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

func (s *Server) handleLogout(ev cellnet.Event) {
	ses := ev.Session()
	sid := ses.ID()

	uid, ok := s.mgr.UIDBySession(sid)
	if !ok {
		ses.Send(&pb.LogoutAck{Code: 1, Reason: "not logged in"})
		return
	}
	unlock := s.mgr.LockUID(uid)
	defer unlock()

	if cur, ok := s.mgr.UIDBySession(sid); !ok || cur != uid {
		ses.Send(&pb.LogoutAck{Code: 1, Reason: "not logged in"})
		return
	}

	info := s.mgr.Logout(ses)
	if info == nil {
		ses.Send(&pb.LogoutAck{Code: 1, Reason: "not logged in"})
		return
	}

	if addr, ok := s.games.Unassign(info.UID); ok {
		s.games.SendTo(addr, &pb.PlayerOffline{Uid: info.UID, Reason: 0})
	}

	log.Infof("logout session=%d uid=%d online=%d", sid, info.UID, s.mgr.OnlineCount())
	ses.Send(&pb.LogoutAck{Code: 0})
}

// forwardC2S 未被 gate 处理的业务消息 → 编码后经所属 game 转发（net 默认处理）
func (s *Server) forwardC2S(ev cellnet.Event) {
	if ev.Session().Peer().TypeName() != "gorillaws.Acceptor" {
		return
	}
	ses := ev.Session()
	msg := ev.Message()

	uid, ok := s.requireLogin(ev)
	if !ok {
		gateForwards.WithLabelValues("not_logged_in").Inc()
		log.Debugf("drop unlogged/expired msg %T session=%d", msg, ses.ID())
		return
	}
	fwd, err := EncodeTransmit(uid, msg)
	if err != nil {
		gateForwards.WithLabelValues("encode_error").Inc()
		log.Errorf("encode forward uid=%d msg=%T: %v", uid, msg, err)
		return
	}
	if !s.games.SendToUID(uid, fwd) {
		gateForwards.WithLabelValues("unavailable").Inc()
		log.Warnf("game unavailable uid=%d msg=%T", uid, msg)
		return
	}
	gateForwards.WithLabelValues("ok").Inc()
}

// handleBroadcast 联调用：客户端触发广播。
// TODO 上线前移除或加权限校验。
func (s *Server) handleBroadcast(ev cellnet.Event, req *pb.BroadcastReq) {
	ses := ev.Session()

	if _, ok := s.requireLogin(ev); !ok {
		ses.Send(&pb.BroadcastAck{Count: 0})
		return
	}

	scope := "uids"
	if len(req.Uids) == 0 {
		scope = "all"
	}
	gateBroadcasts.WithLabelValues(scope).Inc()
	count := s.mgr.BroadcastToUids(req.Uids, &pb.NotifyNtf{Content: req.Content})
	log.Infof("broadcast from session=%d uids=%v count=%d content=%q", ses.ID(), req.Uids, count, req.Content)
	ses.Send(&pb.BroadcastAck{Count: int32(count)})
}

// EncodeTransmit 将业务消息编码为通用 Transmit 信封
func EncodeTransmit(uid int64, msg interface{}) (*pb.Transmit, error) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		return nil, err
	}
	return &pb.Transmit{Uid: uid, MsgId: uint32(meta.ID), Payload: data}, nil
}
