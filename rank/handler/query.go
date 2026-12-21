package handler

import (
	"github.com/davyxu/cellnet"
	"github.com/davyxu/cellnet/rpc"

	"github.com/zhenhuasu/mgame/rank/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

func (h *Handler) onRankList(ev cellnet.Event) {
	rpcEv, ok := ev.(*rpc.RecvMsgEvent)
	if !ok {
		return
	}
	ses := ev.Session()
	h.mu.RLock()
	kind := h.kinds[ses.ID()]
	h.mu.RUnlock()
	if kind == "" {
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

	boardPB := req.Board
	offset := int(req.Offset)
	limit := int(req.Limit)
	roleID := req.RoleId

	// 查询在独立 worker 内执行；回调可能来自 worker goroutine，
	// rpc.RecvMsgEvent.Reply 只做编码与 session 入队，可安全在此调用。
	if !h.svc.SubmitList(board, offset, limit, roleID, func(res model.ListResult, err error) {
		if err != nil {
			rankQueries.WithLabelValues(boardLabel(board), "failed").Inc()
			log.Warnf("rank list board=%d: %v", boardPB, err)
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
			Board:     boardPB,
			Entries:   entries,
			SelfRank:  res.SelfRank,
			SelfScore: res.SelfScore,
			Total:     res.Total,
		})
	}) {
		rankQueries.WithLabelValues(boardLabel(board), "rejected").Inc()
		rpcEv.Reply(&pb.RankListAck{Code: 1, Reason: "rank busy"})
	}
}
