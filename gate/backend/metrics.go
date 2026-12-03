package backend

import "github.com/zhenhuasu/mgame/core/metrics"

var loginAcks = metrics.NewCounterVec(
	"mgame_gate_login_ack_total",
	"Total number of login acknowledgements returned by game.",
	"result",
)
