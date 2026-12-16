package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"
	pb "github.com/zhenhuasu/mgame/proto"
)

func (h *Handler) onMarchCreate(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.MarchCreateReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	march, err := h.mgr.CreateMarch(ctx, rc.RoleID, rc.GuildID, req)
	if err != nil {
		log.Warnf("march create uid=%d role=%d: %v", rc.UID, rc.RoleID, err)
		h.mgr.NotifyMarchFailed(rc.RoleID, req.ClientSeq, err.Error())
		h.reply(ev.Session(), rc.UID, &pb.MarchCreateAck{Code: 1, Reason: err.Error(), ClientSeq: req.ClientSeq})
		return
	}
	h.reply(ev.Session(), rc.UID, &pb.MarchCreateAck{
		Code: 0, MarchId: march.MarchID, DepartAtMs: march.DepartAtMS, ArriveAtMs: march.ArriveAtMS,
		Path: march.Path, ClientSeq: march.ClientSeq, Version: march.Version,
	})
}

func (h *Handler) onMarchCancel(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.MarchCancelReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	march, err := h.mgr.CancelMarch(ctx, rc.RoleID, req.MarchId)
	if err != nil {
		h.reply(ev.Session(), rc.UID, &pb.MarchCancelAck{Code: 1, Reason: err.Error(), MarchId: req.MarchId})
		return
	}
	h.reply(ev.Session(), rc.UID, &pb.MarchCancelAck{Code: 0, MarchId: march.MarchID})
}

func (h *Handler) onMarchList(ev cellnet.Event, rc svcproc.TransmitContext) {
	h.reply(ev.Session(), rc.UID, &pb.MarchListAck{Code: 0, Marches: h.mgr.Marches(rc.RoleID)})
}
