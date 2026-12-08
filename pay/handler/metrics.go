package handler

import "github.com/zhenhuasu/mgame/core/metrics"

var (
	payRequests = metrics.NewCounterVec(
		"mgame_pay_requests_total",
		"Total number of pay service requests.",
		"op", "result",
	)
	payDeliveries = metrics.NewCounterVec(
		"mgame_pay_deliveries_total",
		"Total number of pay delivery acknowledgements.",
		"result",
	)
)
