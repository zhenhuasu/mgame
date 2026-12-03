package metrics

import (
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// BackendMetrics 后端连接通用指标（gate/game 共用同一注册表）。
type BackendMetrics struct {
	up       *prometheus.GaugeVec
	connects *prometheus.CounterVec
	send     *prometheus.CounterVec
	rpc      *prometheus.HistogramVec
}

var (
	backendOnce sync.Once
	backends    *BackendMetrics
)

// Backends 返回后端连接通用指标。
func Backends() *BackendMetrics {
	backendOnce.Do(func() {
		backends = &BackendMetrics{
			up: prometheus.NewGaugeVec(prometheus.GaugeOpts{
				Name: "mgame_backend_up",
				Help: "Whether a backend instance is connected and ready.",
			}, []string{"backend", "addr"}),
			connects: prometheus.NewCounterVec(prometheus.CounterOpts{
				Name: "mgame_backend_connect_total",
				Help: "Total number of backend connection events.",
			}, []string{"backend"}),
			send: prometheus.NewCounterVec(prometheus.CounterOpts{
				Name: "mgame_backend_send_total",
				Help: "Total number of backend send attempts.",
			}, []string{"backend", "op", "result"}),
			rpc: prometheus.NewHistogramVec(prometheus.HistogramOpts{
				Name:    "mgame_backend_rpc_duration_seconds",
				Help:    "Backend RPC duration in seconds.",
				Buckets: []float64{.0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
			}, []string{"backend", "method"}),
		}
		registry.MustRegister(backends.up, backends.connects, backends.send, backends.rpc)
	})
	return backends
}

// SetUp 更新后端实例就绪状态。
func (b *BackendMetrics) SetUp(backend, addr string, up bool) {
	v := 0.0
	if up {
		v = 1
	}
	b.up.WithLabelValues(backend, addr).Set(v)
}

// Connect 记录一次后端连接建立。
func (b *BackendMetrics) Connect(backend string) {
	b.connects.WithLabelValues(backend).Inc()
}

// Send 记录一次后端发送尝试。
func (b *BackendMetrics) Send(backend, op, result string) {
	b.send.WithLabelValues(backend, op, result).Inc()
}

// ObserveRPC 记录一次后端 RPC 耗时。
func (b *BackendMetrics) ObserveRPC(backend, method string, d time.Duration) {
	b.rpc.WithLabelValues(backend, method).Observe(d.Seconds())
}

// DeleteAddr 移除已下线后端实例的 up 序列。
func (b *BackendMetrics) DeleteAddr(backend, addr string) {
	b.up.DeleteLabelValues(backend, addr)
}
