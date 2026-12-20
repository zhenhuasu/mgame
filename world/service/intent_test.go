package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	pb "github.com/zhenhuasu/mgame/proto"
	"github.com/zhenhuasu/mgame/world/mapgen"
	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/worlddata"
)

// captureNotifier 记录 world 下发的推送和可靠结算事件，便于断言成员维度字段。
type captureNotifier struct {
	events []*pb.WorldEvent
	pushes []interface{}
}

func (c *captureNotifier) PushWorld(_ []int64, msg interface{})  { c.pushes = append(c.pushes, msg) }
func (c *captureNotifier) WorldEvent(_ int64, ev *pb.WorldEvent) { c.events = append(c.events, ev) }

func newDataTestManager(t *testing.T) (*Manager, *fakeRepo, *worlddata.DataConfig) {
	t.Helper()
	data, err := worlddata.LoadAll(filepath.Join("..", "..", "data", "generated"))
	if err != nil {
		t.Fatalf("load world data: %v", err)
	}
	worlds := data.World.All()
	if len(worlds) == 0 {
		t.Fatal("world table empty")
	}
	worldCfg := worlds[0]
	gen, err := mapgen.NewWithObjects(worldCfg, data.Worldobjects.All(), worldCfg.Id, 1, 16)
	if err != nil {
		t.Fatalf("build world map: %v", err)
	}
	r := newFakeRepo()
	r.nextID = 1000
	m := New(worldCfg, gen, r, Options{
		WorldID: worldCfg.Id, MapVersion: 1, MaxViewportRadius: 3,
		March: WorldMarchOptions{MaxPerRole: 5, MaxUnitsPerSide: 5, MaxPathSteps: 200, CollectMaxMs: 10000},
		Rally: WorldRallyOptions{MaxPerRole: 4, MaxMembers: 5, RecruitTTLSeconds: 600},
	})
	m.SetData(data)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.Load(ctx); err != nil {
		t.Fatalf("load manager: %v", err)
	}
	return m, r, data
}

// placeMonsterNextToCity 在城市旁放置可直达的怪物地块，避免依赖实际地图路径可通行。
func placeMonsterNextToCity(t *testing.T, m *Manager, city *pb.WorldCity) *model.Tile {
	t.Helper()
	chunkSize := m.gen.ChunkSize()
	for dx := int32(-2); dx <= 2; dx++ {
		for dz := int32(-2); dz <= 2; dz++ {
			if dx == 0 && dz == 0 {
				continue
			}
			x, z := city.X+dx, city.Z+dz
			if !m.gen.Passable(x, z) {
				continue
			}
			id := model.TileID(x, z)
			if m.store.Tile(id) != nil || m.store.CityRoleAt(id) != 0 {
				continue
			}
			if _, ok := m.gen.ObjectAt(x, z); ok {
				continue
			}
			tile := &model.Tile{
				WorldID: m.opts.WorldID, TileID: id, X: x, Z: z,
				ChunkID: model.TileChunkID(x, z, chunkSize), MapVersion: m.opts.MapVersion,
				TargetType: model.TargetMonster,
				Garrisons:  []model.GarrisonEntry{{NPC: true, Units: []model.UnitStack{{UnitID: 1, Count: 1}}}},
			}
			m.store.PutTile(tile)
			return m.store.Tile(id)
		}
	}
	t.Fatal("no passable tile next to city")
	return nil
}

func firstMonsterObject(t *testing.T, m *Manager) mapgen.Object {
	t.Helper()
	for _, obj := range m.gen.Objects() {
		if obj.Kind == "monster" {
			return obj
		}
	}
	t.Fatal("no monster object in world data")
	return mapgen.Object{}
}

// TestRallyMembersReturnAndSettleByLockID 覆盖创建/加入/发起集结、成员独立返程与 LockID 结算字段。
func TestRallyMembersReturnAndSettleByLockID(t *testing.T) {
	m, _, data := newDataTestManager(t)
	notifier := &captureNotifier{}
	m.SetNotifier(notifier)
	ctx := context.Background()
	_, leaderCity, err := m.Sync(ctx, 1001, "leader")
	if err != nil {
		t.Fatal(err)
	}
	_, memberCity, err := m.Sync(ctx, 1002, "member")
	if err != nil {
		t.Fatal(err)
	}
	if leaderCity.GetTileId() == memberCity.GetTileId() {
		t.Fatal("test cities should be distinct")
	}
	monster := placeMonsterNextToCity(t, m, leaderCity)
	unit := data.Units.All()[0]
	units := []*pb.UnitStack{{UnitId: unit.Id, Count: 1}}
	rally, err := m.RallyCreate(ctx, 1001, 0, &pb.RallyCreateReq{
		TargetTileId: monster.TileID, Intent: pb.MarchIntent_MARCH_INTENT_HUNT,
		Units: units, ClientSeq: 11, LockId: "lock-leader",
	})
	if err != nil {
		t.Fatalf("create rally: %v", err)
	}
	if rally.State != model.RallyRecruiting || len(rally.Members) != 1 {
		t.Fatalf("bad rally: %+v", rally)
	}
	joined, err := m.RallyJoin(ctx, 1002, 0, &pb.RallyJoinReq{
		RallyId: rally.RallyID, Units: units, ClientSeq: 22, LockId: "lock-member",
	})
	if err != nil {
		t.Fatalf("join rally: %v", err)
	}
	if len(joined.Members) != 2 {
		t.Fatalf("members=%d want 2", len(joined.Members))
	}
	// 重复加入应幂等成功，避免 game 重发请求导致误解锁。
	if dup, err := m.RallyJoin(ctx, 1002, 0, &pb.RallyJoinReq{
		RallyId: rally.RallyID, Units: units, ClientSeq: 22, LockId: "lock-member",
	}); err != nil || len(dup.Members) != 2 {
		t.Fatalf("duplicate join: members=%d err=%v", len(dup.Members), err)
	}
	launched, march, err := m.RallyLaunch(ctx, 1001, rally.RallyID, 11)
	if err != nil {
		t.Fatalf("launch rally: %v", err)
	}
	if launched.State != model.RallyLaunched || march.RallyID != rally.RallyID || len(march.Members) != 2 {
		t.Fatalf("bad launch rally=%+v march=%+v", launched, march)
	}
	// 直接驱动返程拆分：每名成员生成独立返程子 March，不共享路径/结算。
	m.startMarchReturn(ctx, march, nil, time.Now().UnixMilli())
	m.mu.Lock()
	var children []*model.March
	for _, mch := range m.marchSvc.AllLocked() {
		if mch.RallyID == rally.RallyID && mch.MarchID != march.MarchID {
			children = append(children, mch)
		}
	}
	m.mu.Unlock()
	if len(children) != 2 {
		t.Fatalf("return children=%d want 2", len(children))
	}
	for _, child := range children {
		m.finishMarch(ctx, child, time.Now().UnixMilli())
	}
	returns := 0
	for _, ev := range notifier.events {
		if ev.Type == pb.WorldEventType_WORLD_EVENT_RETURN && ev.RallyId == rally.RallyID && ev.GetReturn() != nil {
			returns++
			if ev.LockId != "lock-leader" && ev.LockId != "lock-member" {
				t.Fatalf("return event missing lock id: %+v", ev)
			}
		}
	}
	if returns != 2 {
		t.Fatalf("return events=%d want 2", returns)
	}
	if list := m.Rallies(1001); len(list) != 0 {
		t.Fatalf("rally should be retired after march done: %+v", list)
	}
}

// TestMonsterDefeatAndRespawn 验证打怪失败/胜利后的刷新计时与 NPC 守军恢复。
func TestMonsterDefeatAndRespawn(t *testing.T) {
	m, _, _ := newDataTestManager(t)
	ctx := context.Background()
	monster := firstMonsterObject(t, m)
	tile := m.store.Tile(monster.TileID)
	if tile == nil {
		t.Fatalf("monster tile %d not seeded", monster.TileID)
	}
	now := time.Now().UnixMilli()
	m.defeatMonster(ctx, nil, tile, now)
	if tile.MonsterRespawnAtMS != now+monster.RespawnMS || len(tile.Garrisons) != 0 {
		t.Fatalf("bad defeated tile: respawn=%d want=%d garrisons=%d", tile.MonsterRespawnAtMS, now+monster.RespawnMS, len(tile.Garrisons))
	}
	m.respawnMonster(ctx, monster.TileID, now+monster.RespawnMS)
	got := m.store.Tile(monster.TileID)
	if got == nil || got.MonsterRespawnAtMS != 0 || len(got.Garrisons) == 0 || !got.Garrisons[0].NPC {
		t.Fatalf("bad respawned monster: %+v", got)
	}
}

// TestTargetSnapshotIgnoresGarrisonChanges 验证驻军变化不算目标替换，目标身份变化才失败。
func TestTargetSnapshotIgnoresGarrisonChanges(t *testing.T) {
	m, _, _ := newDataTestManager(t)
	monster := firstMonsterObject(t, m)
	tile := m.store.Tile(monster.TileID)
	if tile == nil {
		t.Fatal("monster tile missing")
	}
	snap := m.targetSnapshot(&model.March{ToTileID: tile.TileID}, tile, time.Now().UnixMilli())
	before := len(tile.Garrisons)
	if before == 0 {
		t.Fatal("monster should have initial garrison")
	}
	tile.Garrisons = append(tile.Garrisons, model.GarrisonEntry{RoleID: 2001, Units: []model.UnitStack{{UnitID: 1, Count: 1}}})
	if !m.targetMatches(snap, tile) {
		t.Fatal("garrison change must not invalidate target snapshot")
	}
	tile.TargetType = model.TargetResource
	if m.targetMatches(snap, tile) {
		t.Fatal("target type change should invalidate snapshot")
	}
}
