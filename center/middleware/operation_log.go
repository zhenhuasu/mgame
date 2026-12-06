package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/zhenhuasu/mgame/center/httpx"
	"github.com/zhenhuasu/mgame/center/service"
	logx "github.com/zhenhuasu/mgame/core/log"
)

// OperationRecorder 操作日志写入接口。
type OperationRecorder interface {
	Record(ctx context.Context, in service.OperationInput) error
}

var operationLog = logx.New("center.audit")

// OperationLog 记录已鉴权后台的写操作；查询类 GET 不记录。
func OperationLog(rec OperationRecorder) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if !shouldRecordOperation(c.Request.Method) {
			return
		}
		admin := CurrentAdmin(c)
		in := service.OperationInput{
			Action:    operationAction(c.Request.Method, c.FullPath(), c.Request.URL.Path),
			Method:    c.Request.Method,
			Path:      c.Request.URL.Path,
			Route:     c.FullPath(),
			TargetID:  c.Param("id"),
			IP:        c.ClientIP(),
			RequestID: httpx.RequestID(c),
			Status:    c.Writer.Status(),
			Success:   c.Writer.Status() < http.StatusBadRequest,
		}
		if in.Status == 0 {
			in.Status = http.StatusOK
		}
		if admin != nil {
			in.AdminID = admin.ID
			in.Username = admin.Username
		}
		if err := rec.Record(c.Request.Context(), in); err != nil {
			operationLog.Warnf("record operation action=%s path=%s: %v", in.Action, in.Path, err)
		}
	}
}

func shouldRecordOperation(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func operationAction(method, route, path string) string {
	target := route
	if target == "" {
		target = path
	}
	target = strings.TrimPrefix(target, "/api/v1/admin/")
	resource := strings.SplitN(target, "/", 2)[0]
	switch resource {
	case "versions":
		resource = "version"
	case "hot-updates":
		resource = "hotupdate"
	case "activities":
		resource = "activity"
	case "gifts":
		resource = "gift"
	case "operation-logs":
		resource = "operationlog"
	case "servers":
		resource = "server"
	case "":
		resource = "admin"
	}
	verb := strings.ToLower(method)
	switch method {
	case http.MethodPost:
		verb = "create"
	case http.MethodPut, http.MethodPatch:
		verb = "update"
	case http.MethodDelete:
		verb = "delete"
	}
	return resource + "." + verb
}
