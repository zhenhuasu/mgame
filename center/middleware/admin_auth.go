package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
	"github.com/zhenhuasu/mgame/center/model"
	"github.com/zhenhuasu/mgame/center/service"
)

// AdminAuth 校验管理员 Bearer Token。
func AdminAuth(auth *service.Auth) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := strings.TrimSpace(c.GetHeader("Authorization"))
		parts := strings.SplitN(header, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
			httpx.Abort(c, http.StatusUnauthorized, "unauthorized")
			return
		}
		admin, err := auth.Authenticate(c.Request.Context(), parts[1])
		if err != nil {
			if errors.Is(err, service.ErrUnauthorized) {
				httpx.Abort(c, http.StatusUnauthorized, "unauthorized")
				return
			}
			httpx.Abort(c, http.StatusInternalServerError, "internal server error")
			return
		}
		c.Set(httpx.ContextAdmin, admin)
		c.Next()
	}
}

// CurrentAdmin 返回当前管理员。
func CurrentAdmin(c *gin.Context) *model.Admin {
	v, ok := c.Get(httpx.ContextAdmin)
	if !ok {
		return nil
	}
	admin, _ := v.(*model.Admin)
	return admin
}
