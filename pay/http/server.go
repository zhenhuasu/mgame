// Package http 支付 HTTP 回调与健康检查。
package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/pay/provider"
	"github.com/zhenhuasu/mgame/pay/repo"
	"github.com/zhenhuasu/mgame/pay/service"
)

var log = logx.New("pay.http")

type ReadyFunc func(context.Context) error

type Server struct {
	cfg   config.Pay
	mgr   *service.Manager
	ready ReadyFunc
	srv   *http.Server
}

// New 创建 HTTP 服务；ready 可选，用于 /readyz 检查依赖。
func New(cfg config.Pay, mgr *service.Manager, ready ...ReadyFunc) *Server {
	s := &Server{cfg: cfg, mgr: mgr}
	if len(ready) > 0 {
		s.ready = ready[0]
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", ok)
	mux.HandleFunc("GET /readyz", s.readyz)
	mux.HandleFunc("POST /api/v1/pay/apple/notifications", s.appleNotification)
	s.srv = &http.Server{
		Addr:              cfg.HTTPListen,
		Handler:           mux,
		ReadHeaderTimeout: time.Duration(cfg.HTTP.ReadHeaderTimeoutSeconds) * time.Second,
		ReadTimeout:       time.Duration(cfg.HTTP.ReadTimeoutSeconds) * time.Second,
		WriteTimeout:      time.Duration(cfg.HTTP.WriteTimeoutSeconds) * time.Second,
		IdleTimeout:       time.Duration(cfg.HTTP.IdleTimeoutSeconds) * time.Second,
	}
	return s
}

func ok(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok"))
}

func (s *Server) readyz(w http.ResponseWriter, r *http.Request) {
	if s.ready == nil {
		ok(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.ready(ctx); err != nil {
		log.Warnf("pay readiness failed: %v", err)
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return
	}
	ok(w, r)
}

func (s *Server) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.HTTPListen)
	if err != nil {
		return err
	}
	go func() {
		log.Infof("pay http listening %s", s.cfg.HTTPListen)
		if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Errorf("pay http serve: %v", err)
		}
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.srv.Shutdown(shutdownCtx)
	}()
	return nil
}

type appleNotificationReq struct {
	SignedPayload string `json:"signedPayload"`
}

func (s *Server) appleNotification(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.Apple.NotificationEnabled {
		http.Error(w, "notifications disabled", http.StatusNotFound)
		return
	}
	limit := s.cfg.HTTP.MaxBodyBytes
	if limit <= 0 {
		limit = 2 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	var req appleNotificationReq
	if err := json.Unmarshal(raw, &req); err != nil || req.SignedPayload == "" {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	o, err := s.mgr.HandleAppleNotification(r.Context(), req.SignedPayload)
	if err != nil {
		if errors.Is(err, repo.ErrOrderNotFound) {
			// Apple 会重试非 2xx；订单尚未落库时返回 200，避免无意义重放。
			writeJSON(w, http.StatusOK, map[string]any{"code": 0})
			return
		}
		log.Warnf("apple notification: %v", err)
		if errors.Is(err, provider.ErrProviderRejected) ||
			errors.Is(err, provider.ErrInvalidReceipt) ||
			errors.Is(err, service.ErrRequestInvalid) {
			http.Error(w, "notification rejected", http.StatusBadRequest)
			return
		}
		// 校验/持久化过程中未分类的错误按瞬态处理，让 Apple 重试。
		http.Error(w, "notification temporarily unavailable", http.StatusInternalServerError)
		return
	}
	log.Infof("apple notification order=%d status=%d", o.OrderID, o.Status)
	writeJSON(w, http.StatusOK, map[string]any{"code": 0})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
