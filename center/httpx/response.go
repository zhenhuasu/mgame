package httpx

import "github.com/gin-gonic/gin"

const (
	// ContextRequestID 请求 ID 在 gin.Context 中的键。
	ContextRequestID = "request_id"
	// ContextAdmin 当前管理员在 gin.Context 中的键。
	ContextAdmin = "admin"
)

// Envelope 统一 HTTP 响应。
type Envelope struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
	Data      any    `json:"data,omitempty"`
}

// RequestID 返回当前请求 ID。
func RequestID(c *gin.Context) string {
	return c.GetString(ContextRequestID)
}

// OK 返回成功响应。
func OK(c *gin.Context, data any) {
	c.JSON(200, Envelope{Code: 0, Message: "ok", RequestID: RequestID(c), Data: data})
}

// Fail 返回错误响应。
func Fail(c *gin.Context, status int, message string) {
	c.JSON(status, Envelope{Code: status, Message: message, RequestID: RequestID(c)})
}

// Abort 返回错误响应并终止后续 handler。
func Abort(c *gin.Context, status int, message string) {
	Fail(c, status, message)
	c.Abort()
}
