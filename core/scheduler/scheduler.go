package scheduler

import (
	"container/heap"
	"context"
	"runtime/debug"
	"sync"
	"time"

	"github.com/davyxu/cellnet"
	logx "github.com/zhenhuasu/mgame/core/log"
)

var log = logx.New("scheduler")

type Options struct {
	Location *time.Location
	Overlap  Overlap
	OnPanic  func(name string, v any)
}

type Scheduler struct {
	queue cellnet.EventQueue
	opt   Options

	mu       sync.Mutex
	jobs     jobHeap
	seq      uint64
	started  bool
	stopped  bool
	timer    *time.Timer
	wake     chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc
	loopDone chan struct{}
	stopOnce sync.Once
	stopDone chan struct{}
	wg       sync.WaitGroup
}

func New(q cellnet.EventQueue, opt Options) *Scheduler {
	if opt.Location == nil {
		opt.Location = time.Local
	}
	return &Scheduler{
		queue:    q,
		opt:      opt,
		wake:     make(chan struct{}, 1),
		loopDone: make(chan struct{}),
		stopDone: make(chan struct{}),
	}
}

func (s *Scheduler) Start(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}

	s.mu.Lock()
	if s.started || s.stopped {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.mu.Unlock()

	go s.loop()
}

func (s *Scheduler) Stop() {
	s.stopOnce.Do(s.stop)
	<-s.stopDone
}

func (s *Scheduler) stop() {
	s.mu.Lock()
	s.stopped = true
	started := s.started
	if s.cancel != nil {
		s.cancel()
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.mu.Unlock()

	s.wakeLoop()
	if started {
		<-s.loopDone
	}
	s.wg.Wait()
	close(s.stopDone)
}

func (s *Scheduler) At(name string, at time.Time, mode Mode, fn func(context.Context)) (*Job, error) {
	if fn == nil {
		return nil, ErrNilFunc
	}
	if !at.After(time.Now()) {
		return nil, ErrPastTime
	}
	return s.add(&Job{
		Name:    name,
		mode:    mode,
		fn:      fn,
		next:    at,
		oneShot: true,
	})
}

func (s *Scheduler) Every(name string, d time.Duration, mode Mode, fn func(context.Context)) (*Job, error) {
	if fn == nil {
		return nil, ErrNilFunc
	}
	if d <= 0 {
		return nil, ErrInvalidInterval
	}
	return s.add(&Job{
		Name:     name,
		mode:     mode,
		fn:       fn,
		next:     time.Now().Add(d),
		interval: d,
	})
}

func (s *Scheduler) Daily(name string, hour, minute, second int, mode Mode, fn func(context.Context)) (*Job, error) {
	if fn == nil {
		return nil, ErrNilFunc
	}
	if hour < 0 || hour > 23 || minute < 0 || minute > 59 || second < 0 || second > 59 {
		return nil, ErrInvalidDailyTime
	}
	spec := &dailySpec{
		hour:   hour,
		minute: minute,
		second: second,
		loc:    s.opt.Location,
	}
	return s.add(&Job{
		Name:  name,
		mode:  mode,
		fn:    fn,
		next:  spec.next(time.Now()),
		daily: spec,
	})
}

func (s *Scheduler) add(j *Job) (*Job, error) {
	if j.mode != RunInQueue && j.mode != RunAsync {
		return nil, ErrInvalidMode
	}
	if j.mode == RunInQueue && s.queue == nil {
		return nil, ErrNoQueue
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopped {
		return nil, ErrStopped
	}
	if s.opt.Overlap != SkipIfRunning && s.opt.Overlap != AllowOverlap {
		return nil, ErrInvalidOverlap
	}

	s.seq++
	j.seq = s.seq
	j.sched = s
	j.index = -1
	heap.Push(&s.jobs, j)
	s.wakeLoop()

	return j, nil
}

func (s *Scheduler) cancelJob(j *Job) {
	s.mu.Lock()
	if j.canceled {
		s.mu.Unlock()
		return
	}
	j.canceled = true
	if j.index >= 0 && j.index < len(s.jobs) && s.jobs[j.index] == j {
		heap.Remove(&s.jobs, j.index)
	}
	s.mu.Unlock()

	s.wakeLoop()
}

func (s *Scheduler) loop() {
	defer close(s.loopDone)
	defer func() {
		s.mu.Lock()
		s.stopped = true
		s.mu.Unlock()
	}()

	for {
		s.mu.Lock()
		if s.stopped {
			s.mu.Unlock()
			return
		}
		if len(s.jobs) == 0 {
			s.mu.Unlock()
			select {
			case <-s.ctx.Done():
				return
			case <-s.wake:
				continue
			}
		}
		next := s.jobs[0].next
		s.mu.Unlock()

		delay := time.Until(next)
		if delay < 0 {
			delay = 0
		}

		s.mu.Lock()
		if s.stopped {
			s.mu.Unlock()
			return
		}
		if s.timer == nil {
			s.timer = time.NewTimer(delay)
		} else {
			resetTimer(s.timer, delay)
		}
		timer := s.timer
		s.mu.Unlock()

		select {
		case <-s.ctx.Done():
			s.mu.Lock()
			if s.timer == timer {
				s.timer.Stop()
				s.timer = nil
			}
			s.mu.Unlock()
			return
		case <-s.wake:
			continue
		case <-timer.C:
			s.fireDue(time.Now())
		}
	}
}

func resetTimer(t *time.Timer, d time.Duration) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	t.Reset(d)
}

func (s *Scheduler) wakeLoop() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Scheduler) fireDue(now time.Time) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}

	var due []*Job
	for len(s.jobs) > 0 && !s.jobs[0].next.After(now) {
		j := heap.Pop(&s.jobs).(*Job)
		if j.canceled {
			continue
		}
		if j.oneShot {
			due = append(due, j)
			continue
		}
		j.next = j.advance(now)
		heap.Push(&s.jobs, j)
		due = append(due, j)
	}
	s.mu.Unlock()

	for _, j := range due {
		s.dispatch(j)
	}
}

func (s *Scheduler) dispatch(j *Job) {
	s.mu.Lock()
	if s.stopped || j.canceled {
		s.mu.Unlock()
		return
	}
	if s.opt.Overlap == SkipIfRunning {
		if !j.running.CompareAndSwap(false, true) {
			s.mu.Unlock()
			return
		}
	} else {
		j.running.Store(true)
	}
	if j.mode == RunAsync {
		s.wg.Add(1)
	}
	s.mu.Unlock()

	if j.mode == RunInQueue {
		s.queue.Post(func() {
			s.run(j)
		})
		return
	}

	go func() {
		defer s.wg.Done()
		s.run(j)
	}()
}

func (s *Scheduler) run(j *Job) {
	defer j.running.Store(false)

	s.mu.Lock()
	canceled := j.canceled || s.stopped
	ctx := s.ctx
	s.mu.Unlock()
	if canceled {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	defer func() {
		if v := recover(); v != nil {
			log.Errorf("job panic name=%s panic=%v stack=%s", j.Name, v, debug.Stack())
			if s.opt.OnPanic != nil {
				s.opt.OnPanic(j.Name, v)
			}
		}
	}()

	j.fn(ctx)
}
