package scheduler

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/davyxu/cellnet"
)

type fakeQueue struct {
	callbacks chan func()
}

func newFakeQueue(size int) *fakeQueue {
	return &fakeQueue{callbacks: make(chan func(), size)}
}

func (q *fakeQueue) StartLoop() cellnet.EventQueue {
	return q
}

func (q *fakeQueue) StopLoop() cellnet.EventQueue {
	return q
}

func (q *fakeQueue) Wait() {}

func (q *fakeQueue) Post(fn func()) {
	q.callbacks <- fn
}

func (q *fakeQueue) EnableCapturePanic(bool) {}

func waitSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("timeout")
	}
}

func TestEveryAsync(t *testing.T) {
	s := New(nil, Options{})
	s.Start(context.Background())
	defer s.Stop()

	ch := make(chan struct{}, 4)
	if _, err := s.Every("every", 10*time.Millisecond, RunAsync, func(context.Context) {
		select {
		case ch <- struct{}{}:
		default:
		}
	}); err != nil {
		t.Fatal(err)
	}

	waitSignal(t, ch)
	waitSignal(t, ch)
}

func TestEveryCancel(t *testing.T) {
	s := New(nil, Options{})
	s.Start(context.Background())
	defer s.Stop()

	var count atomic.Int32
	j, err := s.Every("cancel", 20*time.Millisecond, RunAsync, func(context.Context) {
		count.Add(1)
	})
	if err != nil {
		t.Fatal(err)
	}
	j.Cancel()

	time.Sleep(80 * time.Millisecond)
	if got := count.Load(); got != 0 {
		t.Fatalf("canceled job fired %d times", got)
	}
}

func TestAt(t *testing.T) {
	s := New(nil, Options{})
	s.Start(context.Background())
	defer s.Stop()

	ch := make(chan struct{}, 1)
	if _, err := s.At("at", time.Now().Add(20*time.Millisecond), RunAsync, func(context.Context) {
		ch <- struct{}{}
	}); err != nil {
		t.Fatal(err)
	}

	waitSignal(t, ch)
	select {
	case <-ch:
		t.Fatal("one-shot job fired twice")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestDailyNext(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*60*60)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, loc)

	if got, want := (&dailySpec{hour: 9, loc: loc}).next(now), time.Date(2026, 12, 2, 9, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("next day got %v want %v", got, want)
	}
	if got, want := (&dailySpec{hour: 11, loc: loc}).next(now), time.Date(2026, 12, 1, 11, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("same day got %v want %v", got, want)
	}
	if got, want := (&dailySpec{hour: 10, loc: loc}).next(now), time.Date(2026, 12, 2, 10, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("exact time got %v want %v", got, want)
	}
}

func TestRunInQueue(t *testing.T) {
	q := newFakeQueue(64)
	s := New(q, Options{})
	s.Start(context.Background())
	defer s.Stop()

	ch := make(chan struct{}, 1)
	if _, err := s.Every("queue", 10*time.Millisecond, RunInQueue, func(context.Context) {
		ch <- struct{}{}
	}); err != nil {
		t.Fatal(err)
	}

	select {
	case fn := <-q.callbacks:
		fn()
	case <-time.After(time.Second):
		t.Fatal("queue callback not posted")
	}
	waitSignal(t, ch)
}

func TestSkipIfRunning(t *testing.T) {
	s := New(nil, Options{})
	s.Start(context.Background())
	defer s.Stop()

	started := make(chan struct{}, 8)
	release := make(chan struct{})
	var count atomic.Int32
	if _, err := s.Every("skip", 10*time.Millisecond, RunAsync, func(context.Context) {
		count.Add(1)
		started <- struct{}{}
		<-release
	}); err != nil {
		t.Fatal(err)
	}

	waitSignal(t, started)
	time.Sleep(50 * time.Millisecond)
	if got := count.Load(); got != 1 {
		t.Fatalf("overlapping job started %d times", got)
	}
	close(release)
}

func TestAllowOverlap(t *testing.T) {
	s := New(nil, Options{Overlap: AllowOverlap})
	s.Start(context.Background())
	defer s.Stop()

	started := make(chan struct{}, 8)
	release := make(chan struct{})
	if _, err := s.Every("allow", 10*time.Millisecond, RunAsync, func(context.Context) {
		started <- struct{}{}
		<-release
	}); err != nil {
		t.Fatal(err)
	}

	waitSignal(t, started)
	waitSignal(t, started)
	close(release)
}

func TestPanicIsolation(t *testing.T) {
	panicCh := make(chan string, 1)
	s := New(nil, Options{OnPanic: func(name string, v any) {
		select {
		case panicCh <- name:
		default:
		}
	}})
	s.Start(context.Background())
	defer s.Stop()

	if _, err := s.Every("panic", 10*time.Millisecond, RunAsync, func(context.Context) {
		panic("boom")
	}); err != nil {
		t.Fatal(err)
	}

	select {
	case name := <-panicCh:
		if name != "panic" {
			t.Fatalf("panic name %q", name)
		}
	case <-time.After(time.Second):
		t.Fatal("panic not reported")
	}

	okCh := make(chan struct{}, 1)
	if _, err := s.Every("ok", 10*time.Millisecond, RunAsync, func(context.Context) {
		select {
		case okCh <- struct{}{}:
		default:
		}
	}); err != nil {
		t.Fatal(err)
	}
	waitSignal(t, okCh)
}

func TestValidation(t *testing.T) {
	s := New(nil, Options{})
	fn := func(context.Context) {}

	if _, err := s.Every("", time.Second, RunAsync, nil); !errors.Is(err, ErrNilFunc) {
		t.Fatalf("nil func err %v", err)
	}
	if _, err := s.Every("", 0, RunAsync, fn); !errors.Is(err, ErrInvalidInterval) {
		t.Fatalf("interval err %v", err)
	}
	if _, err := s.At("", time.Now().Add(-time.Second), RunAsync, fn); !errors.Is(err, ErrPastTime) {
		t.Fatalf("past time err %v", err)
	}
	if _, err := s.Daily("", 24, 0, 0, RunAsync, fn); !errors.Is(err, ErrInvalidDailyTime) {
		t.Fatalf("daily err %v", err)
	}
	if _, err := s.Every("", time.Second, RunInQueue, fn); !errors.Is(err, ErrNoQueue) {
		t.Fatalf("queue err %v", err)
	}
	if _, err := s.Every("", time.Second, Mode(9), fn); !errors.Is(err, ErrInvalidMode) {
		t.Fatalf("mode err %v", err)
	}

	bad := New(nil, Options{Overlap: Overlap(9)})
	if _, err := bad.Every("", time.Second, RunAsync, fn); !errors.Is(err, ErrInvalidOverlap) {
		t.Fatalf("overlap err %v", err)
	}

	s.Stop()
	if _, err := s.Every("", time.Second, RunAsync, fn); !errors.Is(err, ErrStopped) {
		t.Fatalf("stopped err %v", err)
	}
}

func TestStop(t *testing.T) {
	s := New(nil, Options{})
	s.Start(context.Background())

	ch := make(chan struct{}, 8)
	var count atomic.Int32
	if _, err := s.Every("stop", 5*time.Millisecond, RunAsync, func(context.Context) {
		count.Add(1)
		select {
		case ch <- struct{}{}:
		default:
		}
	}); err != nil {
		t.Fatal(err)
	}
	waitSignal(t, ch)

	s.Stop()
	n := count.Load()
	time.Sleep(30 * time.Millisecond)
	if got := count.Load(); got != n {
		t.Fatalf("job fired after stop: before=%d after=%d", n, got)
	}

	s.Stop()
	if _, err := s.Every("after", time.Second, RunAsync, func(context.Context) {}); !errors.Is(err, ErrStopped) {
		t.Fatalf("schedule after stop err %v", err)
	}
}
