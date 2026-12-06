package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
)

// ClientBootstrap 返回版本、热更、服务器聚合信息。
func (h *Handler) ClientBootstrap(c *gin.Context) {
	out, err := h.config.ClientBootstrap(c.Request.Context(), c.Query("platform"), c.Query("channel"), currentVersion(c), c.ClientIP())
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, out)
}

// ClientVersion 返回版本检查信息。
func (h *Handler) ClientVersion(c *gin.Context) {
	out, err := h.config.ClientVersion(c.Request.Context(), c.Query("platform"), c.Query("channel"), currentVersion(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, out)
}

// ClientHotUpdate 返回热更配置。
func (h *Handler) ClientHotUpdate(c *gin.Context) {
	out, err := h.config.ClientHotUpdate(c.Request.Context(), c.Query("platform"), c.Query("channel"), currentVersion(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	httpx.OK(c, out)
}

// ClientServers 返回服务器列表。
func (h *Handler) ClientServers(c *gin.Context) {
	httpx.OK(c, h.config.ClientServers(c.ClientIP()))
}
