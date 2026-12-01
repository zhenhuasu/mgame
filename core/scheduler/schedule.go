package scheduler

import "time"

type dailySpec struct {
	hour   int
	minute int
	second int
	loc    *time.Location
}

func (d *dailySpec) next(now time.Time) time.Time {
	loc := d.loc
	if loc == nil {
		loc = time.Local
	}
	n := now.In(loc)
	next := time.Date(n.Year(), n.Month(), n.Day(), d.hour, d.minute, d.second, 0, loc)
	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

func (j *Job) advance(now time.Time) time.Time {
	if j.interval > 0 {
		if j.next.After(now) {
			return j.next
		}
		missed := now.Sub(j.next) / j.interval
		return j.next.Add((missed + 1) * j.interval)
	}
	if j.daily != nil {
		return j.daily.next(now)
	}
	return j.next
}
