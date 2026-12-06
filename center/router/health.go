package router

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
)

func registerHealth(r gin.IRouter, ready func(context.Context) error) {
	r.GET("/healthz", func(c *gin.Context) {
		httpx.OK(c, gin.H{"status": "ok"})
	})
	r.GET("/readyz", func(c *gin.Context) {
		if ready != nil {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()
			if err := ready(ctx); err != nil {
				httpx.Fail(c, http.StatusServiceUnavailable, "not ready")
				return
			}
		}
		httpx.OK(c, gin.H{"status": "ready"})
	})
}
