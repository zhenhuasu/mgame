package handler

import (
	"github.com/zhenhuasu/mgame/rank/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

// RankChanged 广播排名变化给全部已握手 game。
func (h *Handler) RankChanged(roleID int64, board model.Board, oldRank, newRank int32, score int64) {
	rankChanges.WithLabelValues(boardLabel(board)).Inc()
	pbBoard, ok := toPBBoard(board)
	if !ok {
		return
	}
	for sid, ses := range h.sessions {
		if h.kinds[sid] != "game" {
			continue
		}
		ses.Send(&pb.RankChangeNotify{
			RoleId:  roleID,
			Board:   pbBoard,
			OldRank: oldRank,
			NewRank: newRank,
			Score:   score,
		})
	}
}
