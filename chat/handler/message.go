package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/chat/model"
	"github.com/zhenhuasu/mgame/core/svcproc"

	pb "github.com/zhenhuasu/mgame/proto"
)

func (h *Handler) onSend(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.ChatSendReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	msg, err := h.mgr.Send(ctx, model.SendInput{
		Channel:    toChannel(req.Channel),
		ToRoleID:   req.ToRoleId,
		Content:    req.Content,
		FromRoleID: rc.RoleID,
		FromName:   rc.RoleName,
		FromLevel:  rc.RoleLevel,
	})
	if err != nil {
		chatMessages.WithLabelValues(chatChannelLabel(req.Channel), "failed").Inc()
		log.Warnf("chat send uid=%d role=%d channel=%d: %v", rc.UID, rc.RoleID, req.Channel, err)
		h.reply(ev.Session(), rc.UID, &pb.ChatSendAck{Code: 1, Reason: err.Error()})
		return
	}
	chatMessages.WithLabelValues(chatChannelLabel(req.Channel), "ok").Inc()
	h.reply(ev.Session(), rc.UID, &pb.ChatSendAck{Code: 0, Message: toPBMessage(msg)})
}

func (h *Handler) onHistory(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.ChatHistoryReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	res, err := h.mgr.History(ctx, rc.RoleID, model.HistoryInput{
		Channel:    toChannel(req.Channel),
		PeerRoleID: req.PeerRoleId,
		AfterSeq:   req.AfterSeq,
		Limit:      int(req.Limit),
	})
	if err != nil {
		chatHistory.WithLabelValues(chatChannelLabel(req.Channel), "failed").Inc()
		log.Warnf("chat history uid=%d role=%d channel=%d: %v", rc.UID, rc.RoleID, req.Channel, err)
		h.reply(ev.Session(), rc.UID, &pb.ChatHistoryAck{Code: 1, Reason: err.Error()})
		return
	}
	chatHistory.WithLabelValues(chatChannelLabel(req.Channel), "ok").Inc()
	ack := &pb.ChatHistoryAck{Code: 0, ReadSeq: res.ReadSeq}
	for i := range res.Messages {
		ack.Messages = append(ack.Messages, toPBMessage(&res.Messages[i]))
	}
	h.reply(ev.Session(), rc.UID, ack)
}

func (h *Handler) onRead(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.ChatReadReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	read, err := h.mgr.Read(ctx, rc.RoleID, toChannel(req.Channel), req.PeerRoleId, req.Seq)
	if err != nil {
		chatReads.WithLabelValues("failed").Inc()
		log.Warnf("chat read uid=%d role=%d channel=%d: %v", rc.UID, rc.RoleID, req.Channel, err)
		h.reply(ev.Session(), rc.UID, &pb.ChatReadAck{Code: 1, Reason: err.Error()})
		return
	}
	chatReads.WithLabelValues("ok").Inc()
	h.reply(ev.Session(), rc.UID, &pb.ChatReadAck{Code: 0, ReadSeq: read})
}
