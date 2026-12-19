package handler

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/rpc"

	pb "github.com/zhenhuasu/mgame/proto"
)

func (h *Handler) onRankList(ev cellnet.Event) {
	rpcEv, ok := ev.(*rpc.RecvMsgEvent)
	if !ok {
		return
	}
	ses := ev.Session()
	if h.kinds[ses.ID()] == "" {
		rankQueries.WithLabelValues("unknown", "unauth").Inc()
		rpcEv.Reply(&pb.RankListAck{Code: 1, Reason: "not registered"})
		return
	}
	req := ev.Message().(*pb.RankListReq)
	board, ok := toBoard(req.Board)
	if !ok {
		rankQueries.WithLabelValues(pbBoardLabel(req.Board), "failed").Inc()
		rpcEv.Reply(&pb.RankListAck{Code: 1, Reason: "unsupported rank board"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := h.mgr.List(ctx, board, int(req.Offset), int(req.Limit), req.RoleId)
	if err != nil {
		rankQueries.WithLabelValues(boardLabel(board), "failed").Inc()
		log.Warnf("rank list.md board=%d: %v", req.Board, err)
		rpcEv.Reply(&pb.RankListAck{Code: 1, Reason: err.Error()})
		return
	}
	rankQueries.WithLabelValues(boardLabel(board), "ok").Inc()

	entries := make([]*pb.RankEntry, 0, len(res.Entries))
	for _, e := range res.Entries {
		entries = append(entries, &pb.RankEntry{
			Rank:   e.Rank,
			RoleId: e.RoleID,
			Name:   e.Name,
			Avatar: e.Avatar,
			Level:  e.Level,
			Score:  e.Score,
		})
	}
	rpcEv.Reply(&pb.RankListAck{
		Code:      0,
		Board:     req.Board,
		Entries:   entries,
		SelfRank:  res.SelfRank,
		SelfScore: res.SelfScore,
		Total:     res.Total,
	})
}
