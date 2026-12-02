package model

import "time"

type ScheduleType string

const (
	ScheduleFixed       ScheduleType = "fixed"
	ScheduleWeeklyRange ScheduleType = "weekly_range"
	ScheduleWeeklyDaily ScheduleType = "weekly_daily"
	ScheduleCycle       ScheduleType = "cycle"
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
