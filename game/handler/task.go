package handler

import (
	"context"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/service"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"

	pb "github.com/zhenhuasu/mgame/proto"
)

// registerTaskHandlers 注册任务最终协议（须已握手且已进入游戏）
func registerTaskHandlers(h *Handler) {
	h.registerAuthed(&pb.TaskListReq{}, h.onTaskList)
	h.registerAuthed(&pb.ClaimTaskRewardReq{}, h.onClaimTaskReward)
}

// onTaskList 返回角色任务列表
func (h *Handler) onTaskList(ev cellnet.Event, rc svcproc.TransmitContext) {
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()

	views, err := h.mgr.ListTasks(ctx, rc.UID)
	if err != nil {
		log.Warnf("list.md tasks uid=%d: %v", rc.UID, err)
		h.replyForwardS2C(ev.Session(), rc.UID, &pb.TaskListAck{Code: 1, Reason: clientReason(err)})
		return
	}
	ack := &pb.TaskListAck{Code: 0}
	for _, v := range views {
		ack.Tasks = append(ack.Tasks, toTaskInfo(v.Def, v.Task))
	}
	h.replyForwardS2C(ev.Session(), rc.UID, ack)
}

// onClaimTaskReward 领取任务奖励（奖励经预留接口发放）
func (h *Handler) onClaimTaskReward(ev cellnet.Event, rc svcproc.TransmitContext) {
	req := ev.Message().(*pb.ClaimTaskRewardReq)
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()

	view, rewards, err := h.mgr.ClaimTaskReward(ctx, rc.UID, req.TaskId)
	if err != nil {
		gameTaskClaims.WithLabelValues("failed").Inc()
		log.Warnf("claim task uid=%d task=%d: %v", rc.UID, req.TaskId, err)
		h.replyForwardS2C(ev.Session(), rc.UID, &pb.ClaimTaskRewardAck{Code: 1, Reason: clientReason(err)})
		return
	}
	gameTaskClaims.WithLabelValues("ok").Inc()
	ack := &pb.ClaimTaskRewardAck{Code: 0, Rewards: toRewards(rewards)}
	if view != nil {
		ack.Task = toTaskInfo(view.Def, view.Task)
	}
	log.Infof("claim task uid=%d task=%d rewards=%d", rc.UID, req.TaskId, len(rewards))
	h.replyForwardS2C(ev.Session(), rc.UID, ack)
}

// TaskChanged 实现 service.TaskNotifier：实时推送任务变化
func (h *Handler) TaskChanged(uid int64, ev service.TaskChangeEvent) {
	ou, ok := h.mgr.Get(uid)
	if !ok || ou.Session == nil {
		return
	}
	h.replyForwardS2C(ou.Session, uid, &pb.TaskUpdateNtf{
		Task:   toTaskInfo(ev.Def, ev.Task),
		Change: pb.TaskChange(ev.Change),
	})
}

func toTaskInfo(def *datapb.Task, t model.RoleTask) *pb.TaskInfo {
	return &pb.TaskInfo{
		TaskId:   def.Id,
		Name:     def.Name,
		Desc:     def.Desc,
		Progress: t.Progress,
		Target:   def.Target,
		Status:   pb.TaskStatus(t.Status),
		Rewards:  toRewards(service.TaskRewards(def)),
	}
}

func toRewards(rewards []model.TaskReward) []*pb.TaskReward {
	out := make([]*pb.TaskReward, 0, len(rewards))
	for _, r := range rewards {
		out = append(out, &pb.TaskReward{
			Type:  toRewardType(r.Type),
			Id:    r.ID,
			Count: r.Count,
		})
	}
	return out
}

func toRewardType(t model.TaskRewardType) pb.TaskRewardType {
	switch t {
	case model.RewardTypeItem:
		return pb.TaskRewardType_TASK_REWARD_TYPE_ITEM
	case model.RewardTypeCurrency:
		return pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY
	default:
		return pb.TaskRewardType_TASK_REWARD_TYPE_NONE
	}
}
