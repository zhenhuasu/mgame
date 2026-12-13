package repo

import (
	"context"
	"fmt"
	"strconv"

	goredis "github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	coreredis "github.com/zhenhuasu/mgame/core/redis"
	"github.com/zhenhuasu/mgame/world/model"
)

const (
	tileCollection = "world_tiles"
	cityCollection = "world_cities"
)

// Mongo 是 Repo 的 Mongo + Redis 实现。
type Mongo struct {
	db     *mongodrv.Database
	tiles  *mongodrv.Collection
	cities *mongodrv.Collection
	kv     *coreredis.Client
}

// NewMongo 创建世界地图仓储。
func NewMongo(db *mongodrv.Database, kv *coreredis.Client) *Mongo {
	return &Mongo{
		db:     db,
		tiles:  db.Collection(tileCollection),
		cities: db.Collection(cityCollection),
		kv:     kv,
	}
}

// EnsureIndexes 创建动态地块与主城索引。
func (r *Mongo) EnsureIndexes(ctx context.Context) error {
	if err := dbmongo.Ensure(ctx, r.tiles,
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "tile_id", Value: 1}},
			Options: options.Index().SetName("world_tile_uq").SetUnique(true),
		},
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "chunk_id", Value: 1}},
			Options: options.Index().SetName("world_tile_chunk"),
		},
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "owner_role_id", Value: 1}},
			Options: options.Index().SetName("world_tile_owner_role"),
		},
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "owner_guild_id", Value: 1}},
			Options: options.Index().SetName("world_tile_owner_guild"),
		},
	); err != nil {
		return err
	}
	return dbmongo.Ensure(ctx, r.cities,
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "role_id", Value: 1}},
			Options: options.Index().SetName("world_city_role_uq").SetUnique(true),
		},
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "tile_id", Value: 1}},
			Options: options.Index().SetName("world_city_tile_uq").SetUnique(true),
		},
	)
}

// LoadTiles 加载世界全部动态地块，供 world 启动时重建内存态。
func (r *Mongo) LoadTiles(ctx context.Context, worldID int64) ([]model.Tile, error) {
	return dbmongo.Find[model.Tile](ctx, r.tiles, bson.M{"world_id": worldID})
}

// LoadCities 加载世界全部主城。
func (r *Mongo) LoadCities(ctx context.Context, worldID int64) ([]model.City, error) {
	return dbmongo.Find[model.City](ctx, r.cities, bson.M{"world_id": worldID})
}

// GetCityByRole 按角色读取主城；不存在返回 (nil,false,nil)。
func (r *Mongo) GetCityByRole(ctx context.Context, worldID, roleID int64) (*model.City, bool, error) {
	city, ok, err := dbmongo.Get[model.City](ctx, r.cities, bson.M{"world_id": worldID, "role_id": roleID})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &city, true, nil
}

// GetTile 按 tile_id 读取动态地块；不存在返回 (nil,false,nil)。
func (r *Mongo) GetTile(ctx context.Context, worldID, tileID int64) (*model.Tile, bool, error) {
	tile, ok, err := dbmongo.Get[model.Tile](ctx, r.tiles, bson.M{"world_id": worldID, "tile_id": tileID})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &tile, true, nil
}

// InsertCity 插入主城。唯一键冲突统一映射为 ErrCityExists / ErrTileOccupied。
func (r *Mongo) InsertCity(ctx context.Context, city *model.City) error {
	if err := dbmongo.Insert(ctx, r.cities, city); err != nil {
		if dbmongo.IsDuplicate(err) {
			return ErrCityExists
		}
		return err
	}
	return nil
}

// DeleteCity 删除主城，用于插入地块失败时的补偿。
func (r *Mongo) DeleteCity(ctx context.Context, worldID, roleID int64) error {
	_, err := dbmongo.DeleteOne(ctx, r.cities, bson.M{"world_id": worldID, "role_id": roleID})
	return err
}

// SaveTile 按 (world_id,tile_id) upsert 动态地块。
func (r *Mongo) SaveTile(ctx context.Context, tile *model.Tile) error {
	_, err := dbmongo.Upsert(ctx, r.tiles,
		bson.M{"world_id": tile.WorldID, "tile_id": tile.TileID},
		bson.M{"$set": tile},
	)
	if err != nil && dbmongo.IsDuplicate(err) {
		return ErrTileOccupied
	}
	return err
}

// CacheTile 写 Redis chunk 热缓存。Redis 失败不影响 Mongo 权威数据，由调用方记录告警。
func (r *Mongo) CacheTile(ctx context.Context, tile *model.Tile) error {
	cx, cy := model.ChunkCoords(tile.ChunkID)
	key := chunkKey(tile.WorldID, cx, cy)
	pipe := r.kv.Raw().TxPipeline()
	pipe.HSet(ctx, key, strconv.FormatInt(tile.TileID, 10), mustJSON(tile))
	pipe.Incr(ctx, chunkVersionKey(tile.WorldID, cx, cy))
	if _, err := pipe.Exec(ctx); err != nil && err != goredis.Nil {
		return fmt.Errorf("cache world tile %d: %w", tile.TileID, err)
	}
	return nil
}

func chunkKey(worldID int64, cx, cy int32) string {
	return fmt.Sprintf("mgame:world:{%d}:chunk:%d:%d", worldID, cx, cy)
}

func chunkVersionKey(worldID int64, cx, cy int32) string {
	return fmt.Sprintf("mgame:world:{%d}:chunkver:%d:%d", worldID, cx, cy)
}
