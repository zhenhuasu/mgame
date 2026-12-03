package net

import (
	"sync"
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/metrics"
)

var (
	connectionMetricsOnce sync.Once

	dispatchTotal = metrics.NewCounterVec(
		"mgame_dispatch_total",
		"Total number of dispatched events.",
		"msg", "kind", "result",
	)
	dispatchDuration = metrics.NewHistogramVec(
		"mgame_dispatch_duration_seconds",
		"Dispatch handling duration in seconds.",
		[]float64{.0001, .00025, .0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
		"msg", "kind", "result",
	)
	connectionsTotal = metrics.NewCounterVec(
		"mgame_connections_total",
		"Total number of accepted or connected sessions.",
		"peer_type",
	)
	connectionsActive = metrics.NewGaugeVec(
		"mgame_connections_active",
		"Current number of active sessions.",
		"peer_type",
	)
)

func registerConnectionMetrics() {
	connectionMetricsOnce.Do(func() {
		Register("SessionAccepted", trackConnectionOpen)
		Register("SessionConnected", trackConnectionOpen)
		Register("SessionClosed", trackConnectionClose)
	})
}

func trackConnectionOpen(ev cellnet.Event) {
	peerType := peerTypeOf(ev)
	connectionsTotal.WithLabelValues(peerType).Inc()
	connectionsActive.WithLabelValues(peerType).Inc()
}

func trackConnectionClose(ev cellnet.Event) {
	connectionsActive.WithLabelValues(peerTypeOf(ev)).Dec()
}

func peerTypeOf(ev cellnet.Event) string {
	if ev == nil || ev.Session() == nil || ev.Session().Peer() == nil {
		return "unknown"
	}
	if t := ev.Session().Peer().TypeName(); t != "" {
		return t
	}
	return "unknown"
}

func observeDispatch(msg, kind, result string, start time.Time) {
	dispatchTotal.WithLabelValues(msg, kind, result).Inc()
	dispatchDuration.WithLabelValues(msg, kind, result).Observe(time.Since(start).Seconds())
}
