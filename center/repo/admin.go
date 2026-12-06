package repo

import (
	"context"
	"time"

	"github.com/zhenhuasu/mgame/center/model"
)

// AdminRepo 管理员仓储。
type AdminRepo interface {
	CountAdmins(ctx context.Context) (int64, error)
	CreateAdmin(ctx context.Context, a *model.Admin) error
	AdminByUsername(ctx context.Context, username string) (*model.Admin, bool, error)
	AdminByID(ctx context.Context, id string) (*model.Admin, bool, error)
	TouchAdminLogin(ctx context.Context, id string, at time.Time) error
}
