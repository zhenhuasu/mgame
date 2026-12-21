package handler

import (
	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/core/svcproc"
	"github.com/zhenhuasu/mgame/rank/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

func (h *Handler) onRankUpdate(ev cellnet.Event) {
	ses := ev.Session()
	h.mu.RLock()
	kind := h.kinds[ses.ID()]
	h.mu.RUnlock()
	if kind != "game" {
		rankUpdates.WithLabelValues("unknown", "unauth").Inc()
		log.Warnf("drop rank update from unauthenticated session=%d", ses.ID())
		return
	}
	msg := ev.Message().(*pb.RankUpdate)
	board, ok := toBoard(msg.Board)
	if !ok {
		rankUpdates.WithLabelValues("unknown", "failed").Inc()
		log.Warnf("drop rank update: unsupported board=%d", msg.Board)
		return
	}

	profile := model.Profile{}
	if msg.Profile != nil {
		profile = model.Profile{
			RoleID: msg.Profile.RoleId,
			Name:   msg.Profile.Name,
			Avatar: msg.Profile.Avatar,
			Level:  msg.Profile.Level,
		}
	}
	if rc, ok := svcproc.ContextOf(ev); ok {
		if profile.RoleID == 0 {
			profile.RoleID = rc.RoleID
		}
		if profile.Name == "" {
			profile.Name = rc.RoleName
		}
		if profile.Level == 0 {
			profile.Level = rc.RoleLevel
		}
	}
	var mode model.UpdateMode
	switch msg.Mode {
	case pb.RankUpdateMode_RANK_UPDATE_DELTA:
		mode = model.UpdateDelta
	case pb.RankUpdateMode_RANK_UPDATE_OVERWRITE:
		mode = model.UpdateOverwrite
	default:
		rankUpdates.WithLabelValues(boardLabel(board), "failed").Inc()
		log.Warnf("drop rank update: unsupported mode=%d", msg.Mode)
		return
	}

	// Redis 在 dispatcher worker 内执行；回调可能来自 worker goroutine，
	// 这里只使用日志与 Prometheus 指标，不访问 session 表。
	if !h.svc.SubmitUpdate(board, profile, mode, msg.Value, func(res model.UpdateResult, err error) {
		if err != nil {
			rankUpdates.WithLabelValues(boardLabel(board), "failed").Inc()
			log.Warnf("rank update role=%d board=%d: %v", profile.RoleID, board, err)
			return
		}
		rankUpdates.WithLabelValues(boardLabel(board), "ok").Inc()
		log.Infof("rank update role=%d board=%d score=%d old=%d new=%d",
			profile.RoleID, board, res.Score, res.OldRank, res.NewRank)
	}) {
		rankUpdates.WithLabelValues(boardLabel(board), "rejected").Inc()
		log.Warnf("rank update dropped role=%d board=%d: dispatcher busy", profile.RoleID, board)
	}
}
