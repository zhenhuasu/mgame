package queue_test

import (
	"runtime"
	"sync"
	"testing"

	"github.com/zhenhuasu/mgame/core/dsa/queue"
)

func TestMPSCNewCapacity(t *testing.T) {
	cases := []struct {
		in   int
		want int
	}{
		{-1, 2},
		{0, 2},
		{1, 2},
		{2, 2},
		{3, 4},
		{4, 4},
		{5, 8},
		{8, 8},
		{9, 16},
	}
	for _, tc := range cases {
		q := queue.NewMPSC[int](tc.in)
		if got := q.Cap(); got != tc.want {
			t.Errorf("NewMPSC(%d).Cap() = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestMPSCFIFOAndFull(t *testing.T) {
	q := queue.NewMPSC[int](2)
	if !q.Push(1) {
		t.Fatal("Push(1) = false, want true")
	}
	if !q.Push(2) {
		t.Fatal("Push(2) = false, want true")
	}
	if q.Push(3) {
		t.Fatal("Push on full queue = true, want false")
	}
	if got := q.Len(); got != 2 {
		t.Fatalf("Len = %d, want 2", got)
	}

	if v, ok := q.Pop(); !ok || v != 1 {
		t.Fatalf("Pop = (%d,%v), want (1,true)", v, ok)
	}
	if v, ok := q.Pop(); !ok || v != 2 {
		t.Fatalf("Pop = (%d,%v), want (2,true)", v, ok)
	}
	if v, ok := q.Pop(); ok {
		t.Fatalf("Pop on empty queue = (%d,true), want (zero,false)", v)
	}
	if got := q.Len(); got != 0 {
		t.Fatalf("Len = %d, want 0", got)
	}
}

func TestMPSCSlotReuse(t *testing.T) {
	q := queue.NewMPSC[int](2)
	if !q.Push(1) || !q.Push(2) {
		t.Fatal("initial pushes failed")
	}
	if v, ok := q.Pop(); !ok || v != 1 {
		t.Fatalf("Pop = (%d,%v), want (1,true)", v, ok)
	}
	if !q.Push(3) {
		t.Fatal("Push after Pop = false, want true")
	}
	if v, ok := q.Pop(); !ok || v != 2 {
		t.Fatalf("Pop = (%d,%v), want (2,true)", v, ok)
	}
	if v, ok := q.Pop(); !ok || v != 3 {
		t.Fatalf("Pop = (%d,%v), want (3,true)", v, ok)
	}
}

func TestMPSCConcurrentProducers(t *testing.T) {
	const (
		producers = 8
		per       = 500
		total     = producers * per
	)
	q := queue.NewMPSC[int](total)

	var wg sync.WaitGroup
	for p := 0; p < producers; p++ {
		wg.Add(1)
		go func(base int) {
			defer wg.Done()
			for i := 0; i < per; i++ {
				v := base*per + i
				for !q.Push(v) {
					runtime.Gosched()
				}
			}
		}(p)
	}
	wg.Wait()

	if got := q.Len(); got != total {
		t.Fatalf("Len = %d, want %d", got, total)
	}

	seen := make([]bool, total)
	for i := 0; i < total; i++ {
		v, ok := q.Pop()
		if !ok {
			t.Fatalf("Pop #%d = false, want true", i)
		}
		if v < 0 || v >= total {
			t.Fatalf("Pop #%d value = %d, want in [0,%d)", i, v, total)
		}
		if seen[v] {
			t.Fatalf("duplicate value %d", v)
		}
		seen[v] = true
	}
	if v, ok := q.Pop(); ok {
		t.Fatalf("Pop after drain = (%d,true), want (zero,false)", v)
	}
}

func TestMPSCProducerConsumerOverlap(t *testing.T) {
	const (
		producers = 4
		per       = 1000
		total     = producers * per
	)
	q := queue.NewMPSC[int](64)

	var wg sync.WaitGroup
	for p := 0; p < producers; p++ {
		wg.Add(1)
		go func(base int) {
			defer wg.Done()
			for i := 0; i < per; i++ {
				v := base*per + i
				for !q.Push(v) {
					runtime.Gosched()
				}
			}
		}(p)
	}

	seen := make([]bool, total)
	for got := 0; got < total; {
		v, ok := q.Pop()
		if !ok {
			runtime.Gosched()
			continue
		}
		if v < 0 || v >= total {
			t.Fatalf("Pop value = %d, want in [0,%d)", v, total)
		}
		if seen[v] {
			t.Fatalf("duplicate value %d", v)
		}
		seen[v] = true
		got++
	}
	wg.Wait()

	if v, ok := q.Pop(); ok {
		t.Fatalf("Pop after drain = (%d,true), want (zero,false)", v)
	}
}

func TestMPSCEmpty(t *testing.T) {
	q := queue.NewMPSC[int](2)
	if v, ok := q.Pop(); ok {
		t.Fatalf("Pop on empty queue = (%d,true), want (zero,false)", v)
	}
	if got := q.Len(); got != 0 {
		t.Fatalf("Len = %d, want 0", got)
	}
}
