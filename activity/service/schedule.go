package service

import (
	"time"

	pb "github.com/zhenhuasu/mgame/proto"
)

type plan struct {
	StartAt time.Time
	EndAt   time.Time
	State   pb.ActivityState
	NextAt  time.Time
	HasNext bool
}

func resolve(d Definition, openAt, now time.Time) plan {
	s := d.Schedule
	switch s.Type {
	case "", ScheduleFixed:
		return fixedPlan(d, now)
	case ScheduleWeeklyRange:
		return weeklyRangePlan(s, openAt, now)
	case ScheduleWeeklyDaily:
		return weeklyDailyPlan(s, openAt, now)
	case ScheduleCycle:
		return cyclePlan(s, openAt, now)
	default:
		return fixedPlan(d, now)
	}
}

func fixedPlan(d Definition, now time.Time) plan {
	p := plan{StartAt: d.StartAt, EndAt: d.EndAt}
	switch {
	case now.Before(d.StartAt):
		p.State = pb.ActivityState_ACTIVITY_STATE_NOT_STARTED
	case now.Before(d.EndAt):
		p.State = pb.ActivityState_ACTIVITY_STATE_RUNNING
	default:
		p.State = pb.ActivityState_ACTIVITY_STATE_ENDED
	}
	return p
}

func weeklyRangePlan(s Schedule, openAt, now time.Time) plan {
	threshold := addDays(openAt, s.AfterOpenDays)
	first := dayOnOrAfter(threshold, s.StartWeekday)
	if first.Before(threshold) {
		first = addDays(first, 7)
	}
	span := (s.EndWeekday - s.StartWeekday + 7) % 7
	endOf := func(start time.Time) time.Time {
		return addDays(start, span+1)
	}
	nextOf := func(start time.Time) time.Time {
		return addDays(start, 7)
	}
	if now.Before(first) {
		return plan{StartAt: first, EndAt: endOf(first), State: pb.ActivityState_ACTIVITY_STATE_NOT_STARTED, NextAt: first, HasNext: true}
	}
	cur := first
	for {
		next := nextOf(cur)
		if next.After(now) {
			break
		}
		cur = next
	}
	end := endOf(cur)
	if now.Before(end) {
		return plan{StartAt: cur, EndAt: end, State: pb.ActivityState_ACTIVITY_STATE_RUNNING, NextAt: nextOf(cur), HasNext: true}
	}
	return plan{StartAt: cur, EndAt: end, State: pb.ActivityState_ACTIVITY_STATE_ENDED, NextAt: nextOf(cur), HasNext: true}
}

func weeklyDailyPlan(s Schedule, openAt, now time.Time) plan {
	threshold := addDays(openAt, s.AfterOpenDays)
	window := time.Duration(s.EndSecond-s.StartSecond) * time.Second
	endOf := func(start time.Time) time.Time { return start.Add(window) }

	latest, ok := latestDailyStart(threshold, now, s)
	if ok {
		end := endOf(latest)
		next, hasNext := nextDailyStart(threshold, latest.Add(time.Nanosecond), s)
		if now.Before(end) {
			return plan{StartAt: latest, EndAt: end, State: pb.ActivityState_ACTIVITY_STATE_RUNNING, NextAt: next, HasNext: hasNext}
		}
		return plan{StartAt: latest, EndAt: end, State: pb.ActivityState_ACTIVITY_STATE_ENDED, NextAt: next, HasNext: hasNext}
	}

	next, hasNext := nextDailyStart(threshold, threshold, s)
	if !hasNext {
		return plan{State: pb.ActivityState_ACTIVITY_STATE_ENDED}
	}
	return plan{StartAt: next, EndAt: endOf(next), State: pb.ActivityState_ACTIVITY_STATE_NOT_STARTED, NextAt: next, HasNext: true}
}

func latestDailyStart(threshold, now time.Time, s Schedule) (time.Time, bool) {
	day := dayStart(now)
	for i := 0; i < 7; i++ {
		d := addDays(day, -i)
		if !containsWeekday(s.Weekdays, weekdayOf(d)) {
			continue
		}
		start := d.Add(time.Duration(s.StartSecond) * time.Second)
		if start.After(now) || start.Before(threshold) {
			continue
		}
		return start, true
	}
	return time.Time{}, false
}

func nextDailyStart(threshold, after time.Time, s Schedule) (time.Time, bool) {
	day := dayStart(after)
	if day.Before(dayStart(threshold)) {
		day = dayStart(threshold)
	}
	for i := 0; i < 8; i++ {
		d := addDays(day, i)
		if !containsWeekday(s.Weekdays, weekdayOf(d)) {
			continue
		}
		start := d.Add(time.Duration(s.StartSecond) * time.Second)
		if start.Before(threshold) || start.Before(after) {
			continue
		}
		return start, true
	}
	return time.Time{}, false
}

func cyclePlan(s Schedule, openAt, now time.Time) plan {
	first := addDays(openAt, s.AfterOpenDays)
	period := s.DurationDays + s.IntervalDays
	endOf := func(start time.Time) time.Time { return addDays(start, s.DurationDays) }
	nextOf := func(start time.Time) time.Time { return addDays(start, period) }
	if now.Before(first) {
		return plan{StartAt: first, EndAt: endOf(first), State: pb.ActivityState_ACTIVITY_STATE_NOT_STARTED, NextAt: first, HasNext: true}
	}
	cur := first
	for {
		next := nextOf(cur)
		if next.After(now) {
			break
		}
		cur = next
	}
	end := endOf(cur)
	if now.Before(end) {
		return plan{StartAt: cur, EndAt: end, State: pb.ActivityState_ACTIVITY_STATE_RUNNING, NextAt: nextOf(cur), HasNext: true}
	}
	return plan{StartAt: cur, EndAt: end, State: pb.ActivityState_ACTIVITY_STATE_ENDED, NextAt: nextOf(cur), HasNext: true}
}

func addDays(t time.Time, days int) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day()+days, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}

func dayStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func weekdayOf(t time.Time) int {
	w := int(t.Weekday())
	if w == 0 {
		return 7
	}
	return w
}

func dayOnOrAfter(t time.Time, weekday int) time.Time {
	delta := (weekday - weekdayOf(t) + 7) % 7
	return dayStart(addDays(t, delta))
}

func containsWeekday(days []int, weekday int) bool {
	for _, d := range days {
		if d == weekday {
			return true
		}
	}
	return false
}
