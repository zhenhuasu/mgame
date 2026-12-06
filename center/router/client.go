package router

import (
	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/handler"
)

func registerClient(g gin.IRouter, h *handler.Handler) {
	g.GET("/bootstrap", h.ClientBootstrap)
	g.GET("/version", h.ClientVersion)
	g.GET("/hot-update", h.ClientHotUpdate)
	g.GET("/servers", h.ClientServers)
}
