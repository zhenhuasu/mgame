package session

import "github.com/zhenhuasu/mgame/core/metrics"

var onlineSessions = metrics.NewGauge(
	"mgame_gate_online_sessions",
	"Current number of logged-in client sessions in this gate.",
)

func setOnlineGauge(n int) {
	onlineSessions.Set(float64(n))
}
