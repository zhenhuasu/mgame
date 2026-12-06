package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
	"github.com/zhenhuasu/mgame/center/middleware"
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
		h.fail(c, err)
		return
	}
	httpx.OK(c, res)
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
