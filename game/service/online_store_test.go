package service

import (
	"testing"

	cellnet "github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/game/model"
)

type indexedSession struct {
	cellnet.Session
	id int64
}

func (s indexedSession) ID() int64 { return s.id }

func TestOnlineStoreIndexesRoleAndSession(t *testing.T) {
	s := newOnlineStore()
	role := &model.Role{ID: 7}
	ou := &OnlineUser{UID: 1, Account: "a", User: &model.User{Account: "a"}, Session: indexedSession{id: 100}}
	s.Put(ou)
	s.SetRole(ou, role)

	if uid, ok := s.FindByRole(7); !ok || uid != 1 {
		t.Fatalf("find role = %d,%v", uid, ok)
	}
	if got, ok := s.OnlineRole(1); !ok || got != role {
		t.Fatalf("online role = %v,%v", got, ok)
	}

	s.SetSession(ou, indexedSession{id: 200})
	if removed := s.RemoveBySession(100); len(removed) != 0 {
		t.Fatalf("old session removed=%v", removed)
	}
	if removed := s.RemoveBySession(200); len(removed) != 1 || removed[0] != 1 {
		t.Fatalf("new session removed=%v", removed)
	}
	if _, ok := s.FindByRole(7); ok {
		t.Fatal("role index not removed")
	}
	if s.Len() != 0 {
		t.Fatalf("len=%d", s.Len())
	}
}

func TestOnlineStoreReplaceRoleAndUser(t *testing.T) {
	s := newOnlineStore()
	ou := &OnlineUser{UID: 1, Account: "a", User: &model.User{Account: "a"}}
	s.Put(ou)
	s.SetRole(ou, &model.Role{ID: 7})
	s.SetRole(ou, &model.Role{ID: 8})

	if _, ok := s.FindByRole(7); ok {
		t.Fatal("old role index not removed")
	}
	if uid, ok := s.FindByRole(8); !ok || uid != 1 {
		t.Fatalf("new role index = %d,%v", uid, ok)
	}

	next := &OnlineUser{UID: 1, Account: "a", User: &model.User{Account: "a", OnlineRole: &model.Role{ID: 9}}}
	s.Put(next)
	if _, ok := s.FindByRole(8); ok {
		t.Fatal("replaced user role index not removed")
	}
	if uid, ok := s.FindByRole(9); !ok || uid != 1 {
		t.Fatalf("replacement role index = %d,%v", uid, ok)
	}
}
