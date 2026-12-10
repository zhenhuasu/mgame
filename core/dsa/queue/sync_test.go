package queue_test

import (
	"sync"
	"testing"

	"github.com/zhenhuasu/mgame/core/dsa/queue"
)

func TestSyncQueue(t *testing.T) {
	s := queue.NewSync[int](queue.NewRing[int](0))
	s.Add(1, 2)
	s.PushLast(3)

	if got := s.Size(); got != 3 {
		t.Fatalf("Size = %d, want 3", got)
	}
	if v, ok := s.PeekFirst(); !ok || v != 1 {
		t.Fatalf("PeekFirst = (%d,%v), want (1,true)", v, ok)
	}
	if v, ok := s.PollFirst(); !ok || v != 1 {
		t.Fatalf("PollFirst = (%d,%v), want (1,true)", v, ok)
	}
	s.RemoveFirst()
	if v, ok := s.PollFirst(); !ok || v != 3 {
		t.Fatalf("PollFirst = (%d,%v), want (3,true)", v, ok)
	}
	if !s.Empty() {
		t.Fatal("sync queue should be empty")
	}

	s.PushLast(4)
	s.Clear()
	if !s.Empty() || s.Size() != 0 {
		t.Fatal("sync queue should be empty after Clear")
	}
}

func TestSyncConcurrentPushAndSnapshotRange(t *testing.T) {
	const n = 128
	s := queue.NewSync[int](queue.NewRing[int](0))

	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(v int) {
			defer wg.Done()
			s.PushLast(v)
		}(i)
	}
	wg.Wait()

	if got := s.Size(); got != n {
		t.Fatalf("Size = %d, want %d", got, n)
	}

	seen := make(map[int]bool, n)
	s.Range(func(v int) bool {
		// 回调在锁外执行，这里调用 Size 不应死锁。
		if s.Size() != n {
			t.Errorf("Size inside Range = %d, want %d", s.Size(), n)
		}
		seen[v] = true
		return true
	})
	if len(seen) != n {
		t.Fatalf("Range saw %d unique values, want %d", len(seen), n)
	}
}

func TestSyncRangeEarlyStop(t *testing.T) {
	s := queue.NewSync[int](queue.NewLinked[int]())
	s.Add(1, 2, 3)

	var got []int
	s.Range(func(v int) bool {
		got = append(got, v)
		return v < 2
	})
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("Range got %v, want [1 2]", got)
	}
}

func TestSyncPriority(t *testing.T) {
	s := queue.NewSyncPriority(queue.NewPriority[int](func(a, b int) bool { return a < b }))
	s.Add(3, 1, 2)
	s.Push(0)

	if got := s.Size(); got != 4 {
		t.Fatalf("Size = %d, want 4", got)
	}
	if v, ok := s.Peek(); !ok || v != 0 {
		t.Fatalf("Peek = (%d,%v), want (0,true)", v, ok)
	}
	if v, ok := s.Pop(); !ok || v != 0 {
		t.Fatalf("Pop = (%d,%v), want (0,true)", v, ok)
	}

	seen := 0
	s.Range(func(int) bool {
		seen++
		// 回调在锁外执行，这里调用 Size 不应死锁。
		_ = s.Size()
		return true
	})
	if seen != 3 {
		t.Fatalf("Range saw %d values, want 3", seen)
	}

	s.Clear()
	if !s.Empty() || s.Size() != 0 {
		t.Fatal("sync priority queue should be empty after Clear")
	}
	if _, ok := s.Pop(); ok {
		t.Fatal("Pop on empty sync priority queue should return false")
	}
}

func TestNewSyncNilPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("NewSync(nil) should panic")
		}
	}()
	queue.NewSync[int](nil)
}

func TestNewSyncPriorityNilPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("NewSyncPriority(nil) should panic")
		}
	}()
	queue.NewSyncPriority[int](nil)
}
