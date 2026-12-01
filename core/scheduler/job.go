package scheduler

import (
	"context"
	"errors"
	"sync/atomic"
	"time"
)

type Mode uint8

const (
	RunInQueue Mode = iota
	RunAsync
)

type Overlap uint8

const (
	SkipIfRunning Overlap = iota
	AllowOverlap
)

var (
	ErrStopped          = errors.New("scheduler stopped")
	ErrNoQueue          = errors.New("scheduler queue is nil")
	ErrNilFunc          = errors.New("scheduler job func is nil")
	ErrPastTime         = errors.New("scheduler time is in the past")
	ErrInvalidInterval  = errors.New("scheduler interval must be positive")
	ErrInvalidDailyTime = errors.New("scheduler daily time out of range")
	ErrInvalidMode      = errors.New("scheduler invalid mode")
	ErrInvalidOverlap   = errors.New("scheduler invalid overlap")
)

type Job struct {
	Name string

	sched    *Scheduler
	mode     Mode
	fn       func(context.Context)
	next     time.Time
	interval time.Duration
	daily    *dailySpec
	oneShot  bool
	canceled bool
	index    int
	seq      uint64
	running  atomic.Bool
}

func (j *Job) Cancel() {
	if j == nil || j.sched == nil {
		return
	}
	j.sched.cancelJob(j)
}

type jobHeap []*Job

func (h jobHeap) Len() int {
	return len(h)
}

func (h jobHeap) Less(i, j int) bool {
	if h[i].next.Equal(h[j].next) {
		return h[i].seq < h[j].seq
	}
	return h[i].next.Before(h[j].next)
}

func (h jobHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index = i
	h[j].index = j
}

func (h *jobHeap) Push(x any) {
	j := x.(*Job)
	j.index = len(*h)
	*h = append(*h, j)
}

func (h *jobHeap) Pop() any {
	old := *h
	n := len(old)
	j := old[n-1]
	old[n-1] = nil
	j.index = -1
	*h = old[:n-1]
	return j
}
