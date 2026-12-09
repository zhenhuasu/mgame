package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/service"
	"github.com/zhenhuasu/mgame/gamedata"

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
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	views, err := h.mgr.ListActivities(ctx, rc.UID)
	if err != nil {
		log.Warnf("activity list uid=%d: %v", rc.UID, err)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckActivityList(err.Error()))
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
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	view, rewards, err := h.mgr.ClaimActivityReward(ctx, rc.UID, req.ActivityId)
	if err != nil {
		gameActivityClaims.WithLabelValues("failed").Inc()
		log.Warnf("claim activity uid=%d activity=%s: %v", rc.UID, req.ActivityId, err)
		h.replyForwardS2C(ev.Session(), rc.UID, errAckClaimActivity(err.Error()))
		return
	}
	gameActivityClaims.WithLabelValues("ok").Inc()
	ack := &pb.ClaimActivityRewardAck{Code: 0, Activity: toPBActivityInfo(*view)}
	for _, r := range rewards {
		ack.Rewards = append(ack.Rewards, toPBReward(r))
	}
	log.Infof("activity claimed uid=%d activity=%s rewards=%d", rc.UID, req.ActivityId, len(rewards))
	h.replyForwardS2C(ev.Session(), rc.UID, ack)
}

func (h *Handler) SyncActivities(defs []*pb.ActivityDefinition) {
	old := h.mgr.ActivityDefinitions()
	next := make([]service.ActivityDef, 0, len(defs))
	for _, d := range defs {
		def, err := fromPBActivity(d)
		if err != nil {
			log.Warnf("activity sync invalid: %v", err)
			return
		}
		next = append(next, def)
	}
	if err := h.mgr.ReplaceActivities(next); err != nil {
		log.Warnf("replace activities: %v", err)
		return
	}
	h.pushActivityChanges(old, h.mgr.ActivityDefinitions())
}

func (h *Handler) pushActivityChanges(old, next []service.ActivityDef) {
	type key struct {
		state   int32
		startAt int64
		endAt   int64
	}
	prev := make(map[string]key, len(old))
	for _, d := range old {
		prev[d.ID] = key{state: d.State, startAt: d.StartAt.Unix(), endAt: d.EndAt.Unix()}
	}
	for _, d := range next {
		k := key{state: d.State, startAt: d.StartAt.Unix(), endAt: d.EndAt.Unix()}
		if oldKey, ok := prev[d.ID]; ok && oldKey == k {
			continue
		}
		ntf := &pb.ActivityStateNotify{Activity: toPBActivityDef(d)}
		for _, ou := range h.mgr.OnlineUsers() {
			if ou.Session == nil || ou.User == nil || ou.User.OnlineRole == nil {
				continue
			}
			sendForwardS2C(ou.Session, ou.UID, ntf)
		}
	}
}

func fromPBActivity(d *pb.ActivityDefinition) (service.ActivityDef, error) {
	out := service.ActivityDef{
		ID:            d.ActivityId,
		Name:          d.Name,
		Desc:          d.Desc,
		State:         int32(d.State),
		StartAt:       time.Unix(d.StartAt, 0),
		EndAt:         time.Unix(d.EndAt, 0),
		ConditionType: gamedata.ActivityConditionTypeLevel,
		Target:        d.Target,
	}
	if d.ConditionType == pb.ActivityConditionType_ACTIVITY_CONDITION_LOGIN {
		out.ConditionType = gamedata.ActivityConditionTypeLogin
	}
	for _, r := range d.Rewards {
		reward, err := fromPBReward(r)
		if err != nil {
			return service.ActivityDef{}, err
		}
		out.Rewards = append(out.Rewards, reward)
	}
	return out, nil
}

func fromPBReward(r *pb.TaskReward) (model.TaskReward, error) {
	switch r.Type {
	case pb.TaskRewardType_TASK_REWARD_TYPE_ITEM:
		return model.TaskReward{Type: model.RewardTypeItem, ID: r.Id, Count: r.Count}, nil
	case pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY:
		return model.TaskReward{Type: model.RewardTypeCurrency, ID: r.Id, Count: r.Count}, nil
	default:
		return model.TaskReward{}, service.ErrActivityUnknown
	}
}

func toPBActivityInfo(v service.ActivityView) *pb.ActivityInfo {
	return &pb.ActivityInfo{
		Definition: toPBActivityDef(v.Def),
		Progress:   v.Progress,
		Claimed:    v.Claimed,
	}
}

func toPBActivityDef(d service.ActivityDef) *pb.ActivityDefinition {
	out := &pb.ActivityDefinition{
		ActivityId:    d.ID,
		Name:          d.Name,
		Desc:          d.Desc,
		State:         pb.ActivityState(d.State),
		StartAt:       d.StartAt.Unix(),
		EndAt:         d.EndAt.Unix(),
		ConditionType: pb.ActivityConditionType_ACTIVITY_CONDITION_LEVEL,
		Target:        d.Target,
	}
	if d.ConditionType == gamedata.ActivityConditionTypeLogin {
		out.ConditionType = pb.ActivityConditionType_ACTIVITY_CONDITION_LOGIN
	}
	for _, r := range d.Rewards {
		out.Rewards = append(out.Rewards, toPBReward(r))
	}
	return out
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
