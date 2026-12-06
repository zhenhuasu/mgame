package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/rpc"

	"github.com/zhenhuasu/mgame/mail/repo"

	pb "github.com/zhenhuasu/mgame/proto"
)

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
