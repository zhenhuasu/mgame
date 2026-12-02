package model

import "time"

type State int32

const (
	StateNotStarted State = iota
	StateRunning
	StateEnded
)

type Reward struct {
	Type  string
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
	ConditionType string
	Target        int64
	Rewards       []Reward
}
