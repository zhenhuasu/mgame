package handler

import (
	"github.com/zhenhuasu/mgame/core/metrics"
	"github.com/zhenhuasu/mgame/rank/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

var (
	rankUpdates = metrics.NewCounterVec(
		"mgame_rank_updates_total",
		"Total number of rank update attempts.",
		"board", "result",
	)
	rankQueries = metrics.NewCounterVec(
		"mgame_rank_queries_total",
		"Total number of rank list.md queries.",
		"board", "result",
	)
	rankChanges = metrics.NewCounterVec(
		"mgame_rank_changes_total",
		"Total number of rank position changes.",
		"board",
	)
)

func boardLabel(b model.Board) string {
	switch b {
	case model.BoardPower:
		return "power"
	case model.BoardLevel:
		return "level"
	case model.BoardKill:
		return "kill"
	default:
		return "unknown"
	}
}

func pbBoardLabel(b pb.RankBoard) string {
	switch b {
	case pb.RankBoard_RANK_BOARD_POWER:
		return "power"
	case pb.RankBoard_RANK_BOARD_LEVEL:
		return "level"
	case pb.RankBoard_RANK_BOARD_KILL:
		return "kill"
	default:
		return "unknown"
	}
}
