// Package data loads Excel-generated activity definitions from protobuf.
package data

import (
	"fmt"
	"time"

	"github.com/zhenhuasu/mgame/activity/model"
	"github.com/zhenhuasu/mgame/gamedata"
	datapb "github.com/zhenhuasu/mgame/gamedata/pb"
)

// Load 读取 activities.pb 并转换为活动定义。
func Load(path string) ([]model.Definition, error) {
	table, err := gamedata.LoadActivities(path)
	if err != nil {
		return nil, err
	}
	if err := gamedata.ValidateActivities(table); err != nil {
		return nil, err
	}
	defs := make([]model.Definition, 0, len(table.Activities))
	for _, activity := range table.Activities {
		def, err := buildDefinition(activity)
		if err != nil {
			return nil, fmt.Errorf("activity %q: %w", activity.Id, err)
		}
		defs = append(defs, def)
	}
	return defs, nil
}

func buildDefinition(activity *datapb.Activity) (model.Definition, error) {
	sched, start, end, err := buildSchedule(activity)
	if err != nil {
		return model.Definition{}, err
	}
	condition, ok := gamedata.ActivityConditionTypeFrom(activity.ConditionType)
	if !ok {
		return model.Definition{}, fmt.Errorf("unsupported condition_type %q", activity.ConditionType)
	}
	rewards := make([]model.Reward, 0, len(activity.Rewards))
	for _, reward := range activity.Rewards {
		rewardType, err := parseRewardType(reward.Type)
		if err != nil {
			return model.Definition{}, err
		}
		rewards = append(rewards, model.Reward{
			Type:  rewardType,
			ID:    reward.Id,
			Count: reward.Count,
		})
	}
	return model.Definition{
		ID:            activity.Id,
		Name:          activity.Name,
		Desc:          activity.Desc,
		StartAt:       start,
		EndAt:         end,
		Schedule:      sched,
		ConditionType: condition,
		Target:        activity.Target,
		Rewards:       rewards,
	}, nil
}

func buildSchedule(activity *datapb.Activity) (model.Schedule, time.Time, time.Time, error) {
	sc := activity.Schedule
	if sc == nil {
		return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule required")
	}
	if sc.AfterOpenDays < 0 {
		return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.after_open_days must be >= 0")
	}
	algo, ok := gamedata.ScheduleTypeFrom(sc.Type)
	if !ok {
		return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("unsupported schedule.type %q", sc.Type)
	}
	sched := model.Schedule{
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
			return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.start_at invalid: %v", err)
		}
		end, err = time.Parse(time.RFC3339, sc.EndAt)
		if err != nil {
			return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.end_at invalid: %v", err)
		}
		if !start.Before(end) {
			return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.start_at must be before end_at")
		}
		sched.StartAt = start
		sched.EndAt = end
	case gamedata.ScheduleTypeWeeklyRange:
		if sc.StartWeekday < 1 || sc.StartWeekday > 7 || sc.EndWeekday < 1 || sc.EndWeekday > 7 {
			return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule weekdays must be 1..7")
		}
	case gamedata.ScheduleTypeWeeklyDaily:
		if len(sc.Weekdays) == 0 {
			return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.weekdays required")
		}
		seen := make(map[int]bool, len(sc.Weekdays))
		for _, day := range sched.Weekdays {
			if day < 1 || day > 7 {
				return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.weekdays must be 1..7")
			}
			if seen[day] {
				return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("duplicate weekday %d", day)
			}
			seen[day] = true
		}
		var err error
		sched.StartSecond, err = clockSeconds(sc.StartTime)
		if err != nil {
			return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.start_time invalid: %v", err)
		}
		sched.EndSecond, err = clockSeconds(sc.EndTime)
		if err != nil {
			return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.end_time invalid: %v", err)
		}
		if sched.StartSecond >= sched.EndSecond {
			return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.start_time must be before end_time")
		}
	case gamedata.ScheduleTypeCycle:
		if sc.DurationDays <= 0 {
			return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.duration_days must be > 0")
		}
		if sc.IntervalDays < 0 {
			return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("schedule.interval_days must be >= 0")
		}
	default:
		return model.Schedule{}, time.Time{}, time.Time{}, fmt.Errorf("unsupported schedule.type %q", sc.Type)
	}
	return sched, start, end, nil
}

func parseRewardType(t int32) (gamedata.RewardType, error) {
	rewardType, ok := gamedata.RewardTypeFrom(t)
	if !ok {
		return 0, fmt.Errorf("unsupported reward type %d", t)
	}
	return rewardType, nil
}

func clockSeconds(s string) (int, error) {
	t, err := time.Parse("15:04:05", s)
	if err != nil {
		return 0, err
	}
	return t.Hour()*3600 + t.Minute()*60 + t.Second(), nil
}
