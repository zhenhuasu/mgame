package service

import (
	"github.com/zhenhuasu/mgame/core/metrics"
)

var (
	marchDueTotal = metrics.NewCounterVec(
		"mgame_world_march_due_total",
		"Total number of world march due entries processed.",
		"state",
	)
	pathTotal = metrics.NewCounterVec(
		"mgame_world_path_total",
		"Total number of world path find requests.",
		"result",
	)
	pathDuration = metrics.NewHistogramVec(
		"mgame_world_path_duration_seconds",
		"World path find duration in seconds.",
		nil,
		"result",
	)
	persistQueueDepth = metrics.NewGauge(
		"mgame_world_persist_queue_depth",
		"Current number of dirty world records waiting to be persisted.",
	)
	persistFlushDuration = metrics.NewHistogramVec(
		"mgame_world_persist_flush_duration_seconds",
		"World persist flush duration in seconds.",
		nil,
		"kind",
	)
	persistTotal = metrics.NewCounterVec(
		"mgame_world_persist_total",
		"Total number of world records persisted.",
		"kind",
		"result",
	)
	battlesRunning = metrics.NewGauge(
		"mgame_world_battles_running",
		"Current number of running world battles.",
	)
	battleTicksTotal = metrics.NewCounter(
		"mgame_world_battle_ticks_total",
		"Total number of world battle simulation ticks.",
	)
	replayFramesTotal = metrics.NewCounter(
		"mgame_world_replay_frames_total",
		"Total number of world battle replay frames queued.",
	)
	outboxPending = metrics.NewGauge(
		"mgame_world_outbox_pending",
		"Current number of unacknowledged world outbox events.",
	)
	outboxDeadTotal = metrics.NewCounter(
		"mgame_world_outbox_dead_total",
		"Total number of world outbox events marked dead.",
	)
)
