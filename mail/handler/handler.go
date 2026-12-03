// Package handler 邮件服务消息处理：发送方握手、收件箱查询、附件领取与全服发送。
package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/codec"
	"github.com/davyxu/cellnet/rpc"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/auth"
	"github.com/zhenhuasu/mgame/core/net"
	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/mail/model"
	"github.com/zhenhuasu/mgame/mail/repo"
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

func (h *Handler) onAccepted(ev cellnet.Event) {
	log.Infof("peer connected id=%d", ev.Session().ID())
}

func (h *Handler) onClosed(ev cellnet.Event) {
	msg := ev.Message().(*cellnet.SessionClosed)
	sid := ev.Session().ID()
	delete(h.authed, sid)
	delete(h.sessions, sid)
	log.Infof("peer disconnected id=%d reason=%v", sid, msg.Reason)
}

func (h *Handler) onRegisterMail(ev cellnet.Event) {
	msg := ev.Message().(*pb.RegisterMail)
	ses := ev.Session()
	if err := auth.VerifyPeer(h.secret, msg.ClientId, msg.Ts, msg.Nonce, msg.Hmac, time.Now()); err != nil {
		log.Warnf("register mail rejected id=%q session=%d: %v", msg.ClientId, ses.ID(), err)
		ses.Send(&pb.RegisterMailAck{Code: 1})
		ses.Close()
		return
	}
	if msg.ServerId != h.serverID {
		log.Warnf("register mail rejected id=%q session=%d server=%q want=%q", msg.ClientId, ses.ID(), msg.ServerId, h.serverID)
		ses.Send(&pb.RegisterMailAck{Code: 1})
		ses.Close()
		return
	}
	h.authed[ses.ID()] = true
	h.sessions[ses.ID()] = ses
	log.Infof("register mail id=%q session=%d", msg.ClientId, ses.ID())
	ses.Send(&pb.RegisterMailAck{Code: 0})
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

func (h *Handler) onList(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.MailListReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := h.mgr.List(ctx, rc.RoleID, model.ListInput{
		Offset: int(req.Offset), Limit: int(req.Limit), OnlyUnread: req.OnlyUnread,
	})
	if err != nil {
		mailLists.WithLabelValues(mailResult(err)).Inc()
		log.Warnf("mail list uid=%d role=%d: %v", rc.UID, rc.RoleID, err)
		h.reply(ev.Session(), rc.UID, &pb.MailListAck{Code: 1, Reason: err.Error()})
		return
	}
	mailLists.WithLabelValues("ok").Inc()
	ack := &pb.MailListAck{Code: 0, Unread: res.Unread, Total: int32(res.Total)}
	for i := range res.Mails {
		ack.Mails = append(ack.Mails, toPBMail(&res.Mails[i]))
	}
	h.reply(ev.Session(), rc.UID, ack)
}

func (h *Handler) onDetail(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.MailDetailReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	mail, unread, err := h.mgr.Detail(ctx, rc.RoleID, req.MailId)
	if err != nil {
		mailDetails.WithLabelValues(mailResult(err)).Inc()
		log.Warnf("mail detail uid=%d role=%d mail=%d: %v", rc.UID, rc.RoleID, req.MailId, err)
		h.reply(ev.Session(), rc.UID, &pb.MailDetailAck{Code: 1, Reason: err.Error()})
		return
	}
	mailDetails.WithLabelValues("ok").Inc()
	h.reply(ev.Session(), rc.UID, &pb.MailDetailAck{Code: 0, Mail: toPBMail(mail), Unread: unread})
}

func (h *Handler) onRead(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.MailReadReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	unread, err := h.mgr.Read(ctx, rc.RoleID, req.MailId)
	if err != nil {
		mailReads.WithLabelValues(mailResult(err)).Inc()
		log.Warnf("mail read uid=%d role=%d mail=%d: %v", rc.UID, rc.RoleID, req.MailId, err)
		h.reply(ev.Session(), rc.UID, &pb.MailReadAck{Code: 1, Reason: err.Error()})
		return
	}
	mailReads.WithLabelValues("ok").Inc()
	h.reply(ev.Session(), rc.UID, &pb.MailReadAck{Code: 0, Unread: unread})
}

func (h *Handler) onClaimAttachment(ev cellnet.Event) {
	rpcEv, ok := ev.(*rpc.RecvMsgEvent)
	if !ok {
		return
	}
	if !h.authed[ev.Session().ID()] {
		rpcEv.Reply(&pb.MailClaimAttachmentAck{Code: 1, Reason: "not registered"})
		return
	}
	req := ev.Message().(*pb.MailClaimAttachmentReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, unread, err := h.mgr.Claim(ctx, req.RoleId, req.MailId)
	if err != nil {
		mailClaims.WithLabelValues(mailResult(err)).Inc()
		ack := &pb.MailClaimAttachmentAck{Code: 1, Reason: err.Error()}
		if err == repo.ErrMailClaimed {
			ack.AlreadyClaimed = true
		}
		rpcEv.Reply(ack)
		return
	}
	mailClaims.WithLabelValues("ok").Inc()
	ack := &pb.MailClaimAttachmentAck{
		Code: 0, ClaimToken: res.Token, Unread: unread, Mail: toPBMail(&res.Mail),
	}
	for _, a := range res.Mail.Attachments {
		ack.Attachments = append(ack.Attachments, toPBAttachment(a))
	}
	rpcEv.Reply(ack)
}

func (h *Handler) onUnclaim(ev cellnet.Event) {
	rpcEv, ok := ev.(*rpc.RecvMsgEvent)
	if !ok {
		return
	}
	if !h.authed[ev.Session().ID()] {
		rpcEv.Reply(&pb.MailUnclaimAck{Code: 1, Reason: "not registered"})
		return
	}
	req := ev.Message().(*pb.MailUnclaimReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.mgr.Unclaim(ctx, req.RoleId, req.MailId, req.ClaimToken); err != nil {
		mailUnclaims.WithLabelValues(mailResult(err)).Inc()
		log.Warnf("mail unclaim role=%d mail=%d: %v", req.RoleId, req.MailId, err)
		rpcEv.Reply(&pb.MailUnclaimAck{Code: 1, Reason: err.Error()})
		return
	}
	mailUnclaims.WithLabelValues("ok").Inc()
	rpcEv.Reply(&pb.MailUnclaimAck{Code: 0})
}

func (h *Handler) onSend(ev cellnet.Event) {
	rpcEv, ok := ev.(*rpc.RecvMsgEvent)
	if !ok {
		return
	}
	if !h.authed[ev.Session().ID()] {
		rpcEv.Reply(&pb.MailSendAck{Code: 1, Reason: "not registered"})
		return
	}
	req := ev.Message().(*pb.MailSendReq)
	in := model.SendInput{
		Type: toMailType(req.Type), Title: req.Title, Content: req.Content,
		SenderName: req.SenderName, SenderRoleID: req.SenderRoleId,
		RoleIDs: req.RoleIds, All: req.All,
	}
	for _, a := range req.Attachments {
		at, ok := toAttachment(a)
		if !ok {
			rpcEv.Reply(&pb.MailSendAck{Code: 1, Reason: "invalid attachment"})
			return
		}
		in.Attachments = append(in.Attachments, at)
	}
	if req.ExpireAt > 0 {
		t := time.Unix(req.ExpireAt, 0)
		in.ExpireAt = &t
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	scope := "direct"
	if req.All {
		scope = "all"
	}
	res, err := h.mgr.Send(ctx, in)
	if err != nil {
		mailSends.WithLabelValues(scope, mailResult(err)).Inc()
		log.Warnf("mail send title=%q: %v", req.Title, err)
		rpcEv.Reply(&pb.MailSendAck{Code: 1, Reason: err.Error()})
		return
	}
	mailSends.WithLabelValues(scope, "ok").Inc()
	rpcEv.Reply(&pb.MailSendAck{
		Code: 0, MailId: res.MailID, Queued: res.Queued, Recipients: int32(res.Recipients),
	})
}

// Push 实现 service.Notifier：广播 MailPush 给全部已握手发送方
func (h *Handler) Push(roleIDs []int64, mail *model.Mail) {
	out := &pb.MailPush{RoleIds: roleIDs, Mail: toPBMail(mail)}
	for _, ses := range h.sessions {
		ses.Send(out)
	}
}

func (h *Handler) reply(ses cellnet.Session, uid int64, msg interface{}) {
	data, meta, err := codec.EncodeMessage(msg, nil)
	if err != nil {
		log.Errorf("encode mail reply uid=%d %T: %v", uid, msg, err)
		return
	}
	ses.Send(&pb.MailS2C{Uid: uid, MsgId: uint32(meta.ID), Payload: data})
}

func toMailType(t pb.MailType) model.MailType {
	switch t {
	case pb.MailType_MAIL_TYPE_ACTIVITY:
		return model.MailTypeActivity
	case pb.MailType_MAIL_TYPE_GM:
		return model.MailTypeGM
	case pb.MailType_MAIL_TYPE_PLAYER:
		return model.MailTypePlayer
	default:
		return model.MailTypeSystem
	}
}

func toPBMailType(t model.MailType) pb.MailType {
	switch t {
	case model.MailTypeActivity:
		return pb.MailType_MAIL_TYPE_ACTIVITY
	case model.MailTypeGM:
		return pb.MailType_MAIL_TYPE_GM
	case model.MailTypePlayer:
		return pb.MailType_MAIL_TYPE_PLAYER
	default:
		return pb.MailType_MAIL_TYPE_SYSTEM
	}
}

func toAttachment(a *pb.MailAttachment) (model.Attachment, bool) {
	if a == nil {
		return model.Attachment{}, false
	}
	switch a.Type {
	case pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_ITEM:
		return model.Attachment{Type: model.AttachmentItem, ID: a.Id, Count: a.Count}, true
	case pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_CURRENCY:
		return model.Attachment{Type: model.AttachmentCurrency, ID: a.Id, Count: a.Count}, true
	default:
		return model.Attachment{}, false
	}
}

func toPBAttachment(a model.Attachment) *pb.MailAttachment {
	t := pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_NONE
	if a.Type == model.AttachmentItem {
		t = pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_ITEM
	} else if a.Type == model.AttachmentCurrency {
		t = pb.MailAttachmentType_MAIL_ATTACHMENT_TYPE_CURRENCY
	}
	return &pb.MailAttachment{Type: t, Id: a.ID, Count: a.Count}
}

func toPBMail(m *model.Mail) *pb.MailInfo {
	if m == nil {
		return nil
	}
	out := &pb.MailInfo{
		MailId: m.MailID, Type: toPBMailType(m.Type), Title: m.Title,
		Content: m.Content, SenderName: m.SenderName,
		CreatedAt: m.CreatedAt.Unix(), Read: m.Read, Claimed: m.Claimed,
	}
	if m.ExpireAt != nil {
		out.ExpireAt = m.ExpireAt.Unix()
	}
	for _, a := range m.Attachments {
		out.Attachments = append(out.Attachments, toPBAttachment(a))
	}
	return out
}
