package main

import (
	"time"

	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

type activityOpts struct {
	op string
	id int64
}

func runActivity(conn cellnet.Session, o activityOpts,
	waitFor func(string, time.Duration) (interface{}, bool), exit func(int)) {
	switch o.op {
	case "list.md":
		conn.Send(&pb.ActivityListReq{})
		raw, ok := waitFor("activitylistack", 3*time.Second)
		if !ok {
			log.Errorf("activity list.md ack timeout")
			exit(1)
		}
		ack := raw.(*pb.ActivityListAck)
		if ack.Code != 0 {
			log.Errorf("activity list.md failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("activity list.md count=%d", len(ack.Activities))
		for _, a := range ack.Activities {
			printActivityInfo(a)
		}

	case "claim":
		if o.id <= 0 {
			log.Errorf("-activity claim requires -activity-id")
			exit(1)
		}
		conn.Send(&pb.ClaimActivityRewardReq{ActivityId: o.id})
		raw, ok := waitFor("claimactivityack", 3*time.Second)
		if !ok {
			log.Errorf("claim activity ack timeout")
			exit(1)
		}
		ack := raw.(*pb.ClaimActivityRewardAck)
		if ack.Code != 0 {
			log.Errorf("claim activity failed code=%d reason=%q", ack.Code, ack.Reason)
			exit(1)
		}
		log.Infof("claim activity ok id=%d rewards=[%s]", o.id, rewardText(ack.Rewards))
		if ack.Activity != nil {
			printActivityInfo(ack.Activity)
		}

	default:
		log.Errorf("unknown -activity %q (list.md|claim)", o.op)
		exit(1)
	}
}

func printActivityInfo(a *pb.ActivityInfo) {
	if a == nil || a.Definition == nil {
		log.Infof("  activity <nil>")
		return
	}
	d := a.Definition
	log.Infof("  %d %q state=%s condition=%s progress=%d/%d claimed=%v rewards=[%s] start=%d end=%d desc=%q",
		d.ActivityId, d.Name, activityStateName(d.State), activityConditionName(d.ConditionType),
		a.Progress, d.Target, a.Claimed, rewardText(d.Rewards), d.StartAt, d.EndAt, d.Desc)
}

func activityStateName(s pb.ActivityState) string {
	switch s {
	case pb.ActivityState_ACTIVITY_STATE_NOT_STARTED:
		return "not_started"
	case pb.ActivityState_ACTIVITY_STATE_RUNNING:
		return "running"
	case pb.ActivityState_ACTIVITY_STATE_ENDED:
		return "ended"
	default:
		return "unknown"
	}
}

func activityConditionName(t pb.ActivityConditionType) string {
	if t == pb.ActivityConditionType_ACTIVITY_CONDITION_LOGIN {
		return "login"
	}
	return "level"
}
