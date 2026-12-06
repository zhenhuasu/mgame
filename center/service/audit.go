package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zhenhuasu/mgame/center/model"
	"github.com/zhenhuasu/mgame/center/repo"
)

const (
	operationLogWriteTimeout = 2 * time.Second
	operationLogDefaultPage  = 20
	operationLogMaxPage      = 100
)

// OperationInput 一次后台操作日志写入。
type OperationInput struct {
	AdminID   string
	Username  string
	Action    string
	Method    string
	Path      string
	Route     string
	TargetID  string
	IP        string
	RequestID string
	Status    int
	Success   bool
	Message   string
}

// Auditor 后台操作审计：写入与分页查询。
type Auditor struct {
	repo repo.Repo
	now  func() time.Time
}

// NewAuditor 创建操作审计服务。
func NewAuditor(r repo.Repo) *Auditor {
	return &Auditor{repo: r, now: time.Now}
}

// Record 写入一条操作日志；调用方不因审计失败阻断业务。
func (a *Auditor) Record(ctx context.Context, in OperationInput) error {
	in.Action = strings.TrimSpace(in.Action)
	if in.Action == "" {
		return nil
	}
	entry := &model.OperationLog{
		AdminID:   strings.TrimSpace(in.AdminID),
		Username:  strings.TrimSpace(in.Username),
		Action:    in.Action,
		Method:    strings.TrimSpace(in.Method),
		Path:      strings.TrimSpace(in.Path),
		Route:     strings.TrimSpace(in.Route),
		TargetID:  strings.TrimSpace(in.TargetID),
		IP:        strings.TrimSpace(in.IP),
		RequestID: strings.TrimSpace(in.RequestID),
		Status:    in.Status,
		Success:   in.Success,
		Message:   strings.TrimSpace(in.Message),
		CreatedAt: a.now().UTC(),
	}
	if ctx == nil {
		ctx = context.Background()
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), operationLogWriteTimeout)
	defer cancel()
	return a.repo.CreateOperationLog(writeCtx, entry)
}

// List 分页查询操作日志。
func (a *Auditor) List(ctx context.Context, q model.OperationLogQuery) (model.OperationLogPage, error) {
	q.Username = strings.TrimSpace(q.Username)
	q.Action = strings.TrimSpace(q.Action)
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = operationLogDefaultPage
	}
	if q.PageSize > operationLogMaxPage {
		q.PageSize = operationLogMaxPage
	}
	if q.From != nil && q.To != nil && q.From.After(*q.To) {
		return model.OperationLogPage{}, fmt.Errorf("%w: from must not be after to", ErrBadRequest)
	}
	return a.repo.ListOperationLogs(ctx, q)
}
