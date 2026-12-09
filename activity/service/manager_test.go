package service

import (
	"context"
	"testing"
	"time"

	"github.com/davyxu/cellnet"

	"github.com/zhenhuasu/mgame/activity/model"
	"github.com/zhenhuasu/mgame/gamedata"
)

type fakeNotifier struct {
	ch chan []model.Definition
}

func (f *fakeNotifier) SyncActivities(defs []model.Definition) {
	f.ch <- defs
}

func newTestQueue(t *testing.T) cellnet.EventQueue {
	t.Helper()
	q := cellnet.NewEventQueue()
	q.StartLoop()
	t.Cleanup(func() { q.StopLoop() })
	return q
}

func waitState(t *testing.T, ch <-chan []model.Definition, id string, want model.State) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case defs := <-ch:
			for _, d := range defs {
				if d.ID == id && d.State == want {
					return
				}
			}
		case <-deadline:
			t.Fatalf("activity %s did not reach state %d", id, want)
		}
	}
}

func TestManagerRunningAndTransitions(t *testing.T) {
	now := time.Now()
	defs := []model.Definition{{
		ID: "a", Name: "A", StartAt: now.Add(-time.Minute), EndAt: now.Add(time.Hour),
		ConditionType: gamedata.ActivityConditionTypeLevel, Target: 1,
	}}
	q := newTestQueue(t)
	n := &fakeNotifier{ch: make(chan []model.Definition, 16)}
	m := New(defs)
	m.SetNotifier(n)
	if err := m.Start(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	waitState(t, n.ch, "a", model.StateRunning)

	start := time.Now().Add(40 * time.Millisecond)
	end := start.Add(60 * time.Millisecond)
	defs = []model.Definition{{
		ID: "b", Name: "B", StartAt: start, EndAt: end,
		ConditionType: gamedata.ActivityConditionTypeLogin, Target: 1,
	}}
	done := make(chan struct{})
	q.Post(func() {
		m.Replace(defs)
		close(done)
	})
	<-done
	waitState(t, n.ch, "b", model.StateNotStarted)
	waitState(t, n.ch, "b", model.StateRunning)
	waitState(t, n.ch, "b", model.StateEnded)
}

func TestManagerReplaceCancelsOldJobs(t *testing.T) {
	start := time.Now().Add(80 * time.Millisecond)
	q := newTestQueue(t)
	n := &fakeNotifier{ch: make(chan []model.Definition, 32)}
	m := New([]model.Definition{{
		ID: "old", Name: "Old", StartAt: start, EndAt: start.Add(time.Hour),
		ConditionType: gamedata.ActivityConditionTypeLevel, Target: 1,
	}})
	m.SetNotifier(n)
	if err := m.Start(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	waitState(t, n.ch, "old", model.StateNotStarted)

	done := make(chan struct{})
	q.Post(func() {
		m.Replace([]model.Definition{{
			ID: "new", Name: "New", StartAt: time.Now().Add(-time.Minute), EndAt: time.Now().Add(time.Hour),
			ConditionType: gamedata.ActivityConditionTypeLevel, Target: 1,
		}})
		close(done)
	})
	<-done
	waitState(t, n.ch, "new", model.StateRunning)

	time.Sleep(120 * time.Millisecond)
	for {
		select {
		case defs := <-n.ch:
			for _, d := range defs {
				if d.ID == "old" && d.State == model.StateRunning {
					t.Fatal("old activity started after replace")
				}
			}
		default:
			return
		}
	}
}

func TestManagerWaitsForServerOpenAt(t *testing.T) {
	q := newTestQueue(t)
	n := &fakeNotifier{ch: make(chan []model.Definition, 16)}
	m := New([]model.Definition{{
		ID: "cycle", Name: "C",
		Schedule:      model.Schedule{Type: model.ScheduleCycle, DurationDays: 1, IntervalDays: 1},
		ConditionType: gamedata.ActivityConditionTypeLevel, Target: 1,
	}})
	m.SetNotifier(n)
	if !m.RequiresOpenAt() {
		t.Fatal("cycle activity should require open time")
	}
	if err := m.Start(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	if defs := m.Definitions(); len(defs) != 0 {
		t.Fatalf("unbound defs should be hidden: %+v", defs)
	}

	openAt := time.Now().Add(-time.Hour)
	done := make(chan struct{})
	q.Post(func() {
		m.SetServerOpenAt(openAt)
		close(done)
	})
	<-done
	waitState(t, n.ch, "cycle", model.StateRunning)
	defs := m.Definitions()
	if len(defs) != 1 || !defs[0].StartAt.Equal(openAt) {
		t.Fatalf("resolved defs = %+v", defs)
	}
}
