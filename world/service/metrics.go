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
	// 统一 timer 的触发量按 kind 拆分，便于区分行军/集结过期/怪物刷新。
	timerDueTotal = metrics.NewCounterVec(
		"mgame_world_timer_due_total",
		"Total number of unified world timer entries fired.",
		"kind",
	)
	// 怪物被击败与刷新按次数计数，不携带 tile/role 等高基数标签。
	monsterDefeatTotal = metrics.NewCounter(
		"mgame_world_monster_defeat_total",
		"Total number of world monsters defeated.",
	)
	monsterRespawnTotal = metrics.NewCounter(
		"mgame_world_monster_respawn_total",
		"Total number of world monsters respawned with NPC garrison restored.",
	)
)
