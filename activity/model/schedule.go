package model

import (
	"time"

	"github.com/zhenhuasu/mgame/gamedata"
)

type ScheduleType = gamedata.ScheduleType

const (
	ScheduleFixed       = gamedata.ScheduleTypeFixed
	ScheduleWeeklyRange = gamedata.ScheduleTypeWeeklyRange
	ScheduleWeeklyDaily = gamedata.ScheduleTypeWeeklyDaily
	ScheduleCycle       = gamedata.ScheduleTypeCycle
)

type Schedule struct {
	Type          ScheduleType
	StartAt       time.Time
	EndAt         time.Time
	AfterOpenDays int
	StartWeekday  int
	EndWeekday    int
	Weekdays      []int
	StartSecond   int
	EndSecond     int
	DurationDays  int
	IntervalDays  int
}
