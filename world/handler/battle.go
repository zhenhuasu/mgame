package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"
	pb "github.com/zhenhuasu/mgame/proto"
)

func (h *Handler) onBattleCast(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.BattleCastReq)
	tick, err := h.mgr.CastBattle(rc.RoleID, req.BattleId, req.CasterId, req.SkillId, req.TargetId, req.ClientSeq, req.ClientTick)
	if err != nil {
		h.reply(ev.Session(), rc.UID, &pb.BattleCastAck{Code: 1, Reason: err.Error(), BattleId: req.BattleId, ClientSeq: req.ClientSeq})
		return
	}
	h.reply(ev.Session(), rc.UID, &pb.BattleCastAck{Code: 0, BattleId: req.BattleId, ClientSeq: req.ClientSeq, ServerTick: tick})
}

func (h *Handler) onBattleAction(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.BattleActionReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.mgr.BattleAction(ctx, rc.RoleID, req.BattleId, req.Action); err != nil {
		h.reply(ev.Session(), rc.UID, &pb.BattleActionAck{Code: 1, Reason: err.Error(), BattleId: req.BattleId})
		return
	}
	h.reply(ev.Session(), rc.UID, &pb.BattleActionAck{Code: 0, BattleId: req.BattleId})
}

func (h *Handler) onWorldEventAck(ev cellnet.Event) {
	h.mu.RLock()
	authed := h.authed[ev.Session().ID()]
	h.mu.RUnlock()
	if !authed {
		return
	}
	msg := ev.Message().(*pb.WorldEventAck)
	if msg.Code != 0 {
		log.Warnf("world event ack failed event=%d code=%d reason=%q", msg.EventId, msg.Code, msg.Reason)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := h.mgr.AckOutbox(ctx, msg.EventId); err != nil {
		log.Warnf("world ack outbox event=%d: %v", msg.EventId, err)
	}
}

func (h *Handler) onBattleSnapshot(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.BattleSnapshotReq)
	snapshot, err := h.mgr.BattleSnapshot(rc.RoleID, req.BattleId)
	if err != nil {
		h.reply(ev.Session(), rc.UID, &pb.BattleSnapshotAck{Code: 1, Reason: err.Error()})
		return
	}
	h.reply(ev.Session(), rc.UID, &pb.BattleSnapshotAck{Code: 0, Snapshot: snapshot})
}

func (h *Handler) onBattleReplay(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.BattleReplayReq)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ack, err := h.mgr.BattleReplay(ctx, rc.RoleID, req.BattleId, req.FromTick, req.Limit)
	if err != nil {
		h.reply(ev.Session(), rc.UID, &pb.BattleReplayAck{Code: 1, Reason: err.Error()})
		return
	}
	h.reply(ev.Session(), rc.UID, ack)
}

func (h *Handler) onBattleSpectate(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.BattleSpectateReq)
	if err := h.mgr.SpectateBattle(rc.RoleID, req.BattleId, req.Stop); err != nil {
		h.reply(ev.Session(), rc.UID, &pb.BattleSpectateAck{Code: 1, Reason: err.Error(), BattleId: req.BattleId})
		return
	}
	h.reply(ev.Session(), rc.UID, &pb.BattleSpectateAck{Code: 0, BattleId: req.BattleId})
}
