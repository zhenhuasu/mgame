package handler

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zhenhuasu/mgame/core/svcproc"
)

func TestHandlerWorkerPoolProcessesJobs(t *testing.T) {
	h := New(nil, "", "")
	h.Start(context.Background())
	var count atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		h.submit(func() {
			count.Add(1)
			wg.Done()
		})
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker pool did not process all jobs")
	}
	h.Stop()
	if got := count.Load(); got != 200 {
		t.Fatalf("processed=%d want 200", got)
	}
}

func TestHandlerSubmitAfterStopDrops(t *testing.T) {
	h := New(nil, "", "")
	ctx, cancel := context.WithCancel(context.Background())
	h.Start(ctx)
	cancel()
	h.Stop()

	ran := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		h.submit(func() { ran <- struct{}{} })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("submit blocked after stop")
	}
	select {
	case <-ran:
		t.Fatal("job ran after stop")
	default:
	}
}

func TestHandlerReqContext(t *testing.T) {
	h := New(nil, "", "")
	h.Start(context.Background())
	defer h.Stop()
	ctx, cancel, role := h.reqContext(svcproc.TransmitContext{UID: 1, RoleID: 2, RoleName: "r", RoleLevel: 3})
	defer cancel()
	if role.RoleID != 2 || role.Name != "r" || role.Level != 3 {
		t.Fatalf("role=%+v", role)
	}
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > reqTimeout+time.Second {
		t.Fatalf("deadline missing or too far: %v ok=%v", deadline, ok)
	}
}
