package service

import (
	"testing"
	"time"

	pb "github.com/zhenhuasu/mgame/proto"
)

func testLoc(t *testing.T) *time.Location {
	t.Helper()
	return time.FixedZone("CST", 8*3600)
}

func at(t *testing.T, y int, m time.Month, d, hh, mm int) time.Time {
	t.Helper()
	return time.Date(y, m, d, hh, mm, 0, 0, testLoc(t))
}

func assertPlan(t *testing.T, p plan, state pb.ActivityState, start, end, next time.Time, hasNext bool) {
	t.Helper()
	if p.State != state || !p.StartAt.Equal(start) || !p.EndAt.Equal(end) || p.HasNext != hasNext || (hasNext && !p.NextAt.Equal(next)) {
		t.Fatalf("plan = %+v, want state=%d start=%s end=%s next=%s hasNext=%v", p, state, start, end, next, hasNext)
	}
}

func TestResolveFixed(t *testing.T) {
	start := at(t, 2026, 1, 1, 0, 0)
	end := at(t, 2026, 1, 2, 0, 0)
	d := Definition{StartAt: start, EndAt: end, Schedule: Schedule{Type: ScheduleFixed, StartAt: start, EndAt: end}}
	assertPlan(t, resolve(d, time.Time{}, start.Add(-time.Hour)), pb.ActivityState_ACTIVITY_STATE_NOT_STARTED, start, end, time.Time{}, false)
	assertPlan(t, resolve(d, time.Time{}, start.Add(time.Hour)), pb.ActivityState_ACTIVITY_STATE_RUNNING, start, end, time.Time{}, false)
	assertPlan(t, resolve(d, time.Time{}, end), pb.ActivityState_ACTIVITY_STATE_ENDED, start, end, time.Time{}, false)
}

func TestResolveWeeklyRange(t *testing.T) {
	open := at(t, 2026, 1, 5, 0, 0)
	d := Definition{Schedule: Schedule{
		Type: ScheduleWeeklyRange, AfterOpenDays: 0, StartWeekday: 1, EndWeekday: 5,
	}}
	assertPlan(t, resolve(d, open, at(t, 2026, 1, 4, 0, 0)), pb.ActivityState_ACTIVITY_STATE_NOT_STARTED,
		at(t, 2026, 1, 5, 0, 0), at(t, 2026, 1, 10, 0, 0), at(t, 2026, 1, 5, 0, 0), true)
	assertPlan(t, resolve(d, open, at(t, 2026, 1, 7, 12, 0)), pb.ActivityState_ACTIVITY_STATE_RUNNING,
		at(t, 2026, 1, 5, 0, 0), at(t, 2026, 1, 10, 0, 0), at(t, 2026, 1, 12, 0, 0), true)
	assertPlan(t, resolve(d, open, at(t, 2026, 1, 10, 0, 0)), pb.ActivityState_ACTIVITY_STATE_ENDED,
		at(t, 2026, 1, 5, 0, 0), at(t, 2026, 1, 10, 0, 0), at(t, 2026, 1, 12, 0, 0), true)
}

func TestResolveWeeklyRangeCrossWeek(t *testing.T) {
	open := at(t, 2026, 1, 5, 0, 0)
	d := Definition{Schedule: Schedule{
		Type: ScheduleWeeklyRange, StartWeekday: 5, EndWeekday: 2,
	}}
	assertPlan(t, resolve(d, open, at(t, 2026, 1, 10, 12, 0)), pb.ActivityState_ACTIVITY_STATE_RUNNING,
		at(t, 2026, 1, 9, 0, 0), at(t, 2026, 1, 14, 0, 0), at(t, 2026, 1, 16, 0, 0), true)
	assertPlan(t, resolve(d, open, at(t, 2026, 1, 14, 0, 0)), pb.ActivityState_ACTIVITY_STATE_ENDED,
		at(t, 2026, 1, 9, 0, 0), at(t, 2026, 1, 14, 0, 0), at(t, 2026, 1, 16, 0, 0), true)
}

func TestResolveWeeklyDaily(t *testing.T) {
	open := at(t, 2026, 1, 5, 0, 0)
	d := Definition{Schedule: Schedule{
		Type: ScheduleWeeklyDaily, Weekdays: []int{1, 2, 3, 4, 5}, StartSecond: 20 * 3600, EndSecond: 22 * 3600,
	}}
	assertPlan(t, resolve(d, open, at(t, 2026, 1, 5, 19, 0)), pb.ActivityState_ACTIVITY_STATE_NOT_STARTED,
		at(t, 2026, 1, 5, 20, 0), at(t, 2026, 1, 5, 22, 0), at(t, 2026, 1, 5, 20, 0), true)
	assertPlan(t, resolve(d, open, at(t, 2026, 1, 5, 21, 0)), pb.ActivityState_ACTIVITY_STATE_RUNNING,
		at(t, 2026, 1, 5, 20, 0), at(t, 2026, 1, 5, 22, 0), at(t, 2026, 1, 6, 20, 0), true)
	assertPlan(t, resolve(d, open, at(t, 2026, 1, 6, 10, 0)), pb.ActivityState_ACTIVITY_STATE_ENDED,
		at(t, 2026, 1, 5, 20, 0), at(t, 2026, 1, 5, 22, 0), at(t, 2026, 1, 6, 20, 0), true)
	assertPlan(t, resolve(d, open, at(t, 2026, 1, 10, 12, 0)), pb.ActivityState_ACTIVITY_STATE_ENDED,
		at(t, 2026, 1, 9, 20, 0), at(t, 2026, 1, 9, 22, 0), at(t, 2026, 1, 12, 20, 0), true)
}

func TestResolveCycle(t *testing.T) {
	open := at(t, 2026, 1, 1, 10, 0)
	d := Definition{Schedule: Schedule{
		Type: ScheduleCycle, DurationDays: 3, IntervalDays: 4,
	}}
	assertPlan(t, resolve(d, open, at(t, 2026, 1, 1, 9, 0)), pb.ActivityState_ACTIVITY_STATE_NOT_STARTED,
		at(t, 2026, 1, 1, 10, 0), at(t, 2026, 1, 4, 10, 0), at(t, 2026, 1, 1, 10, 0), true)
	assertPlan(t, resolve(d, open, at(t, 2026, 1, 3, 12, 0)), pb.ActivityState_ACTIVITY_STATE_RUNNING,
		at(t, 2026, 1, 1, 10, 0), at(t, 2026, 1, 4, 10, 0), at(t, 2026, 1, 8, 10, 0), true)
	assertPlan(t, resolve(d, open, at(t, 2026, 1, 5, 12, 0)), pb.ActivityState_ACTIVITY_STATE_ENDED,
		at(t, 2026, 1, 1, 10, 0), at(t, 2026, 1, 4, 10, 0), at(t, 2026, 1, 8, 10, 0), true)
	assertPlan(t, resolve(d, open, at(t, 2026, 1, 8, 10, 0)), pb.ActivityState_ACTIVITY_STATE_RUNNING,
		at(t, 2026, 1, 8, 10, 0), at(t, 2026, 1, 11, 10, 0), at(t, 2026, 1, 15, 10, 0), true)
}
