package cache

import (
	"context"

	"github.com/zhenhuasu/mgame/center/model"
)

func (c *Repo) CreateOperationLog(ctx context.Context, l *model.OperationLog) error {
	return c.inner.CreateOperationLog(ctx, l)
}

func (c *Repo) ListOperationLogs(ctx context.Context, q model.OperationLogQuery) (model.OperationLogPage, error) {
	return c.inner.ListOperationLogs(ctx, q)
}
