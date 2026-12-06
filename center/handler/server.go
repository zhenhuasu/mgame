package handler

import (
	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
)

// ListServers 管理端只读服务器列表（按 serverId 分组展示 gate 实例）。
func (h *Handler) ListServers(c *gin.Context) {
	httpx.OK(c, h.config.ListServers())
}
