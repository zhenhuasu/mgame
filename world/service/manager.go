// Package service 大地图业务：静态地形生成、主城落点、视口组包。
package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	logx "github.com/zhenhuasu/mgame/core/log"
	"github.com/zhenhuasu/mgame/world/mapgen"
	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/world/repo"
	"github.com/zhenhuasu/mgame/worlddata"

	pb "github.com/zhenhuasu/mgame/proto"
	worldpb "github.com/zhenhuasu/mgame/worlddata/pb"
)

var log = logx.New("world.service")

var (
	// ErrWorldNotFound 表示 world.xlsx 中不存在配置的 worldId。
	ErrWorldNotFound = errors.New("world not found")
	// ErrViewportOutOfRange 表示视口半径非法。
	ErrViewportOutOfRange = errors.New("viewport radius out of range")
	// ErrNoSpawn 表示在 spawnRadius 范围内找不到可放置主城的坐标。
	ErrNoSpawn = errors.New("no spawn tile available")
	// ErrTileNotFound 表示 tile_id 越界或格式非法。
	ErrTileNotFound = errors.New("tile not found")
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
	store *store

	data   *worlddata.DataConfig
	units  map[int64]*worldpb.Unit
	skills map[int64]*worldpb.Skill

	mu            sync.Mutex
	marches       map[int64]*model.March
	marchesByRole map[int64]map[int64]struct{}
	marchByClient map[string]int64
	rallies       map[int64]*model.Rally
	rallyByRole   map[int64]int64
	battles       map[int64]*model.Battle
	battleShards  []map[int64]struct{}
	battleByTile  map[int64]int64
	casts         map[int64][]pendingCast
	notifier      Notifier
	views         map[int64]map[int64]struct{}
	outboxSeq     int64

	viewMu      sync.Mutex
	viewSubs    map[int64]*viewSub
	dirtyChunks map[int64]struct{}

	runtimeOnce sync.Once
	due         *marchDueIndex
	paths       *pathPool
	persist     *persistWorker
}

// New 创建世界管理器。静态地形在构造时一次性生成。
func New(world *worldpb.World, gen *mapgen.Generator, r repo.Repo, opts Options) *Manager {
	opts.applyDefaults()
	m := &Manager{
		opts:          opts,
		world:         world,
		gen:           gen,
		repo:          r,
		store:         newStore(gen.ChunkSize(), opts.ChunkShards),
		units:         make(map[int64]*worldpb.Unit),
		skills:        make(map[int64]*worldpb.Skill),
		marches:       make(map[int64]*model.March),
		marchesByRole: make(map[int64]map[int64]struct{}),
		marchByClient: make(map[string]int64),
		rallies:       make(map[int64]*model.Rally),
		rallyByRole:   make(map[int64]int64),
		battles:       make(map[int64]*model.Battle),
		battleShards:  make([]map[int64]struct{}, opts.BattleShards),
		battleByTile:  make(map[int64]int64),
		casts:         make(map[int64][]pendingCast),
		views:         make(map[int64]map[int64]struct{}),
		viewSubs:      make(map[int64]*viewSub),
		dirtyChunks:   make(map[int64]struct{}),
		due:           newMarchDueIndex(opts.RoleShards),
		paths:         newPathPool(opts.PathWorkers),
		persist:       newPersistWorker(r, opts.PersistWorkers, opts.PersistBatch, opts.PersistInterval),
	}
	for i := range m.battleShards {
		m.battleShards[i] = make(map[int64]struct{})
	}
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

// SetNotifier 注入世界事件/推送回调。
func (m *Manager) SetNotifier(n Notifier) { m.notifier = n }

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
	m.store.load(tiles, cities)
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
	m.mu.Lock()
	for i := range marches {
		normalizeMarch(&marches[i])
		m.putMarchLocked(&marches[i])
	}
	for i := range rallies {
		normalizeRally(&rallies[i])
		m.putRallyLocked(&rallies[i])
	}
	for i := range battles {
		if err := m.validateLoadedBattleCheckpoint(ctx, &battles[i]); err != nil {
			log.Warnf("world battle=%d checkpoint invalid, fallback mongo state: %v", battles[i].BattleID, err)
		}
		m.putBattleLocked(&battles[i])
	}
	m.mu.Unlock()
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

// Info 返回客户端缓存世界所需的元信息。
func (m *Manager) Info() *pb.WorldInfo {
	return &pb.WorldInfo{
		WorldId:            m.opts.WorldID,
		MapVersion:         m.opts.MapVersion,
		WorldConfigVersion: m.opts.WorldConfigVersion,
		Width:              m.gen.Width(),
		Height:             m.gen.Height(),
		ChunkSize:          m.gen.ChunkSize(),
		TerrainHash:        m.gen.Hash(),
		ServerTimeMs:       time.Now().UnixMilli(),
		ObjectHash:         m.gen.ObjectHash(),
	}
}

// Sync 返回角色主城；首次同步时在大地图上分配落点并创建主城。
func (m *Manager) Sync(ctx context.Context, roleID int64, roleName string) (*pb.WorldInfo, *pb.WorldCity, error) {
	city := m.store.City(roleID)
	if city == nil {
		existing, ok, err := m.repo.GetCityByRole(ctx, m.opts.WorldID, roleID)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			m.store.PutCity(existing)
			city = existing
		}
	}
	if city == nil {
		created, err := m.createCity(ctx, roleID, roleName)
		if err != nil {
			return nil, nil, err
		}
		city = created
	}
	return m.Info(), m.cityPB(city), nil
}

// Viewport 按中心坐标返回 chunk 半径内的静态 RLE 与动态地块。
// centerX/centerZ 为 0 且角色已有主城时，自动以主城为中心。
func (m *Manager) Viewport(ctx context.Context, roleID int64, centerX, centerZ, radius int32) (*pb.WorldInfo, []*pb.WorldChunk, error) {
	if radius <= 0 {
		radius = 1
	}
	if radius > m.opts.MaxViewportRadius {
		return nil, nil, ErrViewportOutOfRange
	}
	if centerX == 0 && centerZ == 0 {
		if city := m.store.City(roleID); city != nil {
			centerX, centerZ = city.X, city.Z
		}
	}
	if centerX < 0 || centerZ < 0 || centerX >= m.gen.Width() || centerZ >= m.gen.Height() {
		return nil, nil, ErrTileNotFound
	}

	chunkSize := m.gen.ChunkSize()
	maxCX := (m.gen.Width() / chunkSize) - 1
	maxCY := (m.gen.Height() / chunkSize) - 1
	cx := model.ChunkX(centerX, chunkSize)
	cy := model.ChunkY(centerZ, chunkSize)
	fromX := maxInt32(0, cx-radius)
	toX := minInt32(maxCX, cx+radius)
	fromY := maxInt32(0, cy-radius)
	toY := minInt32(maxCY, cy+radius)

	chunks := make([]*pb.WorldChunk, 0, int((toX-fromX+1)*(toY-fromY+1)))
	for y := fromY; y <= toY; y++ {
		for x := fromX; x <= toX; x++ {
			rle, ok := m.gen.ChunkRLE(x, y)
			if !ok {
				continue
			}
			chunkID := model.ChunkID(x, y)
			tiles, version := m.store.Chunk(chunkID)
			changes := make([]*pb.WorldTile, 0, len(tiles))
			for i := range tiles {
				changes = append(changes, m.tilePB(&tiles[i]))
			}
			chunks = append(chunks, &pb.WorldChunk{
				ChunkId:    chunkID,
				ChunkX:     x,
				ChunkY:     y,
				TerrainRle: rle,
				Version:    version,
				Changes:    changes,
			})
		}
	}
	m.recordViewSub(roleID, cx, cy, radius)
	return m.Info(), chunks, nil
}

// TileDetail 返回单个地块详情。静态地形即使没有动态状态也会返回。
func (m *Manager) TileDetail(ctx context.Context, tileID int64) (*pb.WorldTile, *pb.WorldCity, error) {
	x, z := model.TileCoords(tileID)
	terrain, ok := m.gen.TerrainAt(x, z)
	if !ok {
		return nil, nil, ErrTileNotFound
	}
	if tile := m.store.Tile(tileID); tile != nil {
		city := m.store.City(tile.OwnerRoleID)
		return m.tilePB(tile), m.cityPB(city), nil
	}
	tile := &pb.WorldTile{
		TileId:  tileID,
		X:       x,
		Z:       z,
		Terrain: pb.WorldTerrain(terrain),
	}
	return tile, nil, nil
}

func (m *Manager) createCity(ctx context.Context, roleID int64, roleName string) (*model.City, error) {
	x, z, ok := m.pickSpawn(roleID)
	if !ok {
		return nil, ErrNoSpawn
	}
	tileID := model.TileID(x, z)
	now := time.Now().UnixMilli()
	if roleName == "" {
		roleName = fmt.Sprintf("City-%d", roleID)
	}
	city := &model.City{
		WorldID:       m.opts.WorldID,
		RoleID:        roleID,
		TileID:        tileID,
		X:             x,
		Z:             z,
		MapVersion:    m.opts.MapVersion,
		ConfigVersion: m.opts.WorldConfigVersion,
		Name:          roleName,
		Level:         1,
		CreatedAtMS:   now,
		UpdatedAtMS:   now,
	}
	tile := &model.Tile{
		WorldID:       m.opts.WorldID,
		TileID:        tileID,
		X:             x,
		Z:             z,
		ChunkID:       model.TileChunkID(x, z, m.gen.ChunkSize()),
		MapVersion:    m.opts.MapVersion,
		ConfigVersion: m.opts.WorldConfigVersion,
		OwnerRoleID:   roleID,
		Structure:     uint8(model.StructureMainCity),
		TargetType:    model.TargetPlayerCity,
		Level:         1,
		Version:       1,
		UpdatedAtMS:   now,
	}

	if err := m.repo.InsertCity(ctx, city); err != nil {
		// 并发/重试场景：已有主城时回读并直接复用，保证接口幂等。
		if errors.Is(err, repo.ErrCityExists) {
			if existing, ok, getErr := m.repo.GetCityByRole(ctx, m.opts.WorldID, roleID); getErr == nil && ok {
				m.store.PutCity(existing)
				return existing, nil
			}
		}
		return nil, err
	}
	if err := m.repo.SaveTile(ctx, tile); err != nil {
		_ = m.repo.DeleteCity(ctx, m.opts.WorldID, roleID)
		return nil, err
	}

	m.store.PutCity(city)
	m.store.PutTile(tile)
	if err := m.repo.CacheTile(ctx, tile); err != nil {
		// Mongo 已是权威数据，Redis 缓存失败只告警，不回滚主城。
		log.Warnf("cache world tile role=%d tile=%d: %v", roleID, tileID, err)
	}
	log.Infof("world city created role=%d tile=%d x=%d z=%d", roleID, tileID, x, z)
	return city, nil
}

// pickSpawn 在中心 spawnRadius 方框内做确定性扫描。
// 起点由 roleID 哈希决定，既避免所有玩家挤在一起，又保证重试可复现。
func (m *Manager) pickSpawn(roleID int64) (int32, int32, bool) {
	radius := m.gen.SpawnRadius()
	span := radius*2 + 1
	if span <= 0 {
		return 0, 0, false
	}
	total := int(span) * int(span)
	centerX := m.gen.Width() / 2
	centerZ := m.gen.Height() / 2
	start := int(spawnHash(roleID) % uint64(total))
	for i := 0; i < total; i++ {
		idx := (start + i) % total
		x := centerX - radius + int32(idx%int(span))
		z := centerZ - radius + int32(idx/int(span))
		if x < 0 || z < 0 || x >= m.gen.Width() || z >= m.gen.Height() {
			continue
		}
		tileID := model.TileID(x, z)
		if !m.gen.Passable(x, z) || m.store.CityRoleAt(tileID) != 0 || m.store.Tile(tileID) != nil {
			continue
		}
		return x, z, true
	}
	return 0, 0, false
}

func spawnHash(roleID int64) uint64 {
	v := uint64(roleID) + 0x9e3779b97f4a7c15
	v = (v ^ (v >> 30)) * 0xbf58476d1ce4e5b9
	v = (v ^ (v >> 27)) * 0x94d049bb133111eb
	return v ^ (v >> 31)
}

func (m *Manager) tilePB(tile *model.Tile) *pb.WorldTile {
	terrain := pb.WorldTerrain_WORLD_TERRAIN_PLAIN
	if t, ok := m.gen.TerrainAt(tile.X, tile.Z); ok {
		terrain = pb.WorldTerrain(t)
	}
	garrison := make([]*pb.UnitStack, 0, len(tile.Garrison))
	for _, u := range tile.Garrison {
		garrison = append(garrison, &pb.UnitStack{UnitId: u.UnitID, Count: u.Count, Hp: u.HP, Morale: u.Morale})
	}
	entries := make([]*pb.GarrisonEntryInfo, 0, len(tile.Garrisons))
	for _, g := range tile.Garrisons {
		entries = append(entries, &pb.GarrisonEntryInfo{
			RoleId: g.RoleID, GuildId: g.GuildID, SourceMarchId: g.SourceMarchID,
			Units: m.pbUnits(g.Units), JoinedAtMs: g.JoinedAtMS, Contribution: g.Contribution, Npc: g.NPC,
		})
	}
	targetType := tile.TargetType
	if targetType == model.TargetUnspecified {
		targetType = m.deriveTargetType(tile)
	}
	return &pb.WorldTile{
		TileId:             tile.TileID,
		X:                  tile.X,
		Z:                  tile.Z,
		Terrain:            terrain,
		OwnerRoleId:        tile.OwnerRoleID,
		OwnerGuildId:       tile.OwnerGuildID,
		Structure:          pb.WorldStructure(tile.Structure),
		Level:              int32(tile.Level),
		OccupyRoleId:       tile.OccupyRoleID,
		ProtectUntilMs:     tile.ProtectUntilMS,
		BattleId:           tile.BattleID,
		StateFlags:         tile.StateFlags,
		Version:            tile.Version,
		UpdatedAtMs:        tile.UpdatedAtMS,
		ObjectId:           tile.ObjectID,
		ResourceCurrencyId: tile.ResourceCurrencyID,
		ResourceStock:      m.resourceStockAt(tile, time.Now().UnixMilli()),
		ResourceStockMax:   tile.ResourceStockMax,
		ResourceStockAtMs:  tile.ResourceStockAtMS,
		Garrison:           garrison,
		GarrisonRoleId:     tile.GarrisonRoleID,
		GarrisonGuildId:    tile.GarrisonGuildID,
		Name:               tile.Name,
		Garrisons:          entries,
		MonsterRespawnAtMs: tile.MonsterRespawnAtMS,
		TargetType:         pb.WorldTargetType(targetType),
	}
}

func (m *Manager) cityPB(city *model.City) *pb.WorldCity {
	if city == nil {
		return nil
	}
	return &pb.WorldCity{
		RoleId:  city.RoleID,
		TileId:  city.TileID,
		X:       city.X,
		Z:       city.Z,
		Name:    city.Name,
		Level:   city.Level,
		GuildId: city.GuildID,
	}
}

func maxInt32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func minInt32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

func tileInSlice(tiles []model.Tile, tileID int64) *model.Tile {
	for i := range tiles {
		if tiles[i].TileID == tileID {
			return &tiles[i]
		}
	}
	return nil
}

func normalizeMarch(march *model.March) {
	if march == nil {
		return
	}
	if march.Intent == model.MarchIntentUnspecified {
		march.Intent = model.IntentFromPurpose(march.Purpose)
	}
	if march.Intent == model.MarchIntentUnspecified {
		march.Intent = model.MarchIntentAttack
	}
	if march.Purpose == model.MarchPurposeNone {
		march.Purpose = model.PurposeFromIntent(march.Intent)
	}
	if len(march.Members) == 0 {
		units := model.CloneUnits(march.Units)
		march.Members = []model.MarchMember{{
			RoleID:       march.RoleID,
			GuildID:      march.GuildID,
			LockID:       "",
			ClientSeq:    march.ClientSeq,
			OriginTileID: march.FromTileID,
			Units:        units,
		}}
	}
	for i := range march.Members {
		march.Members[i].Units = model.CloneUnits(march.Members[i].Units)
		if march.Members[i].OriginTileID == 0 {
			march.Members[i].OriginTileID = march.FromTileID
		}
	}
	if march.NextActionAtMS == 0 {
		march.NextActionAtMS = march.ArriveAtMS
	}
}

func normalizeRally(rally *model.Rally) {
	if rally == nil {
		return
	}
	rally.Normalize()
}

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
