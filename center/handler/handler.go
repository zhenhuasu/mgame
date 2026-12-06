package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
	"github.com/zhenhuasu/mgame/center/middleware"
	"github.com/zhenhuasu/mgame/center/repo"
	"github.com/zhenhuasu/mgame/center/service"
	logx "github.com/zhenhuasu/mgame/core/log"
)

// Handler 中心服 HTTP handler。
type Handler struct {
	config *service.Manager
	auth   *service.Auth
	audit  *service.Auditor
	log    *logx.Logger
}

// New 创建 handler。
func New(config *service.Manager, auth *service.Auth, audit *service.Auditor) *Handler {
	return &Handler{config: config, auth: auth, audit: audit, log: logx.New("center.handler")}
}

func (h *Handler) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrBadRequest):
		httpx.Fail(c, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrUnauthorized):
		httpx.Fail(c, http.StatusUnauthorized, "unauthorized")
	case errors.Is(err, service.ErrTooManyAttempts):
		httpx.Fail(c, http.StatusTooManyRequests, "too many login attempts")
	case errors.Is(err, repo.ErrNotFound):
		httpx.Fail(c, http.StatusNotFound, "not found")
	case errors.Is(err, repo.ErrConflict):
		httpx.Fail(c, http.StatusConflict, "conflict")
	default:
		h.log.Errorf("request failed method=%s path=%s: %v", c.Request.Method, c.Request.URL.Path, err)
		httpx.Fail(c, http.StatusInternalServerError, "internal server error")
	}
}

func bind(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		httpx.Fail(c, http.StatusBadRequest, "invalid json: "+err.Error())
		return false
	}
	return true
}

func actor(c *gin.Context) string {
	if admin := middleware.CurrentAdmin(c); admin != nil {
		return admin.Username
	}
	return ""
}

func currentVersion(c *gin.Context) string {
	if v := c.Query("version"); v != "" {
		return v
	}
	return c.Query("current_version")
}
