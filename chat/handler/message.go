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
	h.reply(ev.Session(), rc.UID, h.handleSend(context.Background(), rc, req))
}

// handleSend 聊天发送业务；TCP 与 MQ 共用，返回的 Ack 由调用方负责回投。
func (h *Handler) handleSend(parent context.Context, rc svcproc.TransmitContext, req *pb.ChatSendReq) *pb.ChatSendAck {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()

	msg, err := h.mgr.Send(ctx, model.SendInput{
		Channel:    toChannel(req.Channel),
		ToRoleID:   req.ToRoleId,
		Content:    req.Content,
		FromRoleID: rc.RoleID,
		FromName:   rc.RoleName,
		FromLevel:  rc.RoleLevel,
		RequestID:  req.RequestId,
	})
	if err != nil {
		chatMessages.WithLabelValues(chatChannelLabel(req.Channel), "failed").Inc()
		log.Warnf("chat send uid=%d role=%d channel=%d: %v", rc.UID, rc.RoleID, req.Channel, err)
		return &pb.ChatSendAck{Code: 1, Reason: err.Error()}
	}
	chatMessages.WithLabelValues(chatChannelLabel(req.Channel), "ok").Inc()
	return &pb.ChatSendAck{Code: 0, Message: toPBMessage(msg)}
}

func (h *Handler) onHistory(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.ChatHistoryReq)
	h.reply(ev.Session(), rc.UID, h.handleHistory(context.Background(), rc, req))
}

// handleHistory 聊天历史查询业务；TCP 与 MQ 共用。
func (h *Handler) handleHistory(parent context.Context, rc svcproc.TransmitContext, req *pb.ChatHistoryReq) *pb.ChatHistoryAck {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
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
		return &pb.ChatHistoryAck{Code: 1, Reason: err.Error()}
	}
	chatHistory.WithLabelValues(chatChannelLabel(req.Channel), "ok").Inc()
	ack := &pb.ChatHistoryAck{Code: 0, ReadSeq: res.ReadSeq}
	for i := range res.Messages {
		ack.Messages = append(ack.Messages, toPBMessage(&res.Messages[i]))
	}
	return ack
}

func (h *Handler) onRead(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.ChatReadReq)
	h.reply(ev.Session(), rc.UID, h.handleRead(context.Background(), rc, req))
}

// handleRead 已读推进业务；TCP 与 MQ 共用。
func (h *Handler) handleRead(parent context.Context, rc svcproc.TransmitContext, req *pb.ChatReadReq) *pb.ChatReadAck {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()

	read, err := h.mgr.Read(ctx, rc.RoleID, toChannel(req.Channel), req.PeerRoleId, req.Seq)
	if err != nil {
		chatReads.WithLabelValues("failed").Inc()
		log.Warnf("chat read uid=%d role=%d channel=%d: %v", rc.UID, rc.RoleID, req.Channel, err)
		return &pb.ChatReadAck{Code: 1, Reason: err.Error()}
	}
	chatReads.WithLabelValues("ok").Inc()
	return &pb.ChatReadAck{Code: 0, ReadSeq: read}
}

// handleGuildSync 公会房间同步业务；TCP 与 MQ 共用，版本落后/重复视为成功跳过。
func (h *Handler) handleGuildSync(parent context.Context, msg *pb.ChatGuildSync) error {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	applied, err := h.mgr.SyncGuild(ctx, msg.RoleId, msg.OldGuildId, msg.NewGuildId, msg.Version)
	if err != nil {
		chatGuildSyncs.WithLabelValues("failed").Inc()
		log.Warnf("chat guild sync role=%d old=%d new=%d version=%d: %v",
			msg.RoleId, msg.OldGuildId, msg.NewGuildId, msg.Version, err)
		return err
	}
	if !applied {
		chatGuildSyncs.WithLabelValues("stale").Inc()
		log.Infof("chat guild sync skipped stale role=%d old=%d new=%d version=%d",
			msg.RoleId, msg.OldGuildId, msg.NewGuildId, msg.Version)
		return nil
	}
	chatGuildSyncs.WithLabelValues("ok").Inc()
	return nil
}
