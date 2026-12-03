package handler

import "github.com/zhenhuasu/mgame/core/metrics"

var guildOps = metrics.NewCounterVec(
	"mgame_guild_ops_total",
	"Total number of guild operations.",
	"op", "result",
)

func observeGuild(op string, err error) {
	result := "ok"
	if err != nil {
		result = "failed"
	}
	guildOps.WithLabelValues(op, result).Inc()
}
