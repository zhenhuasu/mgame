// Package repo 中心服仓储接口定义；具体实现见 mongo/cache 子包。
package repo

import (
	"context"
	"errors"
)

var (
	// ErrNotFound 目标文档不存在。
	ErrNotFound = errors.New("not found")
	// ErrConflict 唯一键冲突（账号、平台渠道、活动、礼包码等）。
	ErrConflict = errors.New("conflict")
)

// Repo 中心服仓储接口。管理端读写直连 Mongo，公开读由缓存装饰器包装。
type Repo interface {
	EnsureIndexes(ctx context.Context) error

	AdminRepo
	VersionRepo
	HotUpdateRepo
	ActivityRepo
	GiftRepo
	OperationLogRepo
}
