// Package handler 邮件服务消息处理：发送方握手、收件箱查询、附件领取与全服发送。
package handler

import (
	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/mail/service"

	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("mail.handler")

// Handler 邮件消息处理单元（事件单队列串行）
type Handler struct {
	mgr      *service.MailManager
	secret   string // 内网共享密钥，空 = 不校验
	serverID string

	authed   map[int64]bool
	sessions map[int64]cellnet.Session
}

// New 创建处理单元
func New(mgr *service.MailManager, mailSecret, serverID string) *Handler {
	return &Handler{
		mgr: mgr, secret: mailSecret, serverID: serverID,
		authed:   make(map[int64]bool),
		sessions: make(map[int64]cellnet.Session),
	}
}

// Register 注册全部对内处理函数，须在事件循环起动前调用
func (h *Handler) Register() {
	net.Register("SessionAccepted", h.onAccepted)
	net.Register("SessionClosed", h.onClosed)
	net.Register(&pb.RegisterMail{}, h.onRegisterMail)
	net.Register(&pb.MailSendReq{}, h.onSend)
	net.Register(&pb.MailClaimAttachmentReq{}, h.onClaimAttachment)
	net.Register(&pb.MailUnclaimReq{}, h.onUnclaim)
	h.registerAuthed(&pb.MailListReq{}, h.onList)
	h.registerAuthed(&pb.MailDetailReq{}, h.onDetail)
	h.registerAuthed(&pb.MailReadReq{}, h.onRead)
}

func (h *Handler) registerAuthed(msg interface{}, fn func(cellnet.Event, svcproc.TransmitContext)) {
	net.Register(msg, func(ev cellnet.Event) {
		rc, ok := svcproc.ContextOf(ev)
		if !ok {
			log.Warnf("drop %T: missing transmit context session=%d", ev.Message(), ev.Session().ID())
			return
		}
		if !h.authed[ev.Session().ID()] {
			log.Warnf("drop %T from unauthenticated session=%d uid=%d", ev.Message(), ev.Session().ID(), rc.UID)
			return
		}
		fn(ev, rc)
	})
}

func (h *Handler) reply(ses cellnet.Session, uid int64, msg interface{}) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		log.Errorf("encode mail reply uid=%d %T: %v", uid, msg, err)
		return
	}
	ses.Send(&pb.MailS2C{Uid: uid, MsgId: uint32(meta.ID), Payload: data})
}
