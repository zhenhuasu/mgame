// Package service 大地图业务：静态地形生成、主城落点、视口组包。
package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	logx "github.com/zhenhuasu/mgame/core/log"
	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/mapgen"
	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/world/repo"
	"github.com/zhenhuasu/mgame/world/service/internal/battle"
	"github.com/zhenhuasu/mgame/world/service/internal/march"
	"github.com/zhenhuasu/mgame/world/service/internal/outbox"
	"github.com/zhenhuasu/mgame/world/service/internal/pathpool"
	"github.com/zhenhuasu/mgame/world/service/internal/persist"
	"github.com/zhenhuasu/mgame/world/service/internal/rally"
	"github.com/zhenhuasu/mgame/world/service/internal/store"
	"github.com/zhenhuasu/mgame/world/service/internal/timer"
	"github.com/zhenhuasu/mgame/world/service/internal/viewport"
	"github.com/zhenhuasu/mgame/worlddata"

	worldpb "github.com/zhenhuasu/mgame/worlddata/pb"
)

var log = logx.New("world.service")

var (
	// ErrWorldNotFound 表示 world.xlsx 中不存在配置的 worldId。
	ErrWorldNotFound = errors.New("world not found")
	// ErrNoSpawn 表示在 spawnRadius 范围内找不到可放置主城的坐标。
	ErrNoSpawn = errors.New("no spawn tile available")
)

// Options 是 world 业务不可变配置。
type Options struct {
	WorldID            int64
	MapVersion         int32
	WorldConfigVersion int32
	MaxViewportRadius  int32
	ViewportBatchMs    int64
	ChunkShards        int
	RoleShards         int
	BattleShards       int
	PathWorkers        int
	PersistWorkers     int
	PersistBatch       int
	PersistInterval    time.Duration
	CheckpointTicks    int32
	CheckpointInterval time.Duration
	ReplayRetention    time.Duration
	March              WorldMarchOptions
	Rally              WorldRallyOptions
	Battle             BattleOptions
	Outbox             OutboxOptions
}

// WorldMarchOptions 是行军/采集参数。
type WorldMarchOptions struct {
	MsPerTile       int64
	MaxPerRole      int32
	MaxPathSteps    int32
	MaxUnitsPerSide int32
	CollectMaxMs    int64
}

// WorldRallyOptions 是集结参数。
type WorldRallyOptions struct {
	MaxPerRole        int32
	MaxMembers        int32
	RecruitTTLSeconds int64
}

// BattleOptions 是实时战斗参数。
type BattleOptions struct {
	TickMs                 int64
	MaxDuration            time.Duration
	Remote                 bool
	MaxCommandsPerTick     int32
	MaxCommandsPerRoleTick int32
	ReplayEnabled          bool
	KeyframeTicks          int32
}

// OutboxOptions 是可靠事件参数。
type OutboxOptions struct {
	Retry       time.Duration
	Batch       int
	MaxAttempts int32
}

func (o *Options) applyDefaults() {
	if o.March.MsPerTile <= 0 {
		o.March.MsPerTile = 1000
	}
	if o.March.MaxPerRole <= 0 {
		o.March.MaxPerRole = 4
	}
	if o.March.MaxPathSteps <= 0 {
		o.March.MaxPathSteps = 512
	}
	if o.March.MaxUnitsPerSide <= 0 {
		o.March.MaxUnitsPerSide = 20
	}
	if o.March.CollectMaxMs <= 0 {
		o.March.CollectMaxMs = 6 * 60 * 60 * 1000
	}
	if o.Rally.MaxPerRole <= 0 {
		o.Rally.MaxPerRole = 4
	}
	if o.Rally.MaxMembers <= 0 {
		o.Rally.MaxMembers = 5
	}
	if o.Rally.RecruitTTLSeconds <= 0 {
		o.Rally.RecruitTTLSeconds = 600
	}
	if o.Battle.TickMs <= 0 {
		o.Battle.TickMs = 200
	}
	if o.Battle.MaxDuration <= 0 {
		o.Battle.MaxDuration = 30 * time.Minute
	}
	if o.Battle.MaxCommandsPerTick <= 0 {
		o.Battle.MaxCommandsPerTick = 8
	}
	if o.Battle.MaxCommandsPerRoleTick <= 0 {
		o.Battle.MaxCommandsPerRoleTick = 4
	}
	if o.Battle.KeyframeTicks <= 0 {
		o.Battle.KeyframeTicks = 50
	}
	if o.ChunkShards <= 0 {
		o.ChunkShards = 16
	}
	if o.RoleShards <= 0 {
		o.RoleShards = 16
	}
	if o.BattleShards <= 0 {
		o.BattleShards = 8
	}
	if o.PathWorkers <= 0 {
		o.PathWorkers = 4
	}
	if o.PersistWorkers <= 0 {
		o.PersistWorkers = 2
	}
	if o.PersistBatch <= 0 {
		o.PersistBatch = 256
	}
	if o.PersistInterval <= 0 {
		o.PersistInterval = time.Second
	}
	if o.CheckpointTicks <= 0 {
		o.CheckpointTicks = 10
	}
	if o.CheckpointInterval <= 0 {
		o.CheckpointInterval = 2 * time.Second
	}
	if o.ReplayRetention <= 0 {
		o.ReplayRetention = 7 * 24 * time.Hour
	}
	if o.Outbox.Retry <= 0 {
		o.Outbox.Retry = 2 * time.Second
	}
	if o.Outbox.Batch <= 0 {
		o.Outbox.Batch = 100
	}
	if o.Outbox.MaxAttempts <= 0 {
		o.Outbox.MaxAttempts = 8
	}
}

// Manager 持有静态地图、内存动态状态与仓储。
type Manager struct {
	opts  Options
	world *worldpb.World
	gen   *mapgen.Generator
	repo  repo.Repo
	store *store.Store

	data   *worlddata.DataConfig
	units  map[int64]*worldpb.Unit
	skills map[int64]*worldpb.Skill

	mu       sync.Mutex
	notifier Notifier

	runtimeOnce sync.Once
	due         *timer.Index
	paths       *pathpool.Pool
	persist     *persist.Worker
	battleSvc   *battle.Service
	marchSvc    *march.Service
	rallySvc    *rally.Service
	viewSvc     *viewport.Service
	outboxSvc   *outbox.Service
}

// New 创建世界管理器。静态地形在构造时一次性生成。
func New(world *worldpb.World, gen *mapgen.Generator, r repo.Repo, opts Options) *Manager {
	opts.applyDefaults()
	m := &Manager{
		opts:    opts,
		world:   world,
		gen:     gen,
		repo:    r,
		store:   store.New(gen.ChunkSize(), opts.ChunkShards),
		units:   make(map[int64]*worldpb.Unit),
		skills:  make(map[int64]*worldpb.Skill),
		due:     timer.New(opts.RoleShards),
		paths:   pathpool.New(opts.PathWorkers),
		persist: persist.New(r, opts.PersistWorkers, opts.PersistBatch, opts.PersistInterval),
	}
	m.marchSvc = march.New(&m.mu, march.Options{
		WorldID: opts.WorldID, MapVersion: opts.MapVersion, MsPerTile: opts.March.MsPerTile,
		MaxPerRole: opts.March.MaxPerRole, MaxUnitsPerSide: opts.March.MaxUnitsPerSide,
		CollectMaxMs: opts.March.CollectMaxMs,
	}, r, m.units, m.due, marchHost{m})
	m.rallySvc = rally.New(&m.mu, rally.Options{
		WorldID: opts.WorldID, MapVersion: opts.MapVersion,
		MaxMembers: opts.Rally.MaxMembers, RecruitTTLSeconds: opts.Rally.RecruitTTLSeconds,
	}, r, rallyDue{m}, rallyHost{m})
	m.viewSvc = viewport.New(viewport.Options{
		WorldID: opts.WorldID, MapVersion: opts.MapVersion,
		WorldConfigVersion: opts.WorldConfigVersion, MaxViewportRadius: opts.MaxViewportRadius,
	}, gen, m.store, viewportHost{m})
	m.outboxSvc = outbox.New(outbox.Options{
		WorldID: opts.WorldID, Retry: opts.Outbox.Retry,
		Batch: opts.Outbox.Batch, MaxAttempts: opts.Outbox.MaxAttempts,
	}, r, outboxSink{m})
	m.battleSvc = battle.New(&m.mu, battle.Options{
		WorldID: opts.WorldID, MapVersion: opts.MapVersion, ConfigVersion: opts.WorldConfigVersion,
		Shards: opts.BattleShards, TickMs: opts.Battle.TickMs, MaxDuration: opts.Battle.MaxDuration,
		MaxCommandsPerTick: opts.Battle.MaxCommandsPerTick, MaxCommandsPerRoleTick: opts.Battle.MaxCommandsPerRoleTick,
		ReplayEnabled: opts.Battle.ReplayEnabled, KeyframeTicks: opts.Battle.KeyframeTicks,
		CheckpointTicks: opts.CheckpointTicks, CheckpointInterval: opts.CheckpointInterval, ReplayRetention: opts.ReplayRetention,
	}, r, m.persist, battle.Data{Units: m.units, Skills: m.skills}, battleSink{m}, m, m.battleRewards)
	return m
}

// SetData 注入兵种/技能数据；必须在 Load 前调用。
func (m *Manager) SetData(data *worlddata.DataConfig) {
	m.data = data
	if data == nil {
		return
	}
	for _, u := range data.Units.All() {
		m.units[u.Id] = u
	}
	for _, s := range data.Skills.All() {
		m.skills[s.Id] = s
	}
}

// Notifier 由 handler 实现：Push 推客户端，Event 推 game 可靠结算事件。
type Notifier interface {
	PushWorld(roleIDs []int64, msg interface{})
	WorldEvent(roleID int64, ev *pb.WorldEvent)
}

// SetNotifier 注入世界事件/推送回调。
func (m *Manager) SetNotifier(n Notifier) { m.notifier = n }

func (m *Manager) push(roleIDs []int64, msg interface{}) {
	if m.notifier != nil {
		m.notifier.PushWorld(roleIDs, msg)
	}
}

// Load 从 Mongo 加载全部动态地块与主城，重建 P1 单进程内存地图。
func (m *Manager) Load(ctx context.Context) error {
	if err := m.ensureWorldMeta(ctx); err != nil {
		return err
	}
	tiles, err := m.repo.LoadTiles(ctx, m.opts.WorldID)
	if err != nil {
		return fmt.Errorf("load world tiles: %w", err)
	}
	cities, err := m.repo.LoadCities(ctx, m.opts.WorldID)
	if err != nil {
		return fmt.Errorf("load world cities: %w", err)
	}
	now := time.Now().UnixMilli()
	for i := range tiles {
		tiles[i].NormalizeGarrison()
		if tiles[i].TargetType == model.TargetUnspecified {
			tiles[i].TargetType = m.deriveTargetType(&tiles[i])
		}
	}
	for i := range cities {
		if tile := tileInSlice(tiles, cities[i].TileID); tile != nil && tile.TargetType == model.TargetUnspecified {
			tile.TargetType = model.TargetPlayerCity
		}
	}
	m.store.Load(tiles, cities)
	m.seedObjects(now)

	marches, err := m.repo.LoadActiveMarches(ctx, m.opts.WorldID)
	if err != nil {
		return fmt.Errorf("load world marches: %w", err)
	}
	battles, err := m.repo.LoadActiveBattles(ctx, m.opts.WorldID)
	if err != nil {
		return fmt.Errorf("load world battles: %w", err)
	}
	rallies, err := m.repo.LoadActiveRallies(ctx, m.opts.WorldID)
	if err != nil {
		return fmt.Errorf("load world rallies: %w", err)
	}
	m.marchSvc.Load(marches)
	m.rallySvc.Load(rallies)
	m.battleSvc.Load(ctx, battles)
	log.Infof("world loaded id=%d map_version=%d tiles=%d cities=%d objects=%d marches=%d battles=%d terrain_hash=%s",
		m.opts.WorldID, m.opts.MapVersion, len(tiles), len(cities), len(m.gen.Objects()), len(marches), len(battles), m.gen.Hash())
	return nil
}

// ensureWorldMeta 校验静态地图与配置版本；首次启动写入基线，避免版本漂移导致客户端错图。
func (m *Manager) ensureWorldMeta(ctx context.Context) error {
	meta := &model.WorldMeta{
		WorldID:            m.opts.WorldID,
		MapVersion:         m.opts.MapVersion,
		WorldConfigVersion: m.opts.WorldConfigVersion,
		TerrainHash:        m.gen.Hash(),
		ObjectHash:         m.gen.ObjectHash(),
		UpdatedAtMS:        time.Now().UnixMilli(),
	}
	existing, ok, err := m.repo.LoadWorldMeta(ctx, m.opts.WorldID)
	if err != nil {
		return fmt.Errorf("load world meta: %w", err)
	}
	if !ok {
		if err := m.repo.SaveWorldMeta(ctx, meta); err != nil {
			return fmt.Errorf("save world meta: %w", err)
		}
		return nil
	}
	if existing.MapVersion != meta.MapVersion || existing.WorldConfigVersion != meta.WorldConfigVersion ||
		existing.TerrainHash != meta.TerrainHash || existing.ObjectHash != meta.ObjectHash {
		return fmt.Errorf("world meta mismatch: db(map=%d config=%d terrain=%s object=%s) config(map=%d config=%d terrain=%s object=%s)",
			existing.MapVersion, existing.WorldConfigVersion, existing.TerrainHash, existing.ObjectHash,
			meta.MapVersion, meta.WorldConfigVersion, meta.TerrainHash, meta.ObjectHash)
	}
	return nil
}

// seedObjects 把静态据点投影为默认动态地块，后续占领/守军更新仍落库。
func (m *Manager) seedObjects(now int64) {
	for _, obj := range m.gen.Objects() {
		if m.store.Tile(obj.TileID) != nil {
			continue
		}
		structure := uint8(model.StructureResource)
		targetType := model.TargetResource
		switch obj.Kind {
		case "fort":
			structure = uint8(model.StructureFort)
			targetType = model.TargetGuildStructure
		case "neutral_city":
			structure = uint8(model.StructureNeutralCity)
			targetType = model.TargetNeutralCity
		case "monster":
			structure = uint8(model.StructureNone)
			targetType = model.TargetMonster
		}
		tile := &model.Tile{
			WorldID:            m.opts.WorldID,
			TileID:             obj.TileID,
			X:                  obj.X,
			Z:                  obj.Z,
			ChunkID:            obj.ChunkID,
			MapVersion:         m.opts.MapVersion,
			ConfigVersion:      m.opts.WorldConfigVersion,
			Structure:          structure,
			TargetType:         targetType,
			Level:              uint8(obj.Level),
			ObjectID:           obj.TemplateID,
			Name:               obj.Name,
			ResourceCurrencyID: obj.ResourceCurrencyID,
			ResourceStockMax:   obj.ResourceStockMax,
			ResourceStock:      obj.ResourceStockMax,
			ResourceStockAtMS:  now,
			ResourceRegenPerHr: obj.ResourceRegenPerHr,
			Version:            1,
			UpdatedAtMS:        now,
		}
		var npc []model.UnitStack
		for _, u := range obj.NPCUnits {
			npc = append(npc, model.UnitStack{UnitID: u.UnitID, Count: u.Count})
		}
		if len(npc) > 0 {
			tile.Garrisons = []model.GarrisonEntry{{NPC: true, Units: npc}}
			tile.StateFlags |= 1
			tile.NormalizeGarrison()
		}
		m.store.PutTile(tile)
	}
}

func tileInSlice(tiles []model.Tile, tileID int64) *model.Tile {
	for i := range tiles {
		if tiles[i].TileID == tileID {
			return &tiles[i]
		}
	}
	return nil
}

func normalizeMarch(ms *model.March) { march.Normalize(ms) }

// deriveTargetType 从旧地块/静态对象推导目标类型，兼容未存 target_type 的存量数据。
func (m *Manager) deriveTargetType(tile *model.Tile) model.TargetType {
	if tile == nil {
		return model.TargetUnspecified
	}
	if tile.MonsterRespawnAtMS != 0 {
		return model.TargetMonster
	}
	if obj, ok := genObjectAt(m.gen, tile.TileID); ok {
		switch obj.Kind {
		case "resource":
			return model.TargetResource
		case "fort":
			return model.TargetGuildStructure
		case "neutral_city":
			return model.TargetNeutralCity
		case "monster":
			return model.TargetMonster
		}
	}
	switch model.Structure(tile.Structure) {
	case model.StructureResource:
		return model.TargetResource
	case model.StructureMainCity:
		return model.TargetPlayerCity
	case model.StructureFort:
		return model.TargetGuildStructure
	case model.StructureNeutralCity:
		return model.TargetNeutralCity
	default:
		return model.TargetUnspecified
	}
}
