package service

import (
	cellnet "github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/game/model"
)

type OnlineStore struct {
	users     map[int64]*OnlineUser
	byRole    map[int64]int64
	bySession map[int64]map[int64]struct{}
}

func newOnlineStore() *OnlineStore {
	return &OnlineStore{
		users:     make(map[int64]*OnlineUser),
		byRole:    make(map[int64]int64),
		bySession: make(map[int64]map[int64]struct{}),
	}
}

func (s *OnlineStore) Put(ou *OnlineUser) {
	if old, ok := s.users[ou.UID]; ok {
		s.removeIndexes(old)
	}
	s.users[ou.UID] = ou
	s.addSessionIndex(ou)
	s.addRoleIndex(ou)
}

func (s *OnlineStore) SetSession(ou *OnlineUser, ses cellnet.Session) {
	if ou.Session != nil {
		s.removeSessionIndex(ou)
	}
	ou.Session = ses
	s.addSessionIndex(ou)
}

func (s *OnlineStore) SetRole(ou *OnlineUser, role *model.Role) {
	if ou.User.OnlineRole != nil {
		s.removeRoleIndex(ou)
	}
	ou.User.OnlineRole = role
	s.addRoleIndex(ou)
}

func (s *OnlineStore) Remove(uid int64) *OnlineUser {
	ou, ok := s.users[uid]
	if !ok {
		return nil
	}
	delete(s.users, uid)
	s.removeIndexes(ou)
	ou.User.OnlineRole = nil
	return ou
}

func (s *OnlineStore) RemoveBySession(sessionID int64) []int64 {
	ids := s.bySession[sessionID]
	if len(ids) == 0 {
		return nil
	}
	removed := make([]int64, 0, len(ids))
	for uid := range ids {
		ou, ok := s.users[uid]
		if !ok {
			continue
		}
		delete(s.users, uid)
		if ou.User.OnlineRole != nil {
			s.removeRoleIndex(ou)
		}
		removed = append(removed, uid)
	}
	delete(s.bySession, sessionID)
	return removed
}

func (s *OnlineStore) Get(uid int64) (*OnlineUser, bool) {
	ou, ok := s.users[uid]
	return ou, ok
}

func (s *OnlineStore) OnlineRole(uid int64) (*model.Role, bool) {
	ou, ok := s.users[uid]
	if !ok || ou.User.OnlineRole == nil {
		return nil, false
	}
	return ou.User.OnlineRole, true
}

func (s *OnlineStore) FindByRole(roleID int64) (int64, bool) {
	uid, ok := s.byRole[roleID]
	return uid, ok
}

func (s *OnlineStore) Users() []*OnlineUser {
	out := make([]*OnlineUser, 0, len(s.users))
	for _, ou := range s.users {
		out = append(out, ou)
	}
	return out
}

func (s *OnlineStore) Len() int { return len(s.users) }

func (s *OnlineStore) removeIndexes(ou *OnlineUser) {
	s.removeSessionIndex(ou)
	s.removeRoleIndex(ou)
}

func (s *OnlineStore) addSessionIndex(ou *OnlineUser) {
	if ou.Session == nil {
		return
	}
	id := ou.Session.ID()
	ids := s.bySession[id]
	if ids == nil {
		ids = make(map[int64]struct{})
		s.bySession[id] = ids
	}
	ids[ou.UID] = struct{}{}
}

func (s *OnlineStore) removeSessionIndex(ou *OnlineUser) {
	if ou.Session == nil {
		return
	}
	id := ou.Session.ID()
	ids := s.bySession[id]
	if ids == nil {
		return
	}
	delete(ids, ou.UID)
	if len(ids) == 0 {
		delete(s.bySession, id)
	}
}

func (s *OnlineStore) addRoleIndex(ou *OnlineUser) {
	if ou.User == nil || ou.User.OnlineRole == nil {
		return
	}
	s.byRole[ou.User.OnlineRole.ID] = ou.UID
}

func (s *OnlineStore) removeRoleIndex(ou *OnlineUser) {
	if ou.User == nil || ou.User.OnlineRole == nil {
		return
	}
	roleID := ou.User.OnlineRole.ID
	if uid, ok := s.byRole[roleID]; ok && uid == ou.UID {
		delete(s.byRole, roleID)
	}
}
