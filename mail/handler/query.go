package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/mail/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

func (h *Handler) onList(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.MailListReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := h.mgr.List(ctx, rc.RoleID, model.ListInput{
		Offset: int(req.Offset), Limit: int(req.Limit), OnlyUnread: req.OnlyUnread,
	})
	if err != nil {
		mailLists.WithLabelValues(mailResult(err)).Inc()
		log.Warnf("mail list.md uid=%d role=%d: %v", rc.UID, rc.RoleID, err)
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
