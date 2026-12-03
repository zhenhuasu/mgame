// Package metrics 提供各服务共用的 Prometheus 指标注册、HTTP 暴露与生命周期管理。
package metrics

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	logx "github.com/zhenhuasu/mgame/core/log"
)

var log = logx.New("metrics")

// Options 指标服务配置
type Options struct {
	// Enabled 是否启动 HTTP 指标端点
	Enabled bool
	// Listen 指标监听地址，如 0.0.0.0:9101
	Listen string
	// Path 指标路径，空 = /metrics
	Path string
	// Version 服务版本，写入 mgame_build_info
	Version string
}

var (
	registry = prometheus.NewRegistry()

	registerOnce sync.Once
	serverMu     sync.Mutex
	server       *http.Server
	handler      http.Handler
)

// Init 注册基础指标并按需启动指标 HTTP server。
// 端口占用等监听错误会直接返回，调用方应 fail-fast。
func Init(opt Options) error {
	if opt.Path == "" {
		opt.Path = "/metrics"
	}
	if opt.Path[0] != '/' {
		opt.Path = "/" + opt.Path
	}
	if opt.Version == "" {
		opt.Version = "dev"
	}

	ensureBase(opt.Version)

	if !opt.Enabled {
		return nil
	}
	if opt.Listen == "" {
		return errors.New("metrics.listen required when metrics.enabled=true")
	}

	serverMu.Lock()
	defer serverMu.Unlock()
	if server != nil {
		return nil
	}

	ln, err := net.Listen("tcp", opt.Listen)
	if err != nil {
		return fmt.Errorf("listen metrics %s: %w", opt.Listen, err)
	}

	mux := http.NewServeMux()
	mux.Handle(opt.Path, handler)
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	server = srv

	go func() {
		log.Infof("metrics listening addr=%s path=%s", ln.Addr(), opt.Path)
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Errorf("metrics serve addr=%s: %v", ln.Addr(), err)
		}
	}()
	return nil
}

// Close 优雅关闭指标 HTTP server；未启动时安全返回。
func Close(ctx context.Context) error {
	serverMu.Lock()
	srv := server
	server = nil
	serverMu.Unlock()
	if srv == nil {
		return nil
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
	}
	err := srv.Shutdown(ctx)
	if err != nil {
		log.Warnf("metrics shutdown: %v", err)
	}
	return err
}

// Handler 返回指标 HTTP handler（未初始化时也可用）。
func Handler() http.Handler {
	ensureBase("dev")
	return handler
}

func ensureBase(version string) {
	registerOnce.Do(func() {
		registry.MustRegister(
			collectors.NewGoCollector(),
			collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		)
		buildInfo := prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "mgame_build_info",
			Help: "Build information for the mgame service.",
		}, []string{"version", "go_version"})
		buildInfo.WithLabelValues(version, runtime.Version()).Set(1)
		registry.MustRegister(buildInfo)

		handler = promhttp.HandlerFor(registry, promhttp.HandlerOpts{
			EnableOpenMetrics: true,
		})
	})
}

// Registry 返回指标注册表。
func Registry() *prometheus.Registry {
	return registry
}

// NewCounter 创建并注册 Counter。
func NewCounter(name, help string) prometheus.Counter {
	c := prometheus.NewCounter(prometheus.CounterOpts{Name: name, Help: help})
	registry.MustRegister(c)
	return c
}

// NewGauge 创建并注册 Gauge。
func NewGauge(name, help string) prometheus.Gauge {
	g := prometheus.NewGauge(prometheus.GaugeOpts{Name: name, Help: help})
	registry.MustRegister(g)
	return g
}

// NewCounterVec 创建并注册 CounterVec。
func NewCounterVec(name, help string, labels ...string) *prometheus.CounterVec {
	c := prometheus.NewCounterVec(prometheus.CounterOpts{Name: name, Help: help}, labels)
	registry.MustRegister(c)
	return c
}

// NewGaugeVec 创建并注册 GaugeVec。
func NewGaugeVec(name, help string, labels ...string) *prometheus.GaugeVec {
	g := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: name, Help: help}, labels)
	registry.MustRegister(g)
	return g
}

// NewHistogramVec 创建并注册 HistogramVec；buckets 为 nil 时使用默认业务耗时桶。
func NewHistogramVec(name, help string, buckets []float64, labels ...string) *prometheus.HistogramVec {
	if buckets == nil {
		buckets = prometheus.DefBuckets
	}
	h := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    name,
		Help:    help,
		Buckets: buckets,
	}, labels)
	registry.MustRegister(h)
	return h
}
