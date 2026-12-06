package repo

import (
	"context"

	"github.com/zhenhuasu/mgame/center/model"
)

// VersionRepo 客户端版本仓储。
type VersionRepo interface {
	ListVersions(ctx context.Context, platform, channel string) ([]model.ClientVersion, error)
	CurrentVersion(ctx context.Context, platform, channel string) (*model.ClientVersion, bool, error)
	VersionByID(ctx context.Context, id string) (*model.ClientVersion, bool, error)
	CreateVersion(ctx context.Context, v *model.ClientVersion) error
	UpdateVersion(ctx context.Context, v *model.ClientVersion) error
	DeleteVersion(ctx context.Context, id string) (bool, error)
}
