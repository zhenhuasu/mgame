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
	LoadWorldMeta(ctx context.Context, worldID int64) (*model.WorldMeta, bool, error)
	SaveWorldMeta(ctx context.Context, meta *model.WorldMeta) error
	LoadTiles(ctx context.Context, worldID int64) ([]model.Tile, error)
	LoadCities(ctx context.Context, worldID int64) ([]model.City, error)
	GetCityByRole(ctx context.Context, worldID, roleID int64) (*model.City, bool, error)
	UpdateCityGuild(ctx context.Context, worldID, roleID, guildID int64) error
	GetTile(ctx context.Context, worldID, tileID int64) (*model.Tile, bool, error)
	InsertCity(ctx context.Context, city *model.City) error
	DeleteCity(ctx context.Context, worldID, roleID int64) error
	SaveTile(ctx context.Context, tile *model.Tile) error
	SaveTiles(ctx context.Context, tiles []*model.Tile) error
	CacheTile(ctx context.Context, tile *model.Tile) error
	CacheTiles(ctx context.Context, tiles []*model.Tile) error

	NextID(ctx context.Context, worldID int64, kind string) (int64, error)
	LoadActiveMarches(ctx context.Context, worldID int64) ([]model.March, error)
	SaveMarch(ctx context.Context, march *model.March) error
	CacheMarch(ctx context.Context, march *model.March) error
	DeleteMarchCache(ctx context.Context, worldID, marchID int64) error
	LoadActiveRallies(ctx context.Context, worldID int64) ([]model.Rally, error)
	GetRally(ctx context.Context, worldID, rallyID int64) (*model.Rally, bool, error)
	SaveRally(ctx context.Context, rally *model.Rally) error
	DeleteRally(ctx context.Context, worldID, rallyID int64) error
	LoadActiveBattles(ctx context.Context, worldID int64) ([]model.Battle, error)
	GetBattle(ctx context.Context, worldID, battleID int64) (*model.Battle, bool, error)
	SaveBattle(ctx context.Context, battle *model.Battle) error
	CacheBattle(ctx context.Context, battle *model.Battle) error
	DeleteBattleCache(ctx context.Context, worldID, battleID int64) error
	SaveBattleCommand(ctx context.Context, cmd *model.BattleCommand) error
	LoadBattleCommands(ctx context.Context, battleID int64) ([]model.BattleCommand, error)
	SaveBattleReplayFrame(ctx context.Context, frame *model.BattleReplayFrame) error
	LoadBattleReplayFrames(ctx context.Context, battleID int64, fromTick, limit int32) ([]model.BattleReplayFrame, error)
	SaveOutbox(ctx context.Context, event *model.OutboxEvent) error
	ListOutbox(ctx context.Context, worldID int64, limit int) ([]model.OutboxEvent, error)
	AckOutbox(ctx context.Context, eventID int64) error
	MarkOutboxAttempt(ctx context.Context, eventID int64, attempts int32, nextRetryAtMS int64) error
	MarkOutboxDead(ctx context.Context, eventID int64, reason string) error
}
