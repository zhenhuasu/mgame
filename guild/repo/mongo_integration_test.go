package repo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/zhenhuasu/mgame/config"
	dbmongo "github.com/zhenhuasu/mgame/core/mongo"
	"github.com/zhenhuasu/mgame/guild/model"
)

// openIntegrationRepo 连接真实 Mongo（通过 MGAME_TEST_MONGO_URI 启用），使用临时数据库并在结束时清理。
func openIntegrationRepo(t *testing.T) *mongoRepo {
	t.Helper()
	uri := os.Getenv("MGAME_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("set MGAME_TEST_MONGO_URI to run guild Mongo integration tests")
	}
	dbName := fmt.Sprintf("mgame_guild_it_%d", time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cli, err := dbmongo.Open(ctx, config.Mongo{URI: uri, Database: dbName})
	if err != nil {
		t.Fatalf("open test mongo: %v", err)
	}
	t.Cleanup(func() {
		dctx, dcancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer dcancel()
		_ = cli.Database().Drop(dctx)
		_ = cli.Close(dctx)
	})
	return NewMongo(cli.Database()).(*mongoRepo)
}

func testCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func newTestGuild(id int64, name string, leaderID int64) (*model.Guild, model.GuildMember) {
	return &model.Guild{
			ID: id, Name: name, LeaderRoleID: leaderID,
			Level: model.DefaultLevel, JoinMode: model.JoinOpen,
		}, model.GuildMember{
			RoleID: leaderID, RoleName: fmt.Sprintf("role-%d", leaderID), RoleLevel: 10,
		}
}

func TestIntegrationCreateJoinAndCapacity(t *testing.T) {
	r := openIntegrationRepo(t)
	ctx := testCtx(t)
	if err := r.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}

	g1, leader := newTestGuild(1, "G1", 100)
	if err := r.Create(ctx, g1, leader); err != nil {
		t.Fatalf("Create g1: %v", err)
	}
	if g1.MemberCount != 1 || len(g1.Members) != 1 || g1.Members[0].Position != model.PositionLeader {
		t.Fatalf("created g1=%+v", g1)
	}

	dupName, dupNameLeader := newTestGuild(2, "G1", 101)
	if err := r.Create(ctx, dupName, dupNameLeader); !errors.Is(err, ErrGuildNameExists) {
		t.Fatalf("dup name err=%v want ErrGuildNameExists", err)
	}
	if _, ok, err := r.Get(ctx, 2); err != nil || ok {
		t.Fatalf("dup name guild persisted ok=%v err=%v", ok, err)
	}
	dupRole, dupRoleLeader := newTestGuild(3, "G3", 100)
	if err := r.Create(ctx, dupRole, dupRoleLeader); !errors.Is(err, ErrAlreadyInGuild) {
		t.Fatalf("dup role err=%v want ErrAlreadyInGuild", err)
	}
	if _, ok, err := r.Get(ctx, 3); err != nil || ok {
		t.Fatalf("dup role guild persisted ok=%v err=%v", ok, err)
	}

	got, ok, err := r.GetByRole(ctx, 100)
	if err != nil || !ok || got.ID != 1 || len(got.Members) != 1 {
		t.Fatalf("GetByRole=%+v ok=%v err=%v", got, ok, err)
	}
	list, err := r.List(ctx, 0)
	if err != nil || len(list) != 1 || list[0].ID != 1 || len(list[0].Members) != 0 {
		t.Fatalf("List=%+v err=%v", list, err)
	}

	// 并发入会：同一公会上限 2 人，当前 1 人，只能有 1 个角色加入成功
	const attempts = 20
	var success atomic.Int32
	var full atomic.Int32
	var wg sync.WaitGroup
	errCh := make(chan error, attempts)
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			roleID := int64(1000 + i)
			_, err := r.Join(ctx, 1, model.GuildMember{RoleID: roleID, RoleName: fmt.Sprintf("r%d", roleID)}, 2)
			switch {
			case err == nil:
				success.Add(1)
			case errors.Is(err, ErrGuildFull):
				full.Add(1)
			default:
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent join unexpected err: %v", err)
	}
	if success.Load() != 1 || full.Load() != attempts-1 {
		t.Fatalf("success=%d full=%d want 1/%d", success.Load(), full.Load(), attempts-1)
	}
	got, ok, err = r.Get(ctx, 1)
	if err != nil || !ok || got.MemberCount != 2 || len(got.Members) != 2 {
		t.Fatalf("final g1=%+v ok=%v err=%v", got, ok, err)
	}
}

func TestIntegrationMembershipPermissionsAndDisband(t *testing.T) {
	r := openIntegrationRepo(t)
	ctx := testCtx(t)
	if err := r.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}

	g, leader := newTestGuild(1, "G1", 100)
	if err := r.Create(ctx, g, leader); err != nil {
		t.Fatalf("Create: %v", err)
	}
	for _, roleID := range []int64{101, 102, 103} {
		if _, err := r.Join(ctx, 1, model.GuildMember{RoleID: roleID, RoleName: fmt.Sprintf("r%d", roleID)}, 5); err != nil {
			t.Fatalf("Join %d: %v", roleID, err)
		}
	}
	if err := r.SetJoinMode(ctx, 1, 103, model.JoinInviteOnly); !errors.Is(err, ErrNoPermission) {
		t.Fatalf("member SetJoinMode err=%v want ErrNoPermission", err)
	}
	if err := r.SetJoinMode(ctx, 1, 100, model.JoinInviteOnly); err != nil {
		t.Fatalf("leader SetJoinMode: %v", err)
	}
	if _, err := r.Join(ctx, 1, model.GuildMember{RoleID: 104}, 5); !errors.Is(err, ErrJoinClosed) {
		t.Fatalf("Join closed err=%v want ErrJoinClosed", err)
	}
	if _, err := r.AcceptInvite(ctx, 1, model.GuildMember{RoleID: 104, RoleName: "r104"}, 5); err != nil {
		t.Fatalf("AcceptInvite over closed mode: %v", err)
	}

	if _, _, err := r.SetPosition(ctx, 1, 103, 101, model.PositionVice); !errors.Is(err, ErrNoPermission) {
		t.Fatalf("member SetPosition err=%v want ErrNoPermission", err)
	}
	if got, changed, err := r.SetPosition(ctx, 1, 100, 101, model.PositionVice); err != nil || !changed {
		t.Fatalf("SetPosition vice changed=%v err=%v guild=%+v", changed, err, got)
	}
	if _, changed, err := r.SetPosition(ctx, 1, 100, 101, model.PositionVice); err != nil || changed {
		t.Fatalf("SetPosition idempotent changed=%v err=%v", changed, err)
	}
	if _, _, err := r.SetPosition(ctx, 1, 100, 102, model.PositionVice); err != nil {
		t.Fatalf("set second vice: %v", err)
	}

	// 副会长可踢成员，但不能踢会长或其他副会长
	if _, err := r.Kick(ctx, 1, 101, 103); err != nil {
		t.Fatalf("vice kick member: %v", err)
	}
	if _, err := r.Kick(ctx, 1, 101, 100); !errors.Is(err, ErrNoPermission) {
		t.Fatalf("vice kick leader err=%v", err)
	}
	if _, err := r.Kick(ctx, 1, 101, 102); !errors.Is(err, ErrNoPermission) {
		t.Fatalf("vice kick vice err=%v", err)
	}
	if _, err := r.Leave(ctx, 1, 100); !errors.Is(err, ErrLeaderCannotLeave) {
		t.Fatalf("leader leave err=%v", err)
	}

	if got, err := r.Transfer(ctx, 1, 100, 101); err != nil {
		t.Fatalf("Transfer: %v", err)
	} else {
		if got.LeaderRoleID != 101 || got.MemberCount != 4 {
			t.Fatalf("after transfer leader=%d count=%d", got.LeaderRoleID, got.MemberCount)
		}
		positions := map[int64]int32{}
		for _, mb := range got.Members {
			positions[mb.RoleID] = mb.Position
		}
		if positions[100] != model.PositionMember || positions[101] != model.PositionLeader {
			t.Fatalf("positions after transfer=%v", positions)
		}
	}
	if _, err := r.Leave(ctx, 1, 100); err != nil {
		t.Fatalf("old leader leave: %v", err)
	}
	if _, err := r.Leave(ctx, 1, 101); !errors.Is(err, ErrLeaderCannotLeave) {
		t.Fatalf("new leader leave err=%v", err)
	}

	// 非会长不能解散；会长解散返回删除前成员快照并彻底移除文档
	if _, err := r.Disband(ctx, 1, 102); !errors.Is(err, ErrNoPermission) {
		t.Fatalf("vice disband err=%v", err)
	}
	snap, err := r.Disband(ctx, 1, 101)
	if err != nil {
		t.Fatalf("Disband: %v", err)
	}
	if snap == nil || snap.ID != 1 || len(snap.Members) != 3 {
		t.Fatalf("disband snapshot=%+v", snap)
	}
	if _, ok, err := r.Get(ctx, 1); err != nil || ok {
		t.Fatalf("disbanded guild still exists ok=%v err=%v", ok, err)
	}
	if _, ok, err := r.GetByRole(ctx, 102); err != nil || ok {
		t.Fatalf("disbanded member still resolvable ok=%v err=%v", ok, err)
	}
}

func oldGuildRaw(id int64, name string, leaderID int64, memberCount int32, members []any) bson.M {
	now := testTime(0)
	doc := bson.M{
		"guild_id": id, "name": name, "leader_role_id": leaderID,
		"level": model.DefaultLevel, "join_mode": model.JoinOpen,
		"member_count": memberCount, "notice": "", "created_at": now, "updated_at": now,
	}
	if members != nil {
		doc["members"] = members
	}
	return doc
}

func TestIntegrationMigrateLegacy(t *testing.T) {
	r := openIntegrationRepo(t)
	ctx := testCtx(t)

	// old guild2 已部分内嵌 role 201（模拟迁移前已有新字段的混合状态）
	_, err := r.guilds.InsertMany(ctx, []any{
		oldGuildRaw(1, "G1", 100, 1, nil),
		oldGuildRaw(2, "G2", 200, 1, []any{
			bson.M{"role_id": int64(201), "role_name": "embedded", "role_level": int32(3), "position": model.PositionMember, "joined_at": testTime(1)},
		}),
	})
	if err != nil {
		t.Fatalf("insert old guilds: %v", err)
	}
	_, err = r.legacy.InsertMany(ctx, []any{
		legacyMemberDoc{GuildID: 1, RoleID: 100, RoleName: "leader1", Position: model.PositionLeader},
		legacyMemberDoc{GuildID: 1, RoleID: 101, RoleName: "m1", Position: model.PositionMember},
		legacyMemberDoc{GuildID: 2, RoleID: 200, RoleName: "leader2", Position: model.PositionLeader},
		legacyMemberDoc{GuildID: 2, RoleID: 202, RoleName: "m2", Position: model.PositionMember},
	})
	if err != nil {
		t.Fatalf("insert legacy members: %v", err)
	}

	if err := r.MigrateLegacy(ctx); err != nil {
		t.Fatalf("MigrateLegacy: %v", err)
	}
	names, err := r.db.ListCollectionNames(ctx, bson.M{"name": colLegacyMembers})
	if err != nil || len(names) != 0 {
		t.Fatalf("legacy collection still exists names=%v err=%v", names, err)
	}
	if err := r.MigrateLegacy(ctx); err != nil {
		t.Fatalf("second MigrateLegacy (idempotent): %v", err)
	}
	if err := r.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes after migrate: %v", err)
	}

	g1, ok, err := r.Get(ctx, 1)
	if err != nil || !ok || g1.MemberCount != 2 || len(g1.Members) != 2 || g1.LeaderRoleID != 100 {
		t.Fatalf("migrated g1=%+v ok=%v err=%v", g1, ok, err)
	}
	g2, ok, err := r.Get(ctx, 2)
	if err != nil || !ok || g2.MemberCount != 3 || len(g2.Members) != 3 || g2.LeaderRoleID != 200 {
		t.Fatalf("migrated g2=%+v ok=%v err=%v", g2, ok, err)
	}
	if _, ok, err := r.GetByRole(ctx, 101); err != nil || !ok {
		t.Fatalf("migrated role 101 lookup ok=%v err=%v", ok, err)
	}
	if err := r.Create(ctx, &model.Guild{ID: 3, Name: "G3", LeaderRoleID: 101}, model.GuildMember{RoleID: 101}); !errors.Is(err, ErrAlreadyInGuild) {
		t.Fatalf("unique index after migration err=%v", err)
	}
}

func TestIntegrationMigrateLegacyFailureKeepsLegacy(t *testing.T) {
	r := openIntegrationRepo(t)
	ctx := testCtx(t)
	if _, err := r.guilds.InsertOne(ctx, oldGuildRaw(1, "G1", 100, 1, nil)); err != nil {
		t.Fatalf("insert old guild: %v", err)
	}
	if _, err := r.legacy.InsertOne(ctx, legacyMemberDoc{GuildID: 99, RoleID: 100, Position: model.PositionLeader}); err != nil {
		t.Fatalf("insert legacy: %v", err)
	}
	if err := r.MigrateLegacy(ctx); err == nil {
		t.Fatal("expected migration error")
	}
	names, lerr := r.db.ListCollectionNames(ctx, bson.M{"name": colLegacyMembers})
	if lerr != nil || len(names) != 1 {
		t.Fatalf("legacy collection should remain names=%v err=%v", names, lerr)
	}
	g, ok, gerr := r.Get(ctx, 1)
	if gerr != nil || !ok {
		t.Fatalf("old guild missing after failed migration ok=%v err=%v", ok, gerr)
	}
	if len(g.Members) != 0 || g.MemberCount != 1 {
		t.Fatalf("old guild unexpectedly modified: %+v", g)
	}
}
