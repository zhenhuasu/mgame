package service

import (
	"context"
	"testing"
	"time"

	"github.com/davyxu/cellnet"

	pb "github.com/zhenhuasu/mgame/proto"
)

type fakeNotifier struct {
	ch chan []Definition
}

func (f *fakeNotifier) SyncActivities(defs []Definition) {
	f.ch <- defs
}

func newTestQueue(t *testing.T) cellnet.EventQueue {
	t.Helper()
	q := cellnet.NewEventQueue()
	q.StartLoop()
	t.Cleanup(func() { q.StopLoop() })
	return q
}

func waitState(t *testing.T, ch <-chan []Definition, id int64, want pb.ActivityState) {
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
			t.Fatalf("activity %d did not reach state %d", id, want)
		}
	}
}

func TestManagerRunningAndTransitions(t *testing.T) {
	now := time.Now()
	defs := []Definition{{
		ID: 1, Name: "A", StartAt: now.Add(-time.Minute), EndAt: now.Add(time.Hour),
	}}
	q := newTestQueue(t)
	n := &fakeNotifier{ch: make(chan []Definition, 16)}
	m := New(defs)
	m.SetNotifier(n)
	if err := m.Start(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	waitState(t, n.ch, 1, pb.ActivityState_ACTIVITY_STATE_RUNNING)

	start := time.Now().Add(40 * time.Millisecond)
	end := start.Add(60 * time.Millisecond)
	defs = []Definition{{
		ID: 2, Name: "B", StartAt: start, EndAt: end,
	}}
	done := make(chan struct{})
	q.Post(func() {
		m.Replace(defs)
		close(done)
	})
	<-done
	waitState(t, n.ch, 2, pb.ActivityState_ACTIVITY_STATE_NOT_STARTED)
	waitState(t, n.ch, 2, pb.ActivityState_ACTIVITY_STATE_RUNNING)
	waitState(t, n.ch, 2, pb.ActivityState_ACTIVITY_STATE_ENDED)
}

func TestManagerReplaceCancelsOldJobs(t *testing.T) {
	start := time.Now().Add(80 * time.Millisecond)
	q := newTestQueue(t)
	n := &fakeNotifier{ch: make(chan []Definition, 32)}
	m := New([]Definition{{
		ID: 3, Name: "Old", StartAt: start, EndAt: start.Add(time.Hour),
	}})
	m.SetNotifier(n)
	if err := m.Start(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	waitState(t, n.ch, 3, pb.ActivityState_ACTIVITY_STATE_NOT_STARTED)

	done := make(chan struct{})
	q.Post(func() {
		m.Replace([]Definition{{
			ID: 4, Name: "New", StartAt: time.Now().Add(-time.Minute), EndAt: time.Now().Add(time.Hour),
		}})
		close(done)
	})
	<-done
	waitState(t, n.ch, 4, pb.ActivityState_ACTIVITY_STATE_RUNNING)

	time.Sleep(120 * time.Millisecond)
	for {
		select {
		case defs := <-n.ch:
			for _, d := range defs {
				if d.ID == 3 && d.State == pb.ActivityState_ACTIVITY_STATE_RUNNING {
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
	n := &fakeNotifier{ch: make(chan []Definition, 16)}
	m := New([]Definition{{
		ID: 5, Name: "C",
		Schedule: Schedule{Type: ScheduleCycle, DurationDays: 1, IntervalDays: 1},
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
	waitState(t, n.ch, 5, pb.ActivityState_ACTIVITY_STATE_RUNNING)
	defs := m.Definitions()
	if len(defs) != 1 || !defs[0].StartAt.Equal(openAt) {
		t.Fatalf("resolved defs = %+v", defs)
	}
}
