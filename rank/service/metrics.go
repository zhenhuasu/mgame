package service

import (
	"time"

	"github.com/zhenhuasu/mgame/core/metrics"
)

var (
	// rankOperationDuration 记录 worker 内实际执行 Redis 操作的耗时，不含排队时间。
	rankOperationDuration = metrics.NewHistogramVec(
		"mgame_rank_operation_duration_seconds",
		"Rank Redis operation duration in seconds.",
		[]float64{.0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
		"op", "result",
	)
	// rankQueueWait 记录任务从入队到开始执行的等待时间，用于识别 worker 饱和。
	rankQueueWait = metrics.NewHistogramVec(
		"mgame_rank_queue_wait_seconds",
		"Rank task queue wait duration in seconds.",
		[]float64{.0001, .0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
		"op",
	)
	// rankQueueDropped 记录因队列关闭或容量不足被丢弃的任务。
	rankQueueDropped = metrics.NewCounterVec(
		"mgame_rank_queue_dropped_total",
		"Total number of rank tasks dropped before execution.",
		"op", "reason",
	)
	// rankNotifyDropped 记录通知合并器丢弃的变化，避免通知积压无界增长。
	rankNotifyDropped = metrics.NewCounterVec(
		"mgame_rank_notify_dropped_total",
		"Total number of rank change notifications dropped by the coalescer.",
		"reason",
	)
)

// observeOperation 记录一次 rank 操作耗时；result 只使用 ok/failed 等低基数值。
func observeOperation(op, result string, start time.Time) {
	rankOperationDuration.WithLabelValues(op, result).Observe(time.Since(start).Seconds())
}
