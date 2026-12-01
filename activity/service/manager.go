package service

import (
	"context"
	"time"

	"github.com/davyxu/cellnet"
	"github.com/davyxu/golog"

	"github.com/zhenhuasu/mgame/activity/model"
	"github.com/zhenhuasu/mgame/core/scheduler"
)

var log = golog.New("activity.service")

type Notifier interface {
	SyncActivities(defs []model.Definition)
}

type Manager struct {
	defs     []model.Definition
	sched    *scheduler.Scheduler
	notifier Notifier
	jobs     []*scheduler.Job
}

func New(defs []model.Definition) *Manager {
	return &Manager{defs: defs}
}

func (m *Manager) SetNotifier(n Notifier) { m.notifier = n }

func (m *Manager) Start(ctx context.Context, q cellnet.EventQueue) error {
	m.sched = scheduler.New(q, scheduler.Options{})
	m.sched.Start(ctx)
	m.Replace(m.defs)
	return nil
}

func (m *Manager) Stop() {
	for _, j := range m.jobs {
		j.Cancel()
	}
	m.jobs = nil
	if m.sched != nil {
		m.sched.Stop()
		m.sched = nil
	}
}

func (m *Manager) Definitions() []model.Definition {
	out := make([]model.Definition, len(m.defs))
	copy(out, m.defs)
	for i := range out {
		out[i].Rewards = append([]model.Reward(nil), out[i].Rewards...)
	}
	return out
}

func (m *Manager) Replace(defs []model.Definition) {
	for _, j := range m.jobs {
		j.Cancel()
	}
	m.jobs = nil
	m.defs = defs
	for i := range m.defs {
		m.schedule(m.defs[i].ID)
	}
	m.notify()
}

func (m *Manager) schedule(id string) {
	d := m.find(id)
	if d == nil || m.sched == nil {
		return
	}
	now := time.Now()
	if now.Before(d.StartAt) {
		d.State = model.StateNotStarted
		m.addJob(id, d.StartAt, m.start)
		return
	}
	if now.Before(d.EndAt) {
		d.State = model.StateRunning
		m.addJob(id, d.EndAt, m.end)
		return
	}
	d.State = model.StateEnded
}

func (m *Manager) addJob(id string, at time.Time, fn func(string)) {
	j, err := m.sched.At("activity:"+id, at, scheduler.RunInQueue, func(context.Context) {
		fn(id)
	})
	if err != nil {
		if err == scheduler.ErrPastTime {
			m.schedule(id)
			return
		}
		log.Warnf("schedule activity %s at %s: %v", id, at.Format(time.RFC3339), err)
		return
	}
	m.jobs = append(m.jobs, j)
}

func (m *Manager) start(id string) {
	d := m.find(id)
	if d == nil || d.State != model.StateNotStarted {
		return
	}
	d.State = model.StateRunning
	m.notify()
	m.schedule(id)
}

func (m *Manager) end(id string) {
	d := m.find(id)
	if d == nil || d.State != model.StateRunning {
		return
	}
	d.State = model.StateEnded
	m.notify()
}

func (m *Manager) find(id string) *model.Definition {
	for i := range m.defs {
		if m.defs[i].ID == id {
			return &m.defs[i]
		}
	}
	return nil
}

func (m *Manager) notify() {
	if m.notifier == nil {
		return
	}
	m.notifier.SyncActivities(m.Definitions())
}
