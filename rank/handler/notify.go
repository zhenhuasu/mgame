package handler

import (
	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/rank/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

// BroadcastRankChanges 把合并后的排名变化广播给全部已握手 game。
// 先取 session 快照再锁外发送，避免通知 worker 与连接生命周期互相阻塞。
func (h *Handler) BroadcastRankChanges(changes []model.RankChange) {
	if len(changes) == 0 {
		return
	}

	h.mu.RLock()
	sessions := make([]cellnet.Session, 0, len(h.sessions))
	for sid, ses := range h.sessions {
		if h.kinds[sid] == "game" {
			sessions = append(sessions, ses)
		}
	}
	h.mu.RUnlock()

	if len(sessions) == 0 {
		return
	}
	for _, c := range changes {
		pbBoard, ok := toPBBoard(c.Board)
		if !ok {
			continue
		}
		rankChanges.WithLabelValues(boardLabel(c.Board)).Inc()
		for _, ses := range sessions {
			ses.Send(&pb.RankChangeNotify{
				RoleId:  c.RoleID,
				Board:   pbBoard,
				OldRank: c.OldRank,
				NewRank: c.NewRank,
				Score:   c.Score,
			})
		}
	}
}
