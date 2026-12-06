package repo

import (
	"context"

	"github.com/zhenhuasu/mgame/center/model"
)

// OperationLogRepo 后台操作日志仓储。
type OperationLogRepo interface {
	CreateOperationLog(ctx context.Context, l *model.OperationLog) error
	ListOperationLogs(ctx context.Context, q model.OperationLogQuery) (model.OperationLogPage, error)
}
