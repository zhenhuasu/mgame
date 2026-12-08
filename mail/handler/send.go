package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/rpc"

	"github.com/zhenhuasu/mgame/mail/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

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
		RoleIDs: req.RoleIds, All: req.All, IdempotencyKey: req.IdempotencyKey,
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
