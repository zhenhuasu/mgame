package middleware

import (
	"net/http"
	"runtime/debug"

	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
	logx "github.com/zhenhuasu/mgame/core/log"
)

// Recovery 捕获 panic 并返回统一错误响应。
func Recovery(log *logx.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				log.Errorf("panic recovered panic=%v stack=%s", r, string(debug.Stack()))
				httpx.Abort(c, http.StatusInternalServerError, "internal server error")
			}
		}()
		c.Next()
	}
}
