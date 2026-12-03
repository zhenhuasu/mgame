package handler

import "github.com/zhenhuasu/mgame/core/metrics"

var (
	activityRegisters = metrics.NewCounterVec(
		"mgame_activity_register_total",
		"Total number of activity service registration attempts.",
		"result",
	)
	activitySyncs = metrics.NewCounterVec(
		"mgame_activity_sync_total",
		"Total number of activity sync broadcasts.",
		"trigger",
	)
)
