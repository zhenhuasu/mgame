package model

import "time"

// OperationLog 后台操作审计日志。
type OperationLog struct {
	ID        string    `bson:"_id" json:"id"`
	AdminID   string    `bson:"admin_id,omitempty" json:"admin_id,omitempty"`
	Username  string    `bson:"username,omitempty" json:"username,omitempty"`
	Action    string    `bson:"action" json:"action"`
	Method    string    `bson:"method" json:"method"`
	Path      string    `bson:"path" json:"path"`
	Route     string    `bson:"route,omitempty" json:"route,omitempty"`
	TargetID  string    `bson:"target_id,omitempty" json:"target_id,omitempty"`
	IP        string    `bson:"ip" json:"ip"`
	RequestID string    `bson:"request_id,omitempty" json:"request_id,omitempty"`
	Status    int       `bson:"status" json:"status"`
	Success   bool      `bson:"success" json:"success"`
	Message   string    `bson:"message,omitempty" json:"message,omitempty"`
	CreatedAt time.Time `bson:"created_at" json:"created_at"`
}

// OperationLogQuery 操作日志查询条件。
type OperationLogQuery struct {
	Username string
	Action   string
	From     *time.Time
	To       *time.Time
	Success  *bool
	Page     int
	PageSize int
}

// OperationLogPage 操作日志分页结果。
type OperationLogPage struct {
	Items    []OperationLog `json:"items"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}
