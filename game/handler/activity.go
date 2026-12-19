package handler

import (
	"context"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/service"

	pb "github.com/zhenhuasu/mgame/proto"
)

func registerActivityHandlers(h *Handler) {
	h.registerAuthed(&pb.ActivityListReq{}, h.onActivityList)
	h.registerAuthed(&pb.ClaimActivityRewardReq{}, h.onClaimActivityReward)
}

func (h *Handler) onActivityList(ev cellnet.Event, rc svcproc.TransmitContext) {
	if _, ok := h.requireRole(ev.Session(), rc, errAckActivityList); !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()
	views, err := h.mgr.ListActivities(ctx, rc.UID)
	if err != nil {
		log.Warnf("activity list.md uid=%d: %v", rc.UID, err)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckActivityList(clientReason(err)))
		return
	}
	ack := &pb.ActivityListAck{Code: 0}
	for i := range views {
		ack.Activities = append(ack.Activities, toPBActivityInfo(views[i]))
	}
	h.replyForwardS2C(ev.Session(), rc.UID, ack)
}

func (h *Handler) onClaimActivityReward(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.ClaimActivityRewardReq)
	if _, ok := h.requireRole(ev.Session(), rc, errAckClaimActivity); !ok {
		gameActivityClaims.WithLabelValues("rejected").Inc()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()
	view, rewards, err := h.mgr.ClaimActivityReward(ctx, rc.UID, req.ActivityId)
	if err != nil {
		gameActivityClaims.WithLabelValues("failed").Inc()
		log.Warnf("claim activity uid=%d activity=%d: %v", rc.UID, req.ActivityId, err)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckClaimActivity(clientReason(err)))
		return
	}
	gameActivityClaims.WithLabelValues("ok").Inc()
	ack := &pb.ClaimActivityRewardAck{Code: 0, Activity: toPBActivityInfo(*view)}
	for _, r := range rewards {
		ack.Rewards = append(ack.Rewards, toPBReward(r))
	}
	log.Infof("activity claimed uid=%d activity=%d rewards=%d", rc.UID, req.ActivityId, len(rewards))
	h.replyForwardS2C(ev.Session(), rc.UID, ack)
}

func (h *Handler) SyncActivities(defs []*pb.ActivityDefinition) {
	old := h.mgr.ActivityDefinitions()
	if err := h.mgr.ReplaceActivities(defs); err != nil {
		log.Warnf("replace activities: %v", err)
		return
	}
	h.pushActivityChanges(old, h.mgr.ActivityDefinitions())
}

func (h *Handler) pushActivityChanges(old, next []*pb.ActivityDefinition) {
	type key struct {
		state   pb.ActivityState
		startAt int64
		endAt   int64
	}
	prev := make(map[int64]key, len(old))
	for _, d := range old {
		prev[d.ActivityId] = key{state: d.State, startAt: d.StartAt, endAt: d.EndAt}
	}
	for _, d := range next {
		k := key{state: d.State, startAt: d.StartAt, endAt: d.EndAt}
		if oldKey, ok := prev[d.ActivityId]; ok && oldKey == k {
			continue
		}
		packet, err := encodeForwardPacket(0, &pb.ActivityStateNotify{Activity: d})
		if err != nil {
			log.Errorf("encode activity notify %d: %v", d.ActivityId, err)
			continue
		}
		h.broadcastEncoded(packet, 0)
	}
}

func toPBActivityInfo(v service.ActivityView) *pb.ActivityInfo {
	return &pb.ActivityInfo{
		Definition: v.Def,
		Progress:   v.Progress,
		Claimed:    v.Claimed,
	}
}

func toPBReward(r model.TaskReward) *pb.TaskReward {
	out := &pb.TaskReward{Id: r.ID, Count: r.Count}
	switch r.Type {
	case model.RewardTypeItem:
		out.Type = pb.TaskRewardType_TASK_REWARD_TYPE_ITEM
	case model.RewardTypeCurrency:
		out.Type = pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY
	}
	return out
}

func errAckActivityList(reason string) interface{} {
	return &pb.ActivityListAck{Code: 1, Reason: reason}
}

func errAckClaimActivity(reason string) interface{} {
	return &pb.ClaimActivityRewardAck{Code: 1, Reason: reason}
}
