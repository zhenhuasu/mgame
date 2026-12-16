package handler

import (
	"github.com/zhenhuasu/mgame/rank/model"

	pb "github.com/zhenhuasu/mgame/proto"
)

func toBoard(b pb.RankBoard) (model.Board, bool) {
	switch b {
	case pb.RankBoard_RANK_BOARD_POWER:
		return model.BoardPower, true
	case pb.RankBoard_RANK_BOARD_LEVEL:
		return model.BoardLevel, true
	case pb.RankBoard_RANK_BOARD_KILL:
		return model.BoardKill, true
	default:
		return 0, false
	}
}

func toPBBoard(b model.Board) (pb.RankBoard, bool) {
	switch b {
	case model.BoardPower:
		return pb.RankBoard_RANK_BOARD_POWER, true
	case model.BoardLevel:
		return pb.RankBoard_RANK_BOARD_LEVEL, true
	case model.BoardKill:
		return pb.RankBoard_RANK_BOARD_KILL, true
	default:
		return pb.RankBoard_RANK_BOARD_NONE, false
	}
}
