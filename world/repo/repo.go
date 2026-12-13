// Package repo 大地图持久化：Mongo 存稀疏动态地块与主城，Redis 存 chunk 热缓存。
package repo

import (
	"context"
	"errors"

	"github.com/zhenhuasu/mgame/world/model"
)

var (
	// ErrCityExists 表示同一角色已经创建过主城，调用方应回读已有城市。
	ErrCityExists = errors.New("city already exists")
	// ErrTileOccupied 表示目标地块已被其他城市占用。
	ErrTileOccupied = errors.New("tile already occupied")
)

// Repo 世界地图仓储接口。P1 的写入只发生在主城创建，读路径主要走 world 进程内存。
type Repo interface {
	EnsureIndexes(ctx context.Context) error
	LoadTiles(ctx context.Context, worldID int64) ([]model.Tile, error)
	LoadCities(ctx context.Context, worldID int64) ([]model.City, error)
	GetCityByRole(ctx context.Context, worldID, roleID int64) (*model.City, bool, error)
	GetTile(ctx context.Context, worldID, tileID int64) (*model.Tile, bool, error)
	InsertCity(ctx context.Context, city *model.City) error
	DeleteCity(ctx context.Context, worldID, roleID int64) error
	SaveTile(ctx context.Context, tile *model.Tile) error
	CacheTile(ctx context.Context, tile *model.Tile) error
}
