package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/world/model"
	"github.com/zhenhuasu/mgame/world/service/internal/battle"
	"github.com/zhenhuasu/mgame/world/service/internal/outbox"
	"github.com/zhenhuasu/mgame/world/service/internal/pathpool"
	"github.com/zhenhuasu/mgame/world/service/internal/persist"
	"github.com/zhenhuasu/mgame/world/service/internal/timer"
)

func TestMarchDueIndexOrdersAndPopsDue(t *testing.T) {
	idx := timer.New(4)
	idx.ScheduleMarch(&model.March{MarchID: 1, RoleID: 10, State: model.MarchMarching, ArriveAtMS: 200, Version: 1})
	idx.ScheduleMarch(&model.March{MarchID: 2, RoleID: 11, State: model.MarchCollecting, CollectEndMS: 100, Version: 2})
	idx.ScheduleMarch(&model.March{MarchID: 3, RoleID: 12, State: model.MarchReturning, ReturnArriveMS: 150, Version: 3})
	idx.ScheduleMarch(&model.March{MarchID: 4, RoleID: 13, State: model.MarchCancelled})

	if got := idx.PopDue(99); len(got) != 0 {
		t.Fatalf("early pop=%+v", got)
	}
	got := idx.PopDue(150)
	if len(got) != 2 {
		t.Fatalf("pop at 150 = %d, want 2", len(got))
	}
	if got[0].TargetID != 2 || got[0].DueMS != 100 || got[1].TargetID != 3 || got[1].DueMS != 150 {
		t.Fatalf("unexpected due order: %+v", got)
	}
	rest := idx.PopDue(200)
	if len(rest) != 1 || rest[0].TargetID != 1 || rest[0].State != model.MarchMarching || rest[0].Version != 1 {
		t.Fatalf("unexpected remaining due: %+v", rest)
	}
	if again := idx.PopDue(1000); len(again) != 0 {
		t.Fatalf("unexpected stale due: %+v", again)
	}
}

type straightGrid struct{}

func (straightGrid) Width() int32               { return 8 }
func (straightGrid) Height() int32              { return 8 }
func (straightGrid) Passable(int32, int32) bool { return true }
func (straightGrid) Blocked(int32, int32) bool  { return false }

func TestPathPoolRunsOnWorker(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool := pathpool.New(2)
	pool.Start(ctx)
	steps, err := pool.Find(ctx, straightGrid{}, 0, 0, 3, 0, 32)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) < 4 || steps[0] != 0 || steps[1] != 0 || steps[len(steps)-2] != 3 || steps[len(steps)-1] != 0 {
		t.Fatalf("unexpected path: %v", steps)
	}
}

type recordingRepo struct {
	*fakeRepo
	mu         sync.Mutex
	battleVers []uint32
	frames     []model.BattleReplayFrame
	failSaves  int
	block      chan uint32
	release    chan struct{}
}

func (r *recordingRepo) SaveBattle(_ context.Context, b *model.Battle) error {
	if r.block != nil {
		r.block <- b.Version
		<-r.release
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failSaves > 0 {
		r.failSaves--
		return errors.New("save failed")
	}
	r.battleVers = append(r.battleVers, b.Version)
	return nil
}

func (r *recordingRepo) SaveBattleReplayFrame(_ context.Context, f *model.BattleReplayFrame) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.frames = append(r.frames, *f)
	return nil
}

func (r *recordingRepo) snapshotVersions() []uint32 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]uint32(nil), r.battleVers...)
}

func TestPersistLatestBattleWinsAcrossFlush(t *testing.T) {
	r := &recordingRepo{
		fakeRepo: newFakeRepo(),
		block:    make(chan uint32, 1),
		release:  make(chan struct{}),
	}
	p := persist.New(r, 1, 4, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.Start(ctx)

	p.MarkBattle(&model.Battle{BattleID: 1, Version: 1, State: model.BattleRunning})
	done := make(chan struct{})
	go func() {
		p.Flush(ctx)
		close(done)
	}()
	select {
	case v := <-r.block:
		if v != 1 {
			t.Fatalf("first saved version=%d", v)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first flush did not start")
	}
	p.MarkBattle(&model.Battle{BattleID: 1, Version: 2, State: model.BattleRunning})
	close(r.release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("flush did not finish")
	}
	if got := p.Depth(); got == 0 {
		t.Fatal("newer battle snapshot was dropped from dirty queue")
	}
	p.Shutdown(context.Background())
	got := r.snapshotVersions()
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("saved versions=%v, want [1 2]", got)
	}
}

func TestPersistRetriesFailedBattle(t *testing.T) {
	r := &recordingRepo{fakeRepo: newFakeRepo(), failSaves: 1}
	p := persist.New(r, 1, 4, time.Hour)
	ctx := context.Background()
	p.MarkBattle(&model.Battle{BattleID: 7, Version: 3, State: model.BattleRunning})
	p.Flush(ctx)
	if p.Depth() != 1 {
		t.Fatalf("failed battle not requeued: depth=%d", p.Depth())
	}
	p.Flush(ctx)
	if p.Depth() != 0 {
		t.Fatalf("retried battle still dirty: depth=%d", p.Depth())
	}
	if got := r.snapshotVersions(); len(got) != 1 || got[0] != 3 {
		t.Fatalf("saved versions=%v, want [3]", got)
	}
}

func TestCheckpointIsIdempotentPerTickAndSetsExpiry(t *testing.T) {
	r := &recordingRepo{fakeRepo: newFakeRepo()}
	p := persist.New(r, 1, 4, time.Hour)
	svc := battle.New(&sync.Mutex{}, battle.Options{
		WorldID: 1, MapVersion: 1, ConfigVersion: 1, Shards: 1,
		ReplayEnabled: true, CheckpointTicks: 1, ReplayRetention: 24 * time.Hour,
	}, r, p, battle.Data{}, nil, nil, nil)
	b := &model.Battle{BattleID: 9, State: model.BattleRunning, ServerTick: 5, Version: 1}
	now := time.Now().UnixMilli()
	svc.SaveCheckpointLocked(context.Background(), b, now)
	svc.SaveCheckpointLocked(context.Background(), b, now+1)
	p.FlushSync(context.Background())
	if len(r.frames) != 1 {
		t.Fatalf("checkpoint frames=%d, want 1", len(r.frames))
	}
	frame := r.frames[0]
	if frame.ExpireAt.IsZero() || time.Until(frame.ExpireAt) < 23*time.Hour {
		t.Fatalf("bad replay expiry: %v", frame.ExpireAt)
	}
	if b.LastCheckpointTick != 5 || b.LastCheckpointMS != now {
		t.Fatalf("checkpoint markers tick=%d ms=%d", b.LastCheckpointTick, b.LastCheckpointMS)
	}
}

func TestBattleShardBucketsTrackPutAndRemove(t *testing.T) {
	m := newTestManager(t)
	b1 := &model.Battle{BattleID: 1, TileID: 101, State: model.BattleRunning}
	b2 := &model.Battle{BattleID: 2, TileID: 102, State: model.BattleRunning}
	m.battleSvc.PutLocked(b1)
	m.battleSvc.PutLocked(b2)
	s1 := m.battleSvc.ShardIndex(b1.BattleID)
	s2 := m.battleSvc.ShardIndex(b2.BattleID)
	if s1 == s2 {
		t.Fatalf("expected different shards for 1 and 2, both %d", s1)
	}
	if !m.battleSvc.InShardLocked(s1, b1.BattleID) {
		t.Fatal("battle 1 missing from its shard")
	}
	if !m.battleSvc.InShardLocked(s2, b2.BattleID) {
		t.Fatal("battle 2 missing from its shard")
	}
	m.battleSvc.RemoveLocked(b1)
	if m.battleSvc.InShardLocked(s1, b1.BattleID) {
		t.Fatal("battle 1 still in shard after removal")
	}
	if m.battleSvc.HasLocked(b1.BattleID) {
		t.Fatal("battle 1 still in main map after removal")
	}
}

func TestPathPoolCacheAndLimit(t *testing.T) {
	ctx := context.Background()
	pool := pathpool.New(1)
	if _, err := pool.Find(ctx, straightGrid{}, 0, 0, 2, 2, pathpool.MaxPathSteps+1); !errors.Is(err, pathpool.ErrPathTooLong) {
		t.Fatalf("max steps err=%v, want pathpool.ErrPathTooLong", err)
	}
	steps, err := pool.Find(ctx, straightGrid{}, 0, 0, 2, 2, 8)
	if err != nil || len(steps) == 0 {
		t.Fatalf("first find steps=%v err=%v", steps, err)
	}
	steps[0] = 99
	again, err := pool.Find(ctx, straightGrid{}, 0, 0, 2, 2, 8)
	if err != nil || len(again) == 0 || again[0] != 0 {
		t.Fatalf("cached find steps=%v err=%v", again, err)
	}
}

func TestOutboxBackoffGrowsAndCaps(t *testing.T) {
	svc := outbox.New(outbox.Options{Retry: 2 * time.Second}, nil, nil)
	now := int64(1_000_000)
	first := svc.NextRetryMS(model.OutboxEvent{EventID: 7, Attempts: 0}, now) - now
	fifth := svc.NextRetryMS(model.OutboxEvent{EventID: 7, Attempts: 5}, now) - now
	if first < 2000 || fifth <= first || fifth > int64((5*time.Minute).Milliseconds())*2 {
		t.Fatalf("unexpected backoff first=%d fifth=%d", first, fifth)
	}
}

func TestBattleRewardsAttackerOnly(t *testing.T) {
	m := newBattleTestManager(t)
	for _, obj := range m.gen.Objects() {
		if len(obj.BattleRewards) == 0 {
			continue
		}
		got := m.battleRewards(obj.TileID, 1)
		if len(got) == 0 || got[0].Count <= 0 {
			t.Fatalf("attacker rewards missing for object %s: %+v", obj.Kind, got)
		}
		if def := m.battleRewards(obj.TileID, 2); len(def) != 0 {
			t.Fatalf("defender received rewards: %+v", def)
		}
		return
	}
	t.Fatal("no rewarded object configured")
}

func TestGuildMembershipCleanupOnlyOnDisband(t *testing.T) {
	m := newTestManager(t)
	ctx := context.Background()
	_, cityPB, err := m.Sync(ctx, 1001, "r")
	if err != nil {
		t.Fatal(err)
	}
	cityTile := cityPB.GetTileId()
	objTile := model.TileID(1, 1)
	city := m.store.City(1001)
	city.GuildID = 9
	m.store.PutCity(city)
	ox, oz := model.TileCoords(objTile)
	fort := &model.Tile{WorldID: 1, TileID: objTile, X: ox, Z: oz, ChunkID: model.TileChunkID(ox, oz, 16),
		Structure: uint8(model.StructureFort), OwnerGuildID: 9, OwnerRoleID: 1002,
		GarrisonGuildID: 9, Garrison: []model.UnitStack{{UnitID: 1, Count: 2}}, StateFlags: 1, Version: 1}
	m.store.PutTile(fort)

	if err := m.SyncGuild(ctx, 1001, 9, 0, 0, 3); err != nil {
		t.Fatal(err)
	}
	if got := m.store.Tile(objTile); got.OwnerGuildID != 9 || got.GarrisonGuildID != 9 {
		t.Fatalf("individual leave must not clean guild territory: %+v", got)
	}
	if c := m.store.City(1001); c == nil || c.GuildID != 0 {
		t.Fatalf("city guild not updated: %+v", c)
	}
	m.mu.Lock()
	testMarch := &model.March{MarchID: 77, RoleID: 1001, GuildID: 9, State: model.MarchArriving, Version: 1}
	m.marchSvc.PutLocked(testMarch)
	testBattle := &model.Battle{BattleID: 88, TileID: objTile, State: model.BattleRunning, AttackerRoleID: 1001, AttackerGuildID: 8, DefenderGuildID: 9, Version: 1}
	m.battleSvc.PutLocked(testBattle)
	m.mu.Unlock()
	if err := m.SyncGuild(ctx, 1001, 9, 0, 2, 0); err != nil {
		t.Fatal(err)
	}
	if testMarch.GuildID != 0 {
		t.Fatalf("active march retained disbanded guild: %+v", testMarch)
	}
	if testBattle.DefenderGuildID != 0 || testBattle.AttackerGuildID != 8 {
		t.Fatalf("active battle guild not neutralized: %+v", testBattle)
	}
	got := m.store.Tile(objTile)
	if got.OwnerGuildID != 0 || got.GarrisonGuildID != 0 || len(got.Garrison) != 0 || got.OwnerRoleID != 0 || got.StateFlags != 0 {
		t.Fatalf("fort not neutralized: %+v", got)
	}
	if gotCity := m.store.Tile(cityTile); gotCity == nil || gotCity.OwnerRoleID != 1001 {
		t.Fatalf("personal city tile deleted/neutralized: %+v", gotCity)
	}
}
