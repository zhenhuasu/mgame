package router

import (
	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/handler"
	"github.com/zhenhuasu/mgame/center/middleware"
	"github.com/zhenhuasu/mgame/center/service"
)

func registerAdmin(g gin.IRouter, h *handler.Handler, auth *service.Auth, audit *service.Auditor) {
	g.POST("/login", h.AdminLogin)

	secured := g.Group("")
	secured.Use(middleware.AdminAuth(auth), middleware.OperationLog(audit))
	{
		secured.GET("/me", h.AdminMe)
		secured.GET("/operation-logs", h.ListOperationLogs)

		secured.GET("/versions", h.ListVersions)
		secured.POST("/versions", h.CreateVersion)
		secured.PUT("/versions/:id", h.UpdateVersion)
		secured.DELETE("/versions/:id", h.DeleteVersion)

		secured.GET("/hot-updates", h.ListHotUpdates)
		secured.POST("/hot-updates", h.CreateHotUpdate)
		secured.PUT("/hot-updates/:id", h.UpdateHotUpdate)
		secured.DELETE("/hot-updates/:id", h.DeleteHotUpdate)

		secured.GET("/servers", h.ListServers)

		secured.GET("/activities", h.ListActivities)
		secured.POST("/activities", h.CreateActivity)
		secured.PUT("/activities/:id", h.UpdateActivity)
		secured.DELETE("/activities/:id", h.DeleteActivity)

		secured.GET("/gifts", h.ListGifts)
		secured.POST("/gifts", h.CreateGift)
		secured.PUT("/gifts/:id", h.UpdateGift)
		secured.DELETE("/gifts/:id", h.DeleteGift)
	}
}
