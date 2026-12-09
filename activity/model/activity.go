package model

import (
	"time"

	"github.com/zhenhuasu/mgame/gamedata"
)

type State int32

const (
	StateNotStarted State = iota
	StateRunning
	StateEnded
)

type Reward struct {
	Type  gamedata.RewardType
	ID    int64
	Count int64
}

type Definition struct {
	ID            string
	Name          string
	Desc          string
	State         State
	StartAt       time.Time
	EndAt         time.Time
	Schedule      Schedule
	ConditionType gamedata.ActivityConditionType
	Target        int64
	Rewards       []Reward
}
