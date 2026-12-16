package repo

import (
	"context"
	"fmt"
	"strconv"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/bson"
	mongodrv "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	coreredis "github.com/zhenhuasu/mgame/core/redis"
	"github.com/zhenhuasu/mgame/world/model"
)

const (
	tileCollection   = "world_tiles"
	cityCollection   = "world_cities"
	marchCollection  = "world_marches"
	battleCollection = "world_battles"
	outboxCollection = "world_outbox"
)

// Mongo 是 Repo 的 Mongo + Redis 实现。
type Mongo struct {
	db      *mongodrv.Database
	tiles   *mongodrv.Collection
	cities  *mongodrv.Collection
	marches *mongodrv.Collection
	battles *mongodrv.Collection
	outbox  *mongodrv.Collection
	kv      *coreredis.Client
}

// NewMongo 创建世界地图仓储。
func NewMongo(db *mongodrv.Database, kv *coreredis.Client) *Mongo {
	return &Mongo{
		db:      db,
		tiles:   db.Collection(tileCollection),
		cities:  db.Collection(cityCollection),
		marches: db.Collection(marchCollection),
		battles: db.Collection(battleCollection),
		outbox:  db.Collection(outboxCollection),
		kv:      kv,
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
	if err := dbmongo.Ensure(ctx, r.cities,
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "role_id", Value: 1}},
			Options: options.Index().SetName("world_city_role_uq").SetUnique(true),
		},
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "tile_id", Value: 1}},
			Options: options.Index().SetName("world_city_tile_uq").SetUnique(true),
		},
	); err != nil {
		return err
	}
	if err := dbmongo.Ensure(ctx, r.marches,
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "march_id", Value: 1}},
			Options: options.Index().SetName("world_march_uq").SetUnique(true),
		},
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "role_id", Value: 1}, {Key: "state", Value: 1}},
			Options: options.Index().SetName("world_march_role_state"),
		},
	); err != nil {
		return err
	}
	if err := dbmongo.Ensure(ctx, r.battles,
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "battle_id", Value: 1}},
			Options: options.Index().SetName("world_battle_uq").SetUnique(true),
		},
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "tile_id", Value: 1}, {Key: "state", Value: 1}},
			Options: options.Index().SetName("world_battle_tile_state"),
		},
	); err != nil {
		return err
	}
	return dbmongo.Ensure(ctx, r.outbox,
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "event_id", Value: 1}},
			Options: options.Index().SetName("world_outbox_uq").SetUnique(true),
		},
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "state", Value: 1}, {Key: "next_retry_at_ms", Value: 1}},
			Options: options.Index().SetName("world_outbox_retry"),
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

// NextID 生成世界内单调 ID；Redis 是唯一计数器，重启后继续递增。
func (r *Mongo) NextID(ctx context.Context, worldID int64, kind string) (int64, error) {
	return r.kv.Incr(ctx, fmt.Sprintf("mgame:world:{%d}:seq:%s", worldID, kind), 1)
}

// LoadActiveMarches 加载未结束行军。
func (r *Mongo) LoadActiveMarches(ctx context.Context, worldID int64) ([]model.March, error) {
	return dbmongo.Find[model.March](ctx, r.marches, bson.M{
		"world_id": worldID,
		"state":    bson.M{"$in": []int{int(model.MarchCreated), int(model.MarchMarching), int(model.MarchArriving), int(model.MarchFighting), int(model.MarchCollecting), int(model.MarchReinforcing), int(model.MarchReturning)}},
	})
}

// SaveMarch 按 march_id upsert。
func (r *Mongo) SaveMarch(ctx context.Context, march *model.March) error {
	_, err := dbmongo.Upsert(ctx, r.marches, bson.M{"march_id": march.MarchID}, bson.M{"$set": march})
	return err
}

// LoadActiveBattles 加载运行中战斗。
func (r *Mongo) LoadActiveBattles(ctx context.Context, worldID int64) ([]model.Battle, error) {
	return dbmongo.Find[model.Battle](ctx, r.battles, bson.M{"world_id": worldID, "state": int(model.BattleRunning)})
}

// SaveBattle 按 battle_id upsert。
func (r *Mongo) SaveBattle(ctx context.Context, battle *model.Battle) error {
	_, err := dbmongo.Upsert(ctx, r.battles, bson.M{"battle_id": battle.BattleID}, bson.M{"$set": battle})
	return err
}

// SaveOutbox upsert 可靠事件。
func (r *Mongo) SaveOutbox(ctx context.Context, event *model.OutboxEvent) error {
	_, err := dbmongo.Upsert(ctx, r.outbox, bson.M{"event_id": event.EventID}, bson.M{"$set": event})
	return err
}

// ListOutbox 读取待投递事件。
func (r *Mongo) ListOutbox(ctx context.Context, worldID int64, limit int) ([]model.OutboxEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	return dbmongo.Find[model.OutboxEvent](ctx, r.outbox, bson.M{
		"world_id":         worldID,
		"state":            int(model.OutboxPending),
		"next_retry_at_ms": bson.M{"$lte": time.Now().UnixMilli()},
	}, options.Find().SetSort(bson.D{{Key: "event_id", Value: 1}}).SetLimit(int64(limit)))
}

// AckOutbox 标记事件已确认。
func (r *Mongo) AckOutbox(ctx context.Context, eventID int64) error {
	_, err := dbmongo.UpdateOne(ctx, r.outbox, bson.M{"event_id": eventID}, bson.M{"$set": bson.M{
		"state": int(model.OutboxAcked), "updated_at_ms": time.Now().UnixMilli(),
	}})
	return err
}

// MarkOutboxAttempt 记录投递尝试与下次重试时间。
func (r *Mongo) MarkOutboxAttempt(ctx context.Context, eventID int64, attempts int32, nextRetryAtMS int64) error {
	_, err := dbmongo.UpdateOne(ctx, r.outbox, bson.M{"event_id": eventID}, bson.M{"$set": bson.M{
		"attempts": attempts, "next_retry_at_ms": nextRetryAtMS, "updated_at_ms": time.Now().UnixMilli(),
	}})
	return err
}
