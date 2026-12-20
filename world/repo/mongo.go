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
	metaCollection          = "world_meta"
	tileCollection          = "world_tiles"
	cityCollection          = "world_cities"
	marchCollection         = "world_marches"
	rallyCollection         = "world_rallies"
	battleCollection        = "world_battles"
	outboxCollection        = "world_outbox"
	battleCommandCollection = "world_battle_commands"
	battleReplayCollection  = "world_battle_replay"
)

// Mongo 是 Repo 的 Mongo + Redis 实现。
type Mongo struct {
	db             *mongodrv.Database
	meta           *mongodrv.Collection
	tiles          *mongodrv.Collection
	cities         *mongodrv.Collection
	marches        *mongodrv.Collection
	rallies        *mongodrv.Collection
	battles        *mongodrv.Collection
	outbox         *mongodrv.Collection
	battleCommands *mongodrv.Collection
	battleReplay   *mongodrv.Collection
	kv             *coreredis.Client
	retention      time.Duration
}

// NewMongo 创建世界地图仓储；retentionDays<=0 时回放/指令日志默认保留 7 天。
func NewMongo(db *mongodrv.Database, kv *coreredis.Client, retentionDays int32) *Mongo {
	if retentionDays <= 0 {
		retentionDays = 7
	}
	return &Mongo{
		db:             db,
		meta:           db.Collection(metaCollection),
		tiles:          db.Collection(tileCollection),
		cities:         db.Collection(cityCollection),
		marches:        db.Collection(marchCollection),
		rallies:        db.Collection(rallyCollection),
		battles:        db.Collection(battleCollection),
		outbox:         db.Collection(outboxCollection),
		battleCommands: db.Collection(battleCommandCollection),
		battleReplay:   db.Collection(battleReplayCollection),
		kv:             kv,
		retention:      time.Duration(retentionDays) * 24 * time.Hour,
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
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "state", Value: 1}, {Key: "arrive_at_ms", Value: 1}},
			Options: options.Index().SetName("world_march_due"),
		},
	); err != nil {
		return err
	}
	if err := dbmongo.Ensure(ctx, r.rallies,
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "rally_id", Value: 1}},
			Options: options.Index().SetName("world_rally_uq").SetUnique(true),
		},
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "state", Value: 1}, {Key: "expire_at_ms", Value: 1}},
			Options: options.Index().SetName("world_rally_state_expire"),
		},
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "members.role_id", Value: 1}, {Key: "state", Value: 1}},
			Options: options.Index().SetName("world_rally_member_state"),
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
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "world_id", Value: 1}, {Key: "state", Value: 1}, {Key: "next_tick_at_ms", Value: 1}},
			Options: options.Index().SetName("world_battle_due"),
		},
	); err != nil {
		return err
	}
	if err := dbmongo.Ensure(ctx, r.battleCommands,
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "battle_id", Value: 1}, {Key: "role_id", Value: 1}, {Key: "client_seq", Value: 1}},
			Options: options.Index().SetName("world_battle_cmd_uq").SetUnique(true),
		},
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "battle_id", Value: 1}, {Key: "server_tick", Value: 1}},
			Options: options.Index().SetName("world_battle_cmd_tick"),
		},
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "expire_at", Value: 1}},
			Options: options.Index().SetName("world_battle_cmd_ttl").SetExpireAfterSeconds(0),
		},
	); err != nil {
		return err
	}
	if err := dbmongo.Ensure(ctx, r.battleReplay,
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "battle_id", Value: 1}, {Key: "tick", Value: 1}},
			Options: options.Index().SetName("world_battle_replay_uq").SetUnique(true),
		},
		mongodrv.IndexModel{
			Keys:    bson.D{{Key: "expire_at", Value: 1}},
			Options: options.Index().SetName("world_battle_replay_ttl").SetExpireAfterSeconds(0),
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

// LoadWorldMeta 读取静态地图/配置版本；首次启动不存在时返回 (nil,false,nil)。
func (r *Mongo) LoadWorldMeta(ctx context.Context, worldID int64) (*model.WorldMeta, bool, error) {
	meta, ok, err := dbmongo.Get[model.WorldMeta](ctx, r.meta, bson.M{"_id": worldID})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &meta, true, nil
}

// SaveWorldMeta 写入静态地图/配置版本。
func (r *Mongo) SaveWorldMeta(ctx context.Context, meta *model.WorldMeta) error {
	_, err := dbmongo.Upsert(ctx, r.meta, bson.M{"_id": meta.WorldID}, bson.M{"$set": meta})
	return err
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

// UpdateCityGuild 更新主城公会归属。
func (r *Mongo) UpdateCityGuild(ctx context.Context, worldID, roleID, guildID int64) error {
	_, err := dbmongo.UpdateOne(ctx, r.cities, bson.M{"world_id": worldID, "role_id": roleID},
		bson.M{"$set": bson.M{"guild_id": guildID}})
	return err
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

// SaveTiles 用 BulkWrite 批量 upsert 动态地块。
func (r *Mongo) SaveTiles(ctx context.Context, tiles []*model.Tile) error {
	models := make([]mongodrv.WriteModel, 0, len(tiles))
	for _, tile := range tiles {
		if tile == nil {
			continue
		}
		models = append(models, mongodrv.NewUpdateOneModel().
			SetFilter(bson.M{"world_id": tile.WorldID, "tile_id": tile.TileID}).
			SetUpdate(bson.M{"$set": tile}).
			SetUpsert(true))
	}
	if len(models) == 0 {
		return nil
	}
	if _, err := r.tiles.BulkWrite(ctx, models); err != nil {
		if dbmongo.IsDuplicate(err) {
			return ErrTileOccupied
		}
		return fmt.Errorf("mongo %s: bulk save tiles: %w", r.tiles.Name(), err)
	}
	return nil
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

// CacheTiles 用单次 Redis pipeline 批量写 chunk 热缓存。
func (r *Mongo) CacheTiles(ctx context.Context, tiles []*model.Tile) error {
	if len(tiles) == 0 {
		return nil
	}
	pipe := r.kv.Raw().TxPipeline()
	count := 0
	for _, tile := range tiles {
		if tile == nil {
			continue
		}
		cx, cy := model.ChunkCoords(tile.ChunkID)
		pipe.HSet(ctx, chunkKey(tile.WorldID, cx, cy), strconv.FormatInt(tile.TileID, 10), mustJSON(tile))
		pipe.Incr(ctx, chunkVersionKey(tile.WorldID, cx, cy))
		count++
	}
	if count == 0 {
		return nil
	}
	if _, err := pipe.Exec(ctx); err != nil && err != goredis.Nil {
		return fmt.Errorf("cache %d world tiles: %w", count, err)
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

// CacheMarch 写入活跃行军快照；TTL 仅用于故障恢复，Mongo 仍是权威数据。
func (r *Mongo) CacheMarch(ctx context.Context, march *model.March) error {
	if march == nil {
		return nil
	}
	key := fmt.Sprintf("mgame:world:{%d}:march:%d", march.WorldID, march.MarchID)
	return r.kv.Set(ctx, key, mustJSON(march), time.Hour)
}

// DeleteMarchCache 删除行军快照。
func (r *Mongo) DeleteMarchCache(ctx context.Context, worldID, marchID int64) error {
	return r.kv.Del(ctx, fmt.Sprintf("mgame:world:{%d}:march:%d", worldID, marchID))
}

// LoadActiveRallies 加载招募中/已发起的集结。
func (r *Mongo) LoadActiveRallies(ctx context.Context, worldID int64) ([]model.Rally, error) {
	return dbmongo.Find[model.Rally](ctx, r.rallies, bson.M{
		"world_id": worldID,
		"state":    bson.M{"$in": []int{int(model.RallyRecruiting), int(model.RallyLaunched)}},
	})
}

// GetRally 按 rally_id 读取集结。
func (r *Mongo) GetRally(ctx context.Context, worldID, rallyID int64) (*model.Rally, bool, error) {
	rally, ok, err := dbmongo.Get[model.Rally](ctx, r.rallies, bson.M{"world_id": worldID, "rally_id": rallyID})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &rally, true, nil
}

// SaveRally 按 rally_id upsert。
func (r *Mongo) SaveRally(ctx context.Context, rally *model.Rally) error {
	if rally == nil {
		return nil
	}
	_, err := dbmongo.Upsert(ctx, r.rallies, bson.M{"rally_id": rally.RallyID}, bson.M{"$set": rally})
	return err
}

// DeleteRally 删除集结文档。
func (r *Mongo) DeleteRally(ctx context.Context, worldID, rallyID int64) error {
	_, err := dbmongo.DeleteOne(ctx, r.rallies, bson.M{"world_id": worldID, "rally_id": rallyID})
	return err
}

// LoadActiveBattles 加载运行中战斗。
func (r *Mongo) LoadActiveBattles(ctx context.Context, worldID int64) ([]model.Battle, error) {
	return dbmongo.Find[model.Battle](ctx, r.battles, bson.M{"world_id": worldID, "state": int(model.BattleRunning)})
}

// SaveBattle 按 battle_id upsert。
// GetBattle 按 battle_id 读取战斗（含已结束战斗，供回放）。
func (r *Mongo) GetBattle(ctx context.Context, worldID, battleID int64) (*model.Battle, bool, error) {
	b, ok, err := dbmongo.Get[model.Battle](ctx, r.battles, bson.M{"world_id": worldID, "battle_id": battleID})
	if err != nil || !ok {
		return nil, ok, err
	}
	return &b, true, nil
}

func (r *Mongo) SaveBattle(ctx context.Context, battle *model.Battle) error {
	_, err := dbmongo.Upsert(ctx, r.battles, bson.M{"battle_id": battle.BattleID}, bson.M{"$set": battle})
	return err
}

// CacheBattle 写入活跃战斗快照。
func (r *Mongo) CacheBattle(ctx context.Context, battle *model.Battle) error {
	if battle == nil {
		return nil
	}
	key := fmt.Sprintf("mgame:world:{%d}:battle:%d", battle.WorldID, battle.BattleID)
	return r.kv.Set(ctx, key, mustJSON(battle), time.Hour)
}

// DeleteBattleCache 删除战斗快照。
func (r *Mongo) DeleteBattleCache(ctx context.Context, worldID, battleID int64) error {
	return r.kv.Del(ctx, fmt.Sprintf("mgame:world:{%d}:battle:%d", worldID, battleID))
}

// SaveBattleCommand 写入一条战斗指令日志。
func (r *Mongo) SaveBattleCommand(ctx context.Context, cmd *model.BattleCommand) error {
	if cmd == nil {
		return nil
	}
	c := *cmd
	if c.ExpireAt.IsZero() {
		c.ExpireAt = time.Now().Add(r.retention)
	}
	_, err := dbmongo.Upsert(ctx, r.battleCommands,
		bson.M{"battle_id": c.BattleID, "role_id": c.RoleID, "client_seq": c.ClientSeq},
		bson.M{"$set": &c},
	)
	return err
}

// LoadBattleCommands 按 tick 顺序加载战斗指令日志。
func (r *Mongo) LoadBattleCommands(ctx context.Context, battleID int64) ([]model.BattleCommand, error) {
	return dbmongo.Find[model.BattleCommand](ctx, r.battleCommands,
		bson.M{"battle_id": battleID},
		options.Find().SetSort(bson.D{{Key: "server_tick", Value: 1}, {Key: "client_seq", Value: 1}}))
}

// SaveBattleReplayFrame 写入回放关键帧。
func (r *Mongo) SaveBattleReplayFrame(ctx context.Context, frame *model.BattleReplayFrame) error {
	if frame == nil {
		return nil
	}
	f := *frame
	if f.ExpireAt.IsZero() {
		f.ExpireAt = time.Now().Add(r.retention)
	}
	_, err := dbmongo.Upsert(ctx, r.battleReplay,
		bson.M{"battle_id": f.BattleID, "tick": f.Tick},
		bson.M{"$set": &f},
	)
	return err
}

// LoadBattleReplayFrames 分页读取回放关键帧。
func (r *Mongo) LoadBattleReplayFrames(ctx context.Context, battleID int64, fromTick, limit int32) ([]model.BattleReplayFrame, error) {
	if limit <= 0 {
		limit = 100
	}
	filter := bson.M{"battle_id": battleID}
	if fromTick > 0 {
		filter["tick"] = bson.M{"$gte": fromTick}
	}
	return dbmongo.Find[model.BattleReplayFrame](ctx, r.battleReplay, filter,
		options.Find().SetSort(bson.D{{Key: "tick", Value: 1}}).SetLimit(int64(limit)))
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

// MarkOutboxDead 超过重试上限后进入死信，保留现场供人工重投。
func (r *Mongo) MarkOutboxDead(ctx context.Context, eventID int64, reason string) error {
	_, err := dbmongo.UpdateOne(ctx, r.outbox, bson.M{"event_id": eventID}, bson.M{"$set": bson.M{
		"state": int(model.OutboxDead), "reason": reason, "updated_at_ms": time.Now().UnixMilli(),
	}})
	return err
}
