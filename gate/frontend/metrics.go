package frontend

import "github.com/zhenhuasu/mgame/core/metrics"

var (
	gateLogins = metrics.NewCounterVec(
		"mgame_gate_logins_total",
		"Total number of client login attempts.",
		"result",
	)
	gateForwards = metrics.NewCounterVec(
		"mgame_gate_forward_total",
		"Total number of client-to-game forwards.",
		"result",
	)
	gateRankQueries = metrics.NewCounterVec(
		"mgame_gate_rank_queries_total",
		"Total number of rank list.md queries.",
		"result",
	)
	gateBroadcasts = metrics.NewCounterVec(
		"mgame_gate_broadcast_total",
		"Total number of client-triggered broadcasts.",
		"scope",
	)
)
