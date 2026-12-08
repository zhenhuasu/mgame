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
	"github.com/zhenhuasu/mgame/pay/repo"
	"github.com/zhenhuasu/mgame/pay/service"
)

var log = logx.New("pay.http")

type Server struct {
	cfg config.Pay
	mgr *service.Manager
	srv *http.Server
}

func New(cfg config.Pay, mgr *service.Manager) *Server {
	s := &Server{cfg: cfg, mgr: mgr}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", ok)
	mux.HandleFunc("GET /readyz", ok)
	mux.HandleFunc("POST /api/v1/pay/apple/notifications", s.appleNotification)
	s.srv = &http.Server{Addr: cfg.HTTPListen, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	return s
}

func ok(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok"))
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
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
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
			writeJSON(w, http.StatusOK, map[string]any{"code": 0})
			return
		}
		log.Warnf("apple notification: %v", err)
		http.Error(w, "notification rejected", http.StatusBadRequest)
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
