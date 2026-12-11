package nats

import (
	"time"

	"github.com/zhenhuasu/mgame/core/metrics"
)

var (
	mqUp = metrics.NewGaugeVec(
		"mgame_mq_up",
		"Whether the NATS connection is ready.",
		"endpoint",
	)
	mqConnectTotal = metrics.NewCounterVec(
		"mgame_mq_connect_total",
		"Total number of NATS connection attempts.",
		"endpoint", "result",
	)
	mqReconnectTotal = metrics.NewCounterVec(
		"mgame_mq_reconnect_total",
		"Total number of NATS reconnects.",
		"endpoint",
	)
	mqPublishTotal = metrics.NewCounterVec(
		"mgame_mq_publish_total",
		"Total number of MQ publish attempts.",
		"subject", "result",
	)
	mqPublishDuration = metrics.NewHistogramVec(
		"mgame_mq_publish_duration_seconds",
		"MQ publish duration in seconds.",
		[]float64{.0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
		"subject",
	)
	mqConsumeTotal = metrics.NewCounterVec(
		"mgame_mq_consume_total",
		"Total number of MQ consume attempts.",
		"subject", "consumer", "result",
	)
	mqRequestTotal = metrics.NewCounterVec(
		"mgame_mq_request_total",
		"Total number of MQ request attempts.",
		"subject", "result",
	)
	mqRequestDuration = metrics.NewHistogramVec(
		"mgame_mq_request_duration_seconds",
		"MQ request duration in seconds.",
		[]float64{.0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
		"subject",
	)
)

func observePublish(subject string, start time.Time, err error) {
	result := "ok"
	if err != nil {
		result = "error"
	}
	mqPublishTotal.WithLabelValues(subject, result).Inc()
	mqPublishDuration.WithLabelValues(subject).Observe(time.Since(start).Seconds())
}

func observeRequest(subject string, start time.Time, err error) {
	result := "ok"
	if err != nil {
		result = "error"
	}
	mqRequestTotal.WithLabelValues(subject, result).Inc()
	mqRequestDuration.WithLabelValues(subject).Observe(time.Since(start).Seconds())
}

func observeConsume(subject, consumer string, err error) {
	result := "ok"
	if err != nil {
		result = "error"
	}
	mqConsumeTotal.WithLabelValues(subject, consumer, result).Inc()
}
