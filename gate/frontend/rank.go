package frontend

import (
	"time"

	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

func (s *Server) onRankList(ev cellnet.Event) {
	ses := ev.Session()
	req := ev.Message().(*pb.RankListReq)
	if _, ok := s.requireLogin(ev); !ok {
		gateRankQueries.WithLabelValues("not_logged_in").Inc()
		ses.Send(&pb.RankListAck{Code: 1, Reason: "not logged in"})
		return
	}
	if s.rank == nil {
		gateRankQueries.WithLabelValues("unavailable").Inc()
		ses.Send(&pb.RankListAck{Code: 1, Reason: "rank unavailable"})
		return
	}
	sid := ses.ID()
	ok := s.rank.Query(req, 2*time.Second, func(ack *pb.RankListAck, err error) {
		if _, ok := s.mgr.UIDBySession(sid); !ok {
			return
		}
		if err != nil {
			gateRankQueries.WithLabelValues("error").Inc()
			ses.Send(&pb.RankListAck{Code: 1, Reason: "rank unavailable"})
			return
		}
		gateRankQueries.WithLabelValues("ok").Inc()
		ses.Send(ack)
	})
	if !ok {
		gateRankQueries.WithLabelValues("unavailable").Inc()
		ses.Send(&pb.RankListAck{Code: 1, Reason: "rank unavailable"})
	}
}
