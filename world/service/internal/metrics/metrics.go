// Package metrics 定义 world service 内部共享的 Prometheus 指标。
// 指标名保持不变，变量导出后供根包及 internal 基础设施子包共同引用。
package metrics

import (
	"github.com/zhenhuasu/mgame/core/metrics"
)

// 以下指标沿用分包前的指标名与 label，确保现有 Prometheus 查询和告警不中断。
var (
	MarchDueTotal = metrics.NewCounterVec(
		"mgame_world_march_due_total",
		"Total number of world march due entries processed.",
		"state",
	)
	PathTotal = metrics.NewCounterVec(
		"mgame_world_path_total",
		"Total number of world path find requests.",
		"result",
	)
	PathDuration = metrics.NewHistogramVec(
		"mgame_world_path_duration_seconds",
		"World path find duration in seconds.",
		nil,
		"result",
	)
	PersistQueueDepth = metrics.NewGauge(
		"mgame_world_persist_queue_depth",
		"Current number of dirty world records waiting to be persisted.",
	)
	PersistFlushDuration = metrics.NewHistogramVec(
		"mgame_world_persist_flush_duration_seconds",
		"World persist flush duration in seconds.",
		nil,
		"kind",
	)
	PersistTotal = metrics.NewCounterVec(
		"mgame_world_persist_total",
		"Total number of world records persisted.",
		"kind",
		"result",
	)
	BattlesRunning = metrics.NewGauge(
		"mgame_world_battles_running",
		"Current number of running world battles.",
	)
	BattleTicksTotal = metrics.NewCounter(
		"mgame_world_battle_ticks_total",
		"Total number of world battle simulation ticks.",
	)
	ReplayFramesTotal = metrics.NewCounter(
		"mgame_world_replay_frames_total",
		"Total number of world battle replay frames queued.",
	)
	OutboxPending = metrics.NewGauge(
		"mgame_world_outbox_pending",
		"Current number of unacknowledged world outbox events.",
	)
	OutboxDeadTotal = metrics.NewCounter(
		"mgame_world_outbox_dead_total",
		"Total number of world outbox events marked dead.",
	)
	// 统一 timer 的触发量按 kind 拆分，便于区分行军/集结过期/怪物刷新。
	TimerDueTotal = metrics.NewCounterVec(
		"mgame_world_timer_due_total",
		"Total number of unified world timer entries fired.",
		"kind",
	)
	// 怪物被击败与刷新按次数计数，不携带 tile/role 等高基数标签。
	MonsterDefeatTotal = metrics.NewCounter(
		"mgame_world_monster_defeat_total",
		"Total number of world monsters defeated.",
	)
	MonsterRespawnTotal = metrics.NewCounter(
		"mgame_world_monster_respawn_total",
		"Total number of world monsters respawned with NPC garrison restored.",
	)
)
