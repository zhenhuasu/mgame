package handler

import (
	"context"
	"testing"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/game/model"
	"github.com/zhenhuasu/mgame/game/service"

	pb "github.com/zhenhuasu/mgame/proto"
)

type captureSession struct {
	cellnet.Session
	id   int64
	sent []interface{}
}

func (s *captureSession) ID() int64 { return s.id }

func (s *captureSession) Send(msg interface{}) { s.sent = append(s.sent, msg) }

type testRepo struct {
	role *model.Role
}

func (r *testRepo) LoginWithRoles(context.Context, string, int64, string, string) (*model.User, []model.Role, error) {
	return &model.User{Account: "a"}, nil, nil
}

func (r *testRepo) Load(context.Context, string) (*model.User, bool, error) {
	return &model.User{Account: "a"}, true, nil
}

func (r *testRepo) LoadRoles(context.Context, string) ([]model.Role, error) { return nil, nil }

func (r *testRepo) LoadRole(context.Context, string, int64) (*model.Role, bool, error) {
	return r.role, true, nil
}

func (r *testRepo) LoadRoleByName(context.Context, string) (*model.Role, bool, error) {
	return r.role, true, nil
}

func (r *testRepo) LoadRoleByID(context.Context, int64) (*model.Role, bool, error) {
	return r.role, true, nil
}

func (r *testRepo) CreateRole(context.Context, *model.Role) error { return nil }

func (r *testRepo) UpdateRole(_ context.Context, role *model.Role) error {
	cp := *role
	r.role = &cp
	return nil
}

func (r *testRepo) UpdateRoleTasks(_ context.Context, role *model.Role) error { return nil }

func (r *testRepo) UpdateRoleInventory(_ context.Context, role *model.Role) error { return nil }

func (r *testRepo) UpdateRoleActivities(_ context.Context, role *model.Role) error { return nil }

func (r *testRepo) UpdateRoleWorld(context.Context, *model.Role) error            { return nil }
func (r *testRepo) UpdateRoleGuild(context.Context, int64, int64) (uint64, error) { return 1, nil }

func (r *testRepo) EnsureIndexes(context.Context) error { return nil }

func TestBroadcastEncodedRoutesByUID(t *testing.T) {
	r := &testRepo{role: &model.Role{ID: 7, Account: "a", Name: "r", Level: 1}}
	mgr := service.NewUserManager(service.NewRepos(r), nil, false, service.RoleRules{StartingUnits: []model.RoleWorldUnit{{UnitID: 1001, Count: 10}}})
	s1 := &captureSession{id: 1}
	s2 := &captureSession{id: 2}
	if _, _, err := mgr.Login(context.Background(), s1, 1, "a", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := mgr.Login(context.Background(), s2, 2, "b", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.EnterGame(context.Background(), 1, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.EnterGame(context.Background(), 2, 7); err != nil {
		t.Fatal(err)
	}
	h := New(Deps{Manager: mgr})
	packet := &pb.ForwardS2C{Uid: 0, MsgId: 10, Payload: []byte("x")}
	h.broadcastEncoded(packet, 0)

	if len(s1.sent) != 1 || len(s2.sent) != 1 {
		t.Fatalf("sent=%d/%d", len(s1.sent), len(s2.sent))
	}
	p1, ok := s1.sent[0].(*pb.ForwardS2C)
	if !ok {
		t.Fatalf("session1 packet type=%T", s1.sent[0])
	}
	p2, ok := s2.sent[0].(*pb.ForwardS2C)
	if !ok {
		t.Fatalf("session2 packet type=%T", s2.sent[0])
	}
	if p1.Uid != 1 || p2.Uid != 2 {
		t.Fatalf("routed uids=%d/%d, want 1/2", p1.Uid, p2.Uid)
	}
	if p1.MsgId != 10 || p2.MsgId != 10 || string(p1.Payload) != "x" || string(p2.Payload) != "x" {
		t.Fatalf("packet content mismatch: %+v %+v", p1, p2)
	}
	if packet.Uid != 0 {
		t.Fatalf("template packet mutated uid=%d", packet.Uid)
	}
}

func TestClientReasonDoesNotExposeInternalError(t *testing.T) {
	if got := clientReason(context.Canceled); got != "internal error" {
		t.Fatalf("reason=%q", got)
	}
}
