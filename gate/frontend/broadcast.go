package frontend

import (
	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

// handleBroadcast 联调用：客户端触发广播。
// TODO 上线前移除或加权限校验。
func (s *Server) handleBroadcast(ev cellnet.Event, req *pb.BroadcastReq) {
	ses := ev.Session()

	if _, ok := s.requireLogin(ev); !ok {
		ses.Send(&pb.BroadcastAck{Count: 0})
		return
	}

	scope := "uids"
	if len(req.Uids) == 0 {
		scope = "all"
	}
	gateBroadcasts.WithLabelValues(scope).Inc()
	count := s.mgr.BroadcastToUids(req.Uids, &pb.NotifyNtf{Content: req.Content})
	log.Infof("broadcast from session=%d uids=%v count=%d content=%q", ses.ID(), req.Uids, count, req.Content)
	ses.Send(&pb.BroadcastAck{Count: int32(count)})
}
