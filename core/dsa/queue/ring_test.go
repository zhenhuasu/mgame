package queue_test

import (
	"testing"

	"github.com/zhenhuasu/mgame/core/dsa/queue"
)

func TestRingZeroValueFIFO(t *testing.T) {
	var q queue.Ring[int]
	if !q.Empty() {
		t.Fatal("new ring should be empty")
	}
	if _, ok := q.PeekFirst(); ok {
		t.Fatal("PeekFirst on empty ring should return false")
	}
	if _, ok := q.PollFirst(); ok {
		t.Fatal("PollFirst on empty ring should return false")
	}
	q.RemoveFirst()

	q.Add(1, 2, 3)
	if got := q.Size(); got != 3 {
		t.Fatalf("Size = %d, want 3", got)
	}

	for want := 1; want <= 3; want++ {
		if v, ok := q.PeekFirst(); !ok || v != want {
			t.Fatalf("PeekFirst = (%d,%v), want (%d,true)", v, ok, want)
		}
		if v, ok := q.PollFirst(); !ok || v != want {
			t.Fatalf("PollFirst = (%d,%v), want (%d,true)", v, ok, want)
		}
	}
	if !q.Empty() {
		t.Fatal("ring should be empty after draining")
	}
}

func TestRingWrapAndGrow(t *testing.T) {
	q := queue.NewRing[int](2)
	q.PushLast(1)
	q.PushLast(2)
	if v, ok := q.PollFirst(); !ok || v != 1 {
		t.Fatalf("PollFirst = (%d,%v), want (1,true)", v, ok)
	}

	// 复用已释放的槽位，触发环形绕回。
	q.PushLast(3)
	if v, ok := q.PeekFirst(); !ok || v != 2 {
		t.Fatalf("PeekFirst = (%d,%v), want (2,true)", v, ok)
	}
	if v, ok := q.PollFirst(); !ok || v != 2 {
		t.Fatalf("PollFirst = (%d,%v), want (2,true)", v, ok)
	}
	if v, ok := q.PollFirst(); !ok || v != 3 {
		t.Fatalf("PollFirst = (%d,%v), want (3,true)", v, ok)
	}

	// 继续写入超过初始容量，触发扩容。
	q.Add(4, 5, 6, 7)
	for want := 4; want <= 7; want++ {
		if v, ok := q.PollFirst(); !ok || v != want {
			t.Fatalf("PollFirst = (%d,%v), want (%d,true)", v, ok, want)
		}
	}
}

func TestRingRangeAndClear(t *testing.T) {
	q := queue.NewRing[int](0)
	q.Add(1, 2, 3, 4)

	var got []int
	q.Range(func(v int) bool {
		got = append(got, v)
		return v < 2
	})
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("Range got %v, want [1 2]", got)
	}

	q.Clear()
	if !q.Empty() || q.Size() != 0 {
		t.Fatal("ring should be empty after Clear")
	}

	q.Add(9)
	if v, ok := q.PollFirst(); !ok || v != 9 {
		t.Fatalf("PollFirst after reuse = (%d,%v), want (9,true)", v, ok)
	}
}

func TestNewRingNegativeCapacityPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("NewRing(-1) should panic")
		}
	}()
	queue.NewRing[int](-1)
}
