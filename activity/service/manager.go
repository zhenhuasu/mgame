package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"

	"github.com/zhenhuasu/mgame/core/scheduler"
	pb "github.com/zhenhuasu/mgame/proto"
)

var log = logx.New("activity.service")

type Notifier interface {
	SyncActivities(defs []Definition)
}

type Manager struct {
	defs     []Definition
	notifier Notifier
	openAt   time.Time

	mu    sync.Mutex
	sched *scheduler.Scheduler
	jobs  []*scheduler.Job
}

func New(defs []Definition) *Manager {
	return &Manager{defs: defs}
}

func (m *Manager) SetNotifier(n Notifier) { m.notifier = n }

func (m *Manager) Start(ctx context.Context, q cellnet.EventQueue) error {
	sched := scheduler.New(q, scheduler.Options{})
	sched.Start(ctx)
	m.mu.Lock()
	m.sched = sched
	m.jobs = nil
	m.mu.Unlock()
	m.Replace(m.defs)
	return nil
}

func (m *Manager) Stop() {
	m.mu.Lock()
	sched := m.sched
	m.sched = nil
	m.jobs = nil
	m.mu.Unlock()
	if sched != nil {
		sched.Stop()
	}
}

func (m *Manager) Definitions() []Definition {
	out := make([]Definition, 0, len(m.defs))
	for i := range m.defs {
		if m.defs[i].StartAt.IsZero() || m.defs[i].EndAt.IsZero() {
			continue
		}
		out = append(out, m.defs[i])
	}
	return out
}

func (m *Manager) RequiresOpenAt() bool {
	for i := range m.defs {
		switch m.defs[i].Schedule.Type {
		case "", ScheduleFixed:
		default:
			return true
		}
	}
	return false
}

func (m *Manager) SetServerOpenAt(t time.Time) {
	if t.IsZero() {
		return
	}
	if !m.openAt.IsZero() {
		if !m.openAt.Equal(t) {
			log.Warnf("server open time conflict: keep=%s ignore=%s", m.openAt.Format(time.RFC3339), t.Format(time.RFC3339))
		}
		return
	}
	m.openAt = t
	m.reschedule()
	m.notify()
}

func (m *Manager) Replace(defs []Definition) {
	m.cancelJobs()
	m.defs = defs
	for i := range m.defs {
		m.schedule(m.defs[i].ID)
	}
	m.notify()
}

func (m *Manager) reschedule() {
	m.cancelJobs()
	for i := range m.defs {
		m.schedule(m.defs[i].ID)
	}
}

func (m *Manager) cancelJobs() {
	m.mu.Lock()
	jobs := m.jobs
	m.jobs = nil
	m.mu.Unlock()
	for _, j := range jobs {
		j.Cancel()
	}
}

func (m *Manager) scheduler() *scheduler.Scheduler {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sched
}

func (m *Manager) schedule(id int64) {
	d := m.find(id)
	if d == nil || m.scheduler() == nil {
		return
	}
	if d.Schedule.Type != "" && d.Schedule.Type != ScheduleFixed && m.openAt.IsZero() {
		d.State = pb.ActivityState_ACTIVITY_STATE_NOT_STARTED
		d.StartAt = time.Time{}
		d.EndAt = time.Time{}
		return
	}
	p := resolve(*d, m.openAt, time.Now())
	d.State = p.State
	d.StartAt = p.StartAt
	d.EndAt = p.EndAt
	switch p.State {
	case pb.ActivityState_ACTIVITY_STATE_RUNNING:
		m.addJob(id, p.EndAt, m.tick)
	case pb.ActivityState_ACTIVITY_STATE_NOT_STARTED:
		m.addJob(id, p.StartAt, m.tick)
	case pb.ActivityState_ACTIVITY_STATE_ENDED:
		if p.HasNext {
			m.addJob(id, p.NextAt, m.tick)
		}
	}
}

func (m *Manager) addJob(id int64, at time.Time, fn func(int64)) {
	if at.IsZero() {
		return
	}
	sched := m.scheduler()
	if sched == nil {
		return
	}
	j, err := sched.At(fmt.Sprintf("activity:%d", id), at, scheduler.RunInQueue, func(context.Context) {
		fn(id)
	})
	if err != nil {
		if err == scheduler.ErrPastTime {
			m.schedule(id)
			return
		}
		if err != scheduler.ErrStopped {
			log.Warnf("schedule activity %d at %s: %v", id, at.Format(time.RFC3339), err)
		}
		return
	}
	m.mu.Lock()
	if m.sched != sched {
		m.mu.Unlock()
		j.Cancel()
		return
	}
	m.jobs = append(m.jobs, j)
	m.mu.Unlock()
}

func (m *Manager) tick(id int64) {
	d := m.find(id)
	if d == nil || m.scheduler() == nil {
		return
	}
	oldState, oldStart, oldEnd := d.State, d.StartAt, d.EndAt
	p := resolve(*d, m.openAt, time.Now())
	d.State = p.State
	d.StartAt = p.StartAt
	d.EndAt = p.EndAt
	if oldState != d.State || !oldStart.Equal(d.StartAt) || !oldEnd.Equal(d.EndAt) {
		if oldState != d.State {
			activityStateChanges.WithLabelValues(activityStateLabel(d.State)).Inc()
		}
		m.notify()
	}
	m.schedule(id)
}

func (m *Manager) find(id int64) *Definition {
	for i := range m.defs {
		if m.defs[i].ID == id {
			return &m.defs[i]
		}
	}
	return nil
}

func (m *Manager) notify() {
	defs := m.Definitions()
	running := 0
	for i := range defs {
		if defs[i].State == pb.ActivityState_ACTIVITY_STATE_RUNNING {
			running++
		}
	}
	activityRunning.Set(float64(running))
	if m.notifier == nil {
		return
	}
	m.notifier.SyncActivities(defs)
}
