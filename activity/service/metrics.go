package service

import (
	"github.com/zhenhuasu/mgame/core/metrics"
	pb "github.com/zhenhuasu/mgame/proto"
)

var (
	activityRunning = metrics.NewGauge(
		"mgame_activity_running",
		"Current number of running activities.",
	)
	activityStateChanges = metrics.NewCounterVec(
		"mgame_activity_state_changes_total",
		"Total number of activity state changes.",
		"state",
	)
)

func activityStateLabel(s pb.ActivityState) string {
	switch s {
	case pb.ActivityState_ACTIVITY_STATE_RUNNING:
		return "running"
	case pb.ActivityState_ACTIVITY_STATE_ENDED:
		return "ended"
	case pb.ActivityState_ACTIVITY_STATE_NOT_STARTED:
		return "not_started"
	default:
		return "unknown"
	}
}
