package router

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/handler"
	"github.com/zhenhuasu/mgame/center/httpx"
	"github.com/zhenhuasu/mgame/center/middleware"
	"github.com/zhenhuasu/mgame/center/service"
	"github.com/zhenhuasu/mgame/center/webui"
	"github.com/zhenhuasu/mgame/config"
	logx "github.com/zhenhuasu/mgame/core/log"
)

// New 构建中心服 gin 引擎。
func New(cfg *config.Center, h *handler.Handler, auth *service.Auth, audit *service.Auditor, ready func(context.Context) error) *gin.Engine {
	gin.SetMode(cfg.Mode)
	r := gin.New()
	r.HandleMethodNotAllowed = true
	r.RedirectTrailingSlash = false
	if err := r.SetTrustedProxies(nil); err != nil {
		logx.New("center.router").Warnf("set trusted proxies: %v", err)
	}
	r.Use(
		middleware.RequestID(),
		middleware.Recovery(logx.New("center.http")),
		middleware.CORS(cfg.CORS.Origins()),
		middleware.BodyLimit(cfg.HTTP.MaxBodyBytes),
	)

	registerHealth(r, ready)

	api := r.Group("/api/v1")
	registerClient(api.Group("/client"), h)
	registerAdmin(api.Group("/admin"), h, auth, audit)

	ui := webui.Handler()
	r.NoRoute(func(c *gin.Context) {
		if servesWebUI(c.Request) {
			ui.ServeHTTP(c.Writer, c.Request)
			return
		}
		httpx.Fail(c, http.StatusNotFound, "not found")
	})
	r.NoMethod(func(c *gin.Context) {
		httpx.Fail(c, http.StatusMethodNotAllowed, "method not allowed")
	})
	return r
}

func servesWebUI(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	return r.URL.Path != "/api" && !strings.HasPrefix(r.URL.Path, "/api/")
}
