package nats

import (
	"strings"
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
	mqDeadLetterTotal = metrics.NewCounterVec(
		"mgame_mq_dead_letter_total",
		"Total number of MQ messages sent to the dead-letter subject.",
		"subject",
	)
)

// subjectLabel 将具体 subject 归一到低基数类别，避免 roleID 等业务标识进入 Prometheus label。
func subjectLabel(subject string) string {
	switch {
	case strings.HasSuffix(subject, ".rpc"):
		return "rpc"
	case strings.HasSuffix(subject, ".push"):
		return "push"
	case strings.HasSuffix(subject, ".guilddlq"):
		return "guild_dlq"
	case strings.Contains(subject, ".guild."):
		return "guild_sync"
	default:
		return "other"
	}
}

func observePublish(subject string, start time.Time, err error) {
	result := "ok"
	if err != nil {
		result = "error"
	}
	label := subjectLabel(subject)
	mqPublishTotal.WithLabelValues(label, result).Inc()
	mqPublishDuration.WithLabelValues(label).Observe(time.Since(start).Seconds())
}

func observeRequest(subject string, start time.Time, err error) {
	result := "ok"
	if err != nil {
		result = "error"
	}
	label := subjectLabel(subject)
	mqRequestTotal.WithLabelValues(label, result).Inc()
	mqRequestDuration.WithLabelValues(label).Observe(time.Since(start).Seconds())
}

func observeConsume(subject, consumer string, err error) {
	result := "ok"
	if err != nil {
		result = "error"
	}
	mqConsumeTotal.WithLabelValues(subjectLabel(subject), consumerKind(consumer), result).Inc()
}

// consumerKind 去掉 server 后缀等可变部分，仅保留消费类型；普通订阅直接使用固定类别。
func consumerKind(consumer string) string {
	switch {
	case strings.Contains(consumer, "chat_guild_sync"):
		return "chat_guild_sync"
	case consumer == "":
		return "ephemeral"
	default:
		return "durable"
	}
}

func observeDeadLetter(subject string) {
	mqDeadLetterTotal.WithLabelValues(subjectLabel(subject)).Inc()
}
