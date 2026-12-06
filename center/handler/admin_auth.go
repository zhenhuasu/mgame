package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
	"github.com/zhenhuasu/mgame/center/middleware"
	"github.com/zhenhuasu/mgame/center/service"
)

// AdminLogin 管理员登录。
func (h *Handler) AdminLogin(c *gin.Context) {
	var in struct {
		Username string `json:"username" binding:"required"`
		Password string `json:"password" binding:"required"`
	}
	if !bind(c, &in) {
		return
	}
	res, err := h.auth.Login(c.Request.Context(), in.Username, in.Password, c.ClientIP())
	if err != nil {
		h.recordLogin(c, in.Username, "", loginFailureStatus(err), false, loginFailureReason(err))
		h.fail(c, err)
		return
	}
	h.recordLogin(c, res.Admin.Username, res.Admin.ID, http.StatusOK, true, "")
	httpx.OK(c, res)
}

func (h *Handler) recordLogin(c *gin.Context, username, adminID string, status int, success bool, message string) {
	in := service.OperationInput{
		AdminID:   adminID,
		Username:  username,
		Action:    "auth.login",
		Method:    c.Request.Method,
		Path:      c.Request.URL.Path,
		Route:     c.FullPath(),
		IP:        c.ClientIP(),
		RequestID: httpx.RequestID(c),
		Status:    status,
		Success:   success,
		Message:   message,
	}
	if err := h.audit.Record(c.Request.Context(), in); err != nil {
		h.log.Warnf("record login operation username=%q: %v", username, err)
	}
}

func loginFailureStatus(err error) int {
	switch {
	case errors.Is(err, service.ErrTooManyAttempts):
		return http.StatusTooManyRequests
	case errors.Is(err, service.ErrUnauthorized):
		return http.StatusUnauthorized
	default:
		return http.StatusInternalServerError
	}
}

func loginFailureReason(err error) string {
	switch {
	case errors.Is(err, service.ErrTooManyAttempts):
		return "too many login attempts"
	case errors.Is(err, service.ErrUnauthorized):
		return "invalid credentials or disabled account"
	default:
		return "login failed"
	}
}

// AdminMe 返回当前管理员。
func (h *Handler) AdminMe(c *gin.Context) {
	admin := middleware.CurrentAdmin(c)
	if admin == nil {
		httpx.Fail(c, http.StatusUnauthorized, "unauthorized")
		return
	}
	httpx.OK(c, admin)
}
