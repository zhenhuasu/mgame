package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"
	pb "github.com/zhenhuasu/mgame/proto"
)

func rallyContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 3*time.Second)
}

func (h *Handler) onRallyCreate(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.RallyCreateReq)
	ctx, cancel := rallyContext()
	defer cancel()
	rally, err := h.mgr.RallyCreate(ctx, rc.RoleID, rc.GuildID, req)
	recordRallyOp("create", err)
	if err != nil {
		log.Warnf("rally create uid=%d role=%d: %v", rc.UID, rc.RoleID, err)
		h.mgr.NotifyRallyFailed(rc.RoleID, req.ClientSeq, req.LockId, err.Error())
		h.reply(ev.Session(), rc.UID, &pb.RallyCreateAck{Code: 1, Reason: err.Error()})
		return
	}
	h.reply(ev.Session(), rc.UID, &pb.RallyCreateAck{Code: 0, Rally: h.mgr.RallyInfo(rally.RallyID)})
}

func (h *Handler) onRallyJoin(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.RallyJoinReq)
	ctx, cancel := rallyContext()
	defer cancel()
	rally, err := h.mgr.RallyJoin(ctx, rc.RoleID, rc.GuildID, req)
	recordRallyOp("join", err)
	if err != nil {
		log.Warnf("rally join uid=%d role=%d rally=%d: %v", rc.UID, rc.RoleID, req.RallyId, err)
		h.mgr.NotifyRallyFailed(rc.RoleID, req.ClientSeq, req.LockId, err.Error())
		h.reply(ev.Session(), rc.UID, &pb.RallyJoinAck{Code: 1, Reason: err.Error()})
		return
	}
	h.reply(ev.Session(), rc.UID, &pb.RallyJoinAck{Code: 0, Rally: h.mgr.RallyInfo(rally.RallyID)})
}

func (h *Handler) onRallyLeave(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.RallyLeaveReq)
	ctx, cancel := rallyContext()
	defer cancel()
	_, err := h.mgr.RallyLeave(ctx, rc.RoleID, req.RallyId, req.ClientSeq)
	recordRallyOp("leave", err)
	if err != nil {
		log.Warnf("rally leave uid=%d role=%d rally=%d: %v", rc.UID, rc.RoleID, req.RallyId, err)
		h.reply(ev.Session(), rc.UID, &pb.RallyLeaveAck{Code: 1, Reason: err.Error(), RallyId: req.RallyId})
		return
	}
	h.reply(ev.Session(), rc.UID, &pb.RallyLeaveAck{Code: 0, RallyId: req.RallyId})
}

func (h *Handler) onRallyLaunch(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.RallyLaunchReq)
	ctx, cancel := rallyContext()
	defer cancel()
	rally, _, err := h.mgr.RallyLaunch(ctx, rc.RoleID, req.RallyId, req.ClientSeq)
	recordRallyOp("launch", err)
	if err != nil {
		log.Warnf("rally launch uid=%d role=%d rally=%d: %v", rc.UID, rc.RoleID, req.RallyId, err)
		h.reply(ev.Session(), rc.UID, &pb.RallyLaunchAck{Code: 1, Reason: err.Error()})
		return
	}
	h.reply(ev.Session(), rc.UID, &pb.RallyLaunchAck{Code: 0, Rally: h.mgr.RallyInfo(rally.RallyID)})
}

func (h *Handler) onRallyCancel(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.RallyCancelReq)
	ctx, cancel := rallyContext()
	defer cancel()
	_, err := h.mgr.RallyCancel(ctx, rc.RoleID, req.RallyId, req.ClientSeq)
	recordRallyOp("cancel", err)
	if err != nil {
		log.Warnf("rally cancel uid=%d role=%d rally=%d: %v", rc.UID, rc.RoleID, req.RallyId, err)
		h.reply(ev.Session(), rc.UID, &pb.RallyCancelAck{Code: 1, Reason: err.Error(), RallyId: req.RallyId})
		return
	}
	h.reply(ev.Session(), rc.UID, &pb.RallyCancelAck{Code: 0, RallyId: req.RallyId})
}

func (h *Handler) onRallyList(ev cellnet.Event, rc svcproc.TransmitContext) {
	recordRallyOp("list", nil)
	h.reply(ev.Session(), rc.UID, &pb.RallyListAck{Code: 0, Rallies: h.mgr.Rallies(rc.RoleID)})
}
