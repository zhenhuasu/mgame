package frontend

import (
	"time"

	"github.com/davyxu/cellnet"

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
