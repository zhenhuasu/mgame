package model

type Board int32

const (
	BoardPower Board = 1
	BoardLevel Board = 2
	BoardKill  Board = 3
)

func (b Board) Key() (string, bool) {
	switch b {
	case BoardPower:
		return "power", true
	case BoardLevel:
		return "level", true
	case BoardKill:
		return "kill", true
	default:
		return "", false
	}
}

type Profile struct {
	RoleID int64  `json:"role_id"`
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
	Level  int32  `json:"level"`
}

type Entry struct {
	Rank   int32
	RoleID int64
	Name   string
	Avatar string
	Level  int32
	Score  int64
}

type UpdateMode int32

const (
	UpdateDelta UpdateMode = iota
	UpdateOverwrite
)

type UpdateResult struct {
	OldRank int32
	NewRank int32
	Score   int64
}

// RankChange 排名变化事件；通知合并器按 (RoleID, Board) 聚合后投递。
type RankChange struct {
	RoleID  int64
	Board   Board
	OldRank int32
	NewRank int32
	Score   int64
}

type ListResult struct {
	Entries   []Entry
	Total     int32
	SelfRank  int32
	SelfScore int64
}
