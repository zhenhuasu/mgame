package handler

import (
	"time"

	"github.com/zhenhuasu/mgame/core/metrics"
)

var guildOps = metrics.NewCounterVec(
	"mgame_guild_ops_total",
	"Total number of guild operations.",
	"op", "result",
)

var guildOpDuration = metrics.NewHistogramVec(
	"mgame_guild_op_duration_seconds",
	"Guild operation latency in seconds (queue handler start through lock wait and repository I/O).",
	[]float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5},
	"op",
)

func observeGuild(op string, start time.Time, err error) {
	result := "ok"
	if err != nil {
		result = "failed"
	}
	guildOps.WithLabelValues(op, result).Inc()
	guildOpDuration.WithLabelValues(op).Observe(time.Since(start).Seconds())
}
