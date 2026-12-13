// Package handler game 服务消息处理：gate 握手、玩家生命周期、角色与业务转发。
// 由 network.Listen 在起事件循环前调用 Register 注册。
package handler

import (
	"time"

	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/service"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("game.handler")

// GuildSender game→guild 发送接口（client/guild.Pool 实现；nil = 无公会服务）
type GuildSender interface {
	Send(t *pb.Transmit) bool
}

type RankSender interface {
	UpdateRole(uid int64, role *model.Role) bool
}

// MailSender game→mail 发送/领取接口（client/mail.Pool 实现；nil = 无邮件服务）
type MailSender interface {
	SendMail(t *pb.Transmit) bool
	Send(req *pb.MailSendReq, timeout time.Duration, cb func(*pb.MailSendAck, error)) bool
	Claim(roleID, mailID int64, timeout time.Duration, cb func(*pb.MailClaimAttachmentAck, error)) bool
	Unclaim(roleID, mailID int64, token string, timeout time.Duration, cb func(*pb.MailUnclaimAck, error)) bool
}

// PaySender game→pay 发送接口（client/pay.Pool 实现；nil = 无支付服务）
type PaySender interface {
	Send(t *pb.Transmit) bool
}

type BackendDeps struct {
	Guild    GuildBackend
	Rank     RankBackend
	Chat     ChatBackend
	Mail     MailBackend
	Activity ActivityBackend
	Pay      PayBackend
	World    WorldBackend
}

type Deps struct {
	Manager    *service.UserManager
	GateSecret string
	ServerID   string
	Backends   BackendDeps
}

// Handler 消息处理单元：持有用户管理器与握手表（事件在单队列内串行，无需加锁）
type Handler struct {
	mgr      *service.UserManager
	secret   string
	serverID string
	guild    GuildBackend
	rank     RankBackend
	chat     ChatBackend
	mail     MailBackend
	activity ActivityBackend
	pay      PayBackend
	world    WorldBackend

	authed map[int64]bool
}

// New 创建处理单元
func New(deps Deps) *Handler {
	return &Handler{
		mgr:      deps.Manager,
		secret:   deps.GateSecret,
		serverID: deps.ServerID,
		guild:    deps.Backends.Guild,
		rank:     deps.Backends.Rank,
		chat:     deps.Backends.Chat,
		mail:     deps.Backends.Mail,
		activity: deps.Backends.Activity,
		pay:      deps.Backends.Pay,
		world:    deps.Backends.World,
		authed:   make(map[int64]bool),
	}
}

// Register 注册全部对内处理函数，须在事件循环起动前调用
func (h *Handler) Register() {
	net.Register("SessionAccepted", h.onAccepted)
	net.Register("SessionClosed", h.onClosed)
	net.Register(&pb.RegisterGate{}, h.onRegisterGate)
	registerPlayerHandlers(h)
	registerForwardHandlers(h)
}

func (h *Handler) isAuthed(ses cellnet.Session) bool {
	return h.authed[ses.ID()]
}

// registerAuthed 注册客户端最终协议处理函数：队列内校验握手与 Transmit 上下文
func (h *Handler) registerAuthed(msg interface{}, fn func(cellnet.Event, svcproc.TransmitContext)) {
	net.Register(msg, func(ev cellnet.Event) {
		rc, ok := svcproc.ContextOf(ev)
		if !ok {
			log.Warnf("drop %T: missing transmit context session=%d", ev.Message(), ev.Session().ID())
			return
		}
		if !h.isAuthed(ev.Session()) {
			log.Warnf("drop %T from unauthenticated session=%d uid=%d", ev.Message(), ev.Session().ID(), rc.UID)
			return
		}
		fn(ev, rc)
	})
}

func (h *Handler) RoleProgressChanged(uid int64, role *model.Role, levelUps int) {
	if h.rank == nil {
		return
	}
	if !h.rank.UpdateRole(uid, role) {
		log.Warnf("rank unavailable uid=%d role=%d level_ups=%d", uid, role.ID, levelUps)
	}
}

func (h *Handler) NotifyRankChange(roleID int64, board pb.RankBoard, oldRank, newRank int32, score int64) {
	log.Infof("rank changed role=%d board=%d old=%d new=%d score=%d", roleID, board, oldRank, newRank, score)
}
