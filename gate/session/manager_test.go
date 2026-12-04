package session

import (
	"testing"
	"time"

	"github.com/davyxu/cellnet"
)

func TestLoginAttemptLifecycle(t *testing.T) {
	m := New(time.Minute)
	id := m.NewLoginAttempt(1, 10)

	p, ok := m.TakeLoginAttempt(id)
	if !ok {
		t.Fatal("pending login not found")
	}
	if p.UID != 1 || p.SessionID != 10 || p.LoginID != id {
		t.Fatalf("unexpected pending login: %+v", p)
	}
	if _, ok := m.TakeLoginAttempt(id); ok {
		t.Fatal("pending login should be removed after take")
	}
}

func TestCancelLoginAttemptsByUID(t *testing.T) {
	m := New(time.Minute)
	uid1a := m.NewLoginAttempt(1, 10)
	uid1b := m.NewLoginAttempt(1, 11)
	uid2 := m.NewLoginAttempt(2, 10)

	m.CancelLoginAttemptsByUID(1)

	if _, ok := m.TakeLoginAttempt(uid1a); ok {
		t.Fatal("uid1 session10 pending should be cancelled")
	}
	if _, ok := m.TakeLoginAttempt(uid1b); ok {
		t.Fatal("uid1 session11 pending should be cancelled")
	}
	if _, ok := m.TakeLoginAttempt(uid2); !ok {
		t.Fatal("uid2 pending should remain")
	}
}

func TestCancelLoginAttemptsBySession(t *testing.T) {
	m := New(time.Minute)
	sid1uid1 := m.NewLoginAttempt(1, 10)
	sid1uid2 := m.NewLoginAttempt(2, 10)
	sid2uid1 := m.NewLoginAttempt(1, 11)

	m.CancelLoginAttemptsBySession(10)

	if _, ok := m.TakeLoginAttempt(sid1uid1); ok {
		t.Fatal("session10 uid1 pending should be cancelled")
	}
	if _, ok := m.TakeLoginAttempt(sid1uid2); ok {
		t.Fatal("session10 uid2 pending should be cancelled")
	}
	if _, ok := m.TakeLoginAttempt(sid2uid1); !ok {
		t.Fatal("session11 pending should remain")
	}
}

func TestTouchRefreshesExpiredSession(t *testing.T) {
	m := New(time.Minute)
	info := &LoginInfo{SessionID: 10, UID: 1, LoginAt: time.Now().Add(-2 * time.Second)}
	info.lastTouchUnix.Store(time.Now().Add(-2 * time.Second).UnixNano())
	info.expireAtUnix.Store(time.Now().Add(-time.Second).UnixNano())
	m.byUID[1] = info
	m.bySession[10] = 1

	if !m.Expired(10) {
		t.Fatal("session should be expired before touch")
	}
	m.Touch(10)
	if m.Expired(10) {
		t.Fatal("session should be refreshed after touch")
	}
}

func TestLoginCancelsPendingForUID(t *testing.T) {
	m := New(time.Minute)
	id := m.NewLoginAttempt(1, 10)

	info := &LoginInfo{UID: 1, Account: "a"}
	m.Login(&fakeSession{id: 11}, info)

	if _, ok := m.TakeLoginAttempt(id); ok {
		t.Fatal("pending login should be cancelled by new login")
	}
	if info.SessionID != 11 {
		t.Fatalf("login info session id = %d, want 11", info.SessionID)
	}
}

type fakeSession struct {
	id     int64
	closed bool
	sent   []interface{}
}

func (s *fakeSession) Raw() interface{}     { return nil }
func (s *fakeSession) Peer() cellnet.Peer   { return nil }
func (s *fakeSession) Send(msg interface{}) { s.sent = append(s.sent, msg) }
func (s *fakeSession) Close()               { s.closed = true }
func (s *fakeSession) ID() int64            { return s.id }
