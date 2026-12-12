package service

import (
	"fmt"
	"time"

	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
	pb "github.com/zhenhuasu/mgame/proto"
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

type Definition struct {
	ID       int64
	Name     string
	Data     *datapb.Activity
	State    pb.ActivityState
	StartAt  time.Time
	EndAt    time.Time
	Schedule Schedule
}

func Parse(defs []*datapb.Activity) ([]Definition, error) {
	out := make([]Definition, 0, len(defs))
	for _, activity := range defs {
		def, err := parseDefinition(activity)
		if err != nil {
			return nil, fmt.Errorf("activity %d: %w", activity.Id, err)
		}
		out = append(out, def)
	}
	return out, nil
}

func parseDefinition(activity *datapb.Activity) (Definition, error) {
	if !gamedata.ActivityConditionType(activity.ConditionType).Valid() {
		return Definition{}, fmt.Errorf("unsupported condition_type %q", activity.ConditionType)
	}
	sched, start, end, err := buildSchedule(activity)
	if err != nil {
		return Definition{}, err
	}
	return Definition{
		ID:       activity.Id,
		Name:     activity.Name,
		Data:     activity,
		StartAt:  start,
		EndAt:    end,
		Schedule: sched,
	}, nil
}

func buildSchedule(activity *datapb.Activity) (Schedule, time.Time, time.Time, error) {
	sc := activity.Schedule
	if sc == nil {
		return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule required")
	}
	if sc.AfterOpenDays < 0 {
		return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.after_open_days must be >= 0")
	}
	algo, ok := gamedata.ScheduleTypeFrom(sc.Type)
	if !ok {
		return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("unsupported schedule.type %q", sc.Type)
	}
	sched := Schedule{
		Type:          algo,
		AfterOpenDays: int(sc.AfterOpenDays),
		StartWeekday:  int(sc.StartWeekday),
		EndWeekday:    int(sc.EndWeekday),
		Weekdays:      make([]int, 0, len(sc.Weekdays)),
		DurationDays:  int(sc.DurationDays),
		IntervalDays:  int(sc.IntervalDays),
	}
	for _, day := range sc.Weekdays {
		sched.Weekdays = append(sched.Weekdays, int(day))
	}
	var start, end time.Time
	switch algo {
	case gamedata.ScheduleTypeFixed:
		var err error
		start, err = time.Parse(time.RFC3339, sc.StartAt)
		if err != nil {
			return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.start_at invalid: %v", err)
		}
		end, err = time.Parse(time.RFC3339, sc.EndAt)
		if err != nil {
			return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.end_at invalid: %v", err)
		}
		if !start.Before(end) {
			return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.start_at must be before end_at")
		}
		sched.StartAt = start
		sched.EndAt = end
	case gamedata.ScheduleTypeWeeklyRange:
		if sc.StartWeekday < 1 || sc.StartWeekday > 7 || sc.EndWeekday < 1 || sc.EndWeekday > 7 {
			return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule weekdays must be 1..7")
		}
	case gamedata.ScheduleTypeWeeklyDaily:
		if len(sc.Weekdays) == 0 {
			return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.weekdays required")
		}
		seen := make(map[int]bool, len(sc.Weekdays))
		for _, day := range sched.Weekdays {
			if day < 1 || day > 7 {
				return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.weekdays must be 1..7")
			}
			if seen[day] {
				return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("duplicate weekday %d", day)
			}
			seen[day] = true
		}
		var err error
		sched.StartSecond, err = clockSeconds(sc.StartTime)
		if err != nil {
			return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.start_time invalid: %v", err)
		}
		sched.EndSecond, err = clockSeconds(sc.EndTime)
		if err != nil {
			return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.end_time invalid: %v", err)
		}
		if sched.StartSecond >= sched.EndSecond {
			return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.start_time must be before end_time")
		}
	case gamedata.ScheduleTypeCycle:
		if sc.DurationDays <= 0 {
			return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.duration_days must be > 0")
		}
		if sc.IntervalDays < 0 {
			return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.interval_days must be >= 0")
		}
	default:
		return Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("unsupported schedule.type %q", sc.Type)
	}
	return sched, start, end, nil
}

func clockSeconds(s string) (int, error) {
	t, err := time.Parse("15:04:05", s)
	if err != nil {
		return 0, err
	}
	return t.Hour()*3600 + t.Minute()*60 + t.Second(), nil
}
