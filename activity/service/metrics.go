package service

import (
	"github.com/zhenhuasu/mgame/activity/model"
	"github.com/zhenhuasu/mgame/core/metrics"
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

func activityStateLabel(s model.State) string {
	switch s {
	case model.StateRunning:
		return "running"
	case model.StateEnded:
		return "ended"
	case model.StateNotStarted:
		return "not_started"
	default:
		return "unknown"
	}
}
