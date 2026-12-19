package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

func runTask(conn cellnet.Session, op string, taskID int64,
	waitFor func(string, time.Duration) (interface{}, bool), exit func(int)) {
	switch op {
	case "list.md":
		conn.Send(&pb.TaskListReq{})
		raw, ok := waitFor("tasklistack", 3*time.Second)
		if !ok {
			log.Errorf("task list.md ack timeout")
			exit(1)
		}
		ack := raw.(*pb.TaskListAck)
		if ack.Code != 0 {
			log.Errorf("task list.md failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("task list.md count=%d", len(ack.Tasks))
		for _, t := range ack.Tasks {
			log.Infof("  %d %q progress=%d/%d status=%s rewards=[%s] desc=%q",
				t.TaskId, t.Name, t.Progress, t.Target, taskStatusName(t.Status), rewardText(t.Rewards), t.Desc)
		}

	case "claim":
		if taskID <= 0 {
			log.Errorf("-task claim requires -task-id")
			exit(1)
		}
		conn.Send(&pb.ClaimTaskRewardReq{TaskId: taskID})
		raw, ok := waitFor("claimtaskack", 3*time.Second)
		if !ok {
			log.Errorf("claim task ack timeout")
			exit(1)
		}
		ack := raw.(*pb.ClaimTaskRewardAck)
		if ack.Code != 0 {
			log.Errorf("claim task failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("claim task ok task=%d rewards=[%s]", taskID, rewardText(ack.Rewards))

	default:
		log.Errorf("unknown -task %q (list.md|claim)", op)
		exit(1)
	}
}

func rewardText(rewards []*pb.TaskReward) string {
	if len(rewards) == 0 {
		return "-"
	}
	parts := make([]string, 0, len(rewards))
	for _, r := range rewards {
		parts = append(parts, fmt.Sprintf("%s:%d x%d", rewardTypeName(r.Type), r.Id, r.Count))
	}
	return strings.Join(parts, ", ")
}

func rewardTypeName(t pb.TaskRewardType) string {
	switch t {
	case pb.TaskRewardType_TASK_REWARD_TYPE_ITEM:
		return "item"
	case pb.TaskRewardType_TASK_REWARD_TYPE_CURRENCY:
		return "currency"
	default:
		return "none"
	}
}

func taskStatusName(s pb.TaskStatus) string {
	switch s {
	case pb.TaskStatus_TASK_STATUS_IN_PROGRESS:
		return "in_progress"
	case pb.TaskStatus_TASK_STATUS_COMPLETED:
		return "completed"
	case pb.TaskStatus_TASK_STATUS_REWARDED:
		return "rewarded"
	default:
		return "unknown"
	}
}
