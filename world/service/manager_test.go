package service

import (
	"context"
	"testing"

	"github.com/zhenhuasu/mgame/world/mapgen"
	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/world/repo"

	worldpb "github.com/zhenhuasu/mgame/worlddata/pb"
)

type fakeRepo struct {
	tiles  map[int64]model.Tile
	cities map[int64]model.City
	meta   *model.WorldMeta
	// nextID 非 0 时按自增返回 ID；为 0 保持旧的固定返回 1 行为兼容既有测试。
	nextID int64
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{tiles: map[int64]model.Tile{}, cities: map[int64]model.City{}}
}

func (r *fakeRepo) EnsureIndexes(context.Context) error { return nil }
func (r *fakeRepo) LoadWorldMeta(context.Context, int64) (*model.WorldMeta, bool, error) {
	if r.meta == nil {
		return nil, false, nil
	}
	return r.meta, true, nil
}
func (r *fakeRepo) SaveWorldMeta(_ context.Context, meta *model.WorldMeta) error {
	copied := *meta
	r.meta = &copied
	return nil
}
func (r *fakeRepo) LoadTiles(context.Context, int64) ([]model.Tile, error) {
	out := make([]model.Tile, 0, len(r.tiles))
	for _, t := range r.tiles {
		out = append(out, t)
	}
	return out, nil
}
func (r *fakeRepo) LoadCities(context.Context, int64) ([]model.City, error) {
	out := make([]model.City, 0, len(r.cities))
	for _, c := range r.cities {
		out = append(out, c)
	}
	return out, nil
}
func (r *fakeRepo) UpdateCityGuild(_ context.Context, _, roleID, guildID int64) error {
	if c, ok := r.cities[roleID]; ok {
		c.GuildID = guildID
		r.cities[roleID] = c
	}
	return nil
}
func (r *fakeRepo) GetCityByRole(_ context.Context, _, roleID int64) (*model.City, bool, error) {
	c, ok := r.cities[roleID]
	if !ok {
		return nil, false, nil
	}
	return &c, true, nil
}
func (r *fakeRepo) GetTile(_ context.Context, _, tileID int64) (*model.Tile, bool, error) {
	t, ok := r.tiles[tileID]
	if !ok {
		return nil, false, nil
	}
	return &t, true, nil
}
func (r *fakeRepo) InsertCity(_ context.Context, c *model.City) error {
	if _, ok := r.cities[c.RoleID]; ok {
		return repo.ErrCityExists
	}
	for _, existing := range r.cities {
		if existing.TileID == c.TileID {
			return repo.ErrCityExists
		}
	}
	r.cities[c.RoleID] = *c
	return nil
}
func (r *fakeRepo) DeleteCity(_ context.Context, _, roleID int64) error {
	delete(r.cities, roleID)
	return nil
}
func (r *fakeRepo) SaveTile(_ context.Context, t *model.Tile) error {
	r.tiles[t.TileID] = *t
	return nil
}
func (r *fakeRepo) SaveTiles(_ context.Context, tiles []*model.Tile) error {
	for _, tile := range tiles {
		r.tiles[tile.TileID] = *tile
	}
	return nil
}
func (r *fakeRepo) CacheTile(context.Context, *model.Tile) error    { return nil }
func (r *fakeRepo) CacheTiles(context.Context, []*model.Tile) error { return nil }

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	cfg := &worldpb.World{
		Id: 1, Width: 64, Height: 64, Seed: 20260101,
		WaterThreshold: 20, ForestThreshold: 60, MountainThreshold: 85,
		Octaves: 4, NoiseScale: 48, SpawnRadius: 8,
	}
	gen, err := mapgen.New(cfg, 1, 1, 16)
	if err != nil {
		t.Fatal(err)
	}
	r := newFakeRepo()
	m := New(cfg, gen, r, Options{WorldID: 1, MapVersion: 1, MaxViewportRadius: 3})
	if err := m.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSyncCreatesIdempotentCity(t *testing.T) {
	m := newTestManager(t)
	ctx := context.Background()

	info, city, err := m.Sync(ctx, 1001, "role-1001")
	if err != nil {
		t.Fatal(err)
	}
	if info.GetWorldId() != 1 || info.GetWidth() != 64 || info.GetTerrainHash() == "" {
		t.Fatalf("bad world info: %+v", info)
	}
	if city == nil || city.GetRoleId() != 1001 || city.GetTileId() == 0 {
		t.Fatalf("bad city: %+v", city)
	}
	x, z := model.TileCoords(city.GetTileId())
	if !m.gen.Passable(x, z) {
		t.Fatalf("city spawned on impassable tile %d,%d", x, z)
	}

	_, again, err := m.Sync(ctx, 1001, "role-1001")
	if err != nil {
		t.Fatal(err)
	}
	if again.GetTileId() != city.GetTileId() {
		t.Fatalf("sync not idempotent: %d != %d", again.GetTileId(), city.GetTileId())
	}
}

func TestViewportAndTileDetail(t *testing.T) {
	m := newTestManager(t)
	ctx := context.Background()
	_, city, err := m.Sync(ctx, 1002, "role-1002")
	if err != nil {
		t.Fatal(err)
	}

	_, chunks, err := m.Viewport(ctx, 1002, 0, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) == 0 {
		t.Fatal("empty viewport")
	}
	found := false
	for _, chunk := range chunks {
		if chunk.GetChunkId() == model.TileChunkID(city.GetX(), city.GetZ(), 16) {
			found = true
		}
	}
	if !found {
		t.Fatal("city chunk missing from viewport")
	}

	tile, gotCity, err := m.TileDetail(ctx, city.GetTileId())
	if err != nil {
		t.Fatal(err)
	}
	if tile.GetOwnerRoleId() != 1002 || gotCity.GetRoleId() != 1002 {
		t.Fatalf("bad tile detail: tile=%+v city=%+v", tile, gotCity)
	}
}

func (r *fakeRepo) NextID(context.Context, int64, string) (int64, error) {
	if r.nextID != 0 {
		r.nextID++
		return r.nextID, nil
	}
	return 1, nil
}
func (r *fakeRepo) LoadActiveMarches(context.Context, int64) ([]model.March, error) {
	return nil, nil
}
func (r *fakeRepo) SaveMarch(context.Context, *model.March) error        { return nil }
func (r *fakeRepo) CacheMarch(context.Context, *model.March) error       { return nil }
func (r *fakeRepo) DeleteMarchCache(context.Context, int64, int64) error { return nil }
func (r *fakeRepo) LoadActiveBattles(context.Context, int64) ([]model.Battle, error) {
	return nil, nil
}
func (r *fakeRepo) GetBattle(context.Context, int64, int64) (*model.Battle, bool, error) {
	return nil, false, nil
}

// Rally 仓储方法仅用于满足接口；当前测试不校验集结持久化。
func (r *fakeRepo) LoadActiveRallies(context.Context, int64) ([]model.Rally, error) { return nil, nil }
func (r *fakeRepo) GetRally(context.Context, int64, int64) (*model.Rally, bool, error) {
	return nil, false, nil
}
func (r *fakeRepo) SaveRally(context.Context, *model.Rally) error                 { return nil }
func (r *fakeRepo) DeleteRally(context.Context, int64, int64) error               { return nil }
func (r *fakeRepo) SaveBattle(context.Context, *model.Battle) error               { return nil }
func (r *fakeRepo) CacheBattle(context.Context, *model.Battle) error              { return nil }
func (r *fakeRepo) DeleteBattleCache(context.Context, int64, int64) error         { return nil }
func (r *fakeRepo) SaveBattleCommand(context.Context, *model.BattleCommand) error { return nil }
func (r *fakeRepo) LoadBattleCommands(context.Context, int64) ([]model.BattleCommand, error) {
	return nil, nil
}
func (r *fakeRepo) SaveBattleReplayFrame(context.Context, *model.BattleReplayFrame) error { return nil }
func (r *fakeRepo) LoadBattleReplayFrames(context.Context, int64, int32, int32) ([]model.BattleReplayFrame, error) {
	return nil, nil
}
func (r *fakeRepo) SaveOutbox(context.Context, *model.OutboxEvent) error { return nil }
func (r *fakeRepo) ListOutbox(context.Context, int64, int) ([]model.OutboxEvent, error) {
	return nil, nil
}
func (r *fakeRepo) AckOutbox(context.Context, int64) error { return nil }
func (r *fakeRepo) MarkOutboxAttempt(context.Context, int64, int32, int64) error {
	return nil
}
func (r *fakeRepo) MarkOutboxDead(context.Context, int64, string) error { return nil }

func TestWorldMetaMismatchFailsFast(t *testing.T) {
	m := newTestManager(t)
	r := m.repo.(*fakeRepo)
	r.meta = &model.WorldMeta{WorldID: 1, MapVersion: 2, WorldConfigVersion: 1, TerrainHash: "other"}
	if err := m.Load(context.Background()); err == nil {
		t.Fatal("expected world meta mismatch")
	}
}
