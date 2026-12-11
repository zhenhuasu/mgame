package service

import (
	"time"

	"github.com/zhenhuasu/mgame/core/metrics"
)

var (
	payDeliveryTotal = metrics.NewCounterVec(
		"mgame_pay_delivery_total",
		"Total number of payment delivery outcomes.",
		"result",
	)
	payDeliveryPersistFailures = metrics.NewCounter(
		"mgame_pay_delivery_persist_failures_total",
		"Total number of failed attempts to persist a final delivery state.",
	)
	payDeliveryPendingFinalizations = metrics.NewGauge(
		"mgame_pay_delivery_pending_finalizations",
		"Number of delivery attempts waiting to persist a final state.",
	)
	payDeliveryRecovered = metrics.NewCounter(
		"mgame_pay_delivery_recovered_total",
		"Total number of stale delivering orders recovered to paid.",
	)
	payDeliveryExhausted = metrics.NewCounter(
		"mgame_pay_delivery_exhausted_total",
		"Total number of orders moved to delivery_failed.",
	)
	payProviderVerifySeconds = metrics.NewHistogramVec(
		"mgame_pay_provider_verify_seconds",
		"Payment provider receipt verification duration.",
		nil,
		"platform", "result",
	)
	payAppleNotifications = metrics.NewCounterVec(
		"mgame_pay_apple_notification_total",
		"Total number of Apple server notifications.",
		"type", "result",
	)
)

func setPendingFinalizations(n int) {
	payDeliveryPendingFinalizations.Set(float64(n))
}

func observeProviderVerify(platform, result string, start time.Time) {
	payProviderVerifySeconds.WithLabelValues(platform, result).Observe(time.Since(start).Seconds())
}
