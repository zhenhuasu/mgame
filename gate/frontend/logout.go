package frontend

import (
	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

func (s *Server) handleLogout(ev cellnet.Event) {
	ses := ev.Session()
	sid := ses.ID()

	uid, ok := s.mgr.UIDBySession(sid)
	if !ok {
		ses.Send(&pb.LogoutAck{Code: 1, Reason: "not logged in"})
		return
	}
	unlock := s.mgr.LockUID(uid)
	defer unlock()

	if cur, ok := s.mgr.UIDBySession(sid); !ok || cur != uid {
		ses.Send(&pb.LogoutAck{Code: 1, Reason: "not logged in"})
		return
	}

	info := s.mgr.Logout(ses)
	if info == nil {
		ses.Send(&pb.LogoutAck{Code: 1, Reason: "not logged in"})
		return
	}

	if addr, ok := s.games.Unassign(info.UID); ok {
		s.games.SendTo(addr, &pb.PlayerOffline{Uid: info.UID, Reason: 0})
	}

	log.Infof("logout session=%d uid=%d online=%d", sid, info.UID, s.mgr.OnlineCount())
	ses.Send(&pb.LogoutAck{Code: 0})
}
