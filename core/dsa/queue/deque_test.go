package queue_test

import (
	"testing"

	"github.com/zhenhuasu/mgame/core/dsa/queue"
)

func TestDequeBothEnds(t *testing.T) {
	q := queue.NewDeque[int](2)
	q.PushLast(2)
	q.PushLast(3)
	q.PushFirst(1) // 触发扩容

	if v, ok := q.PeekFirst(); !ok || v != 1 {
		t.Fatalf("PeekFirst = (%d,%v), want (1,true)", v, ok)
	}
	if v, ok := q.PeekLast(); !ok || v != 3 {
		t.Fatalf("PeekLast = (%d,%v), want (3,true)", v, ok)
	}
	if v, ok := q.PollLast(); !ok || v != 3 {
		t.Fatalf("PollLast = (%d,%v), want (3,true)", v, ok)
	}
	if v, ok := q.PollFirst(); !ok || v != 1 {
		t.Fatalf("PollFirst = (%d,%v), want (1,true)", v, ok)
	}
	if v, ok := q.PollFirst(); !ok || v != 2 {
		t.Fatalf("PollFirst = (%d,%v), want (2,true)", v, ok)
	}
	if !q.Empty() {
		t.Fatal("deque should be empty")
	}
}

func TestDequeWrapAndAdd(t *testing.T) {
	q := queue.NewDeque[int](2)
	q.PushLast(1)
	q.PushLast(2)
	if v, ok := q.PollFirst(); !ok || v != 1 {
		t.Fatalf("PollFirst = (%d,%v), want (1,true)", v, ok)
	}

	q.PushLast(3)
	q.PushFirst(0)
	q.Add(4, 5)

	want := []int{0, 2, 3, 4, 5}
	var got []int
	q.Range(func(v int) bool {
		got = append(got, v)
		return true
	})
	if len(got) != len(want) {
		t.Fatalf("Range got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Range got %v, want %v", got, want)
		}
	}

	if v, ok := q.PollLast(); !ok || v != 5 {
		t.Fatalf("PollLast = (%d,%v), want (5,true)", v, ok)
	}
	q.RemoveLast()
	q.RemoveFirst()
	if q.Size() != 2 {
		t.Fatalf("Size = %d, want 2", q.Size())
	}
}

func TestDequeEmpty(t *testing.T) {
	var q queue.Deque[int]
	if _, ok := q.PeekFirst(); ok {
		t.Fatal("PeekFirst on empty deque should return false")
	}
	if _, ok := q.PeekLast(); ok {
		t.Fatal("PeekLast on empty deque should return false")
	}
	if _, ok := q.PollFirst(); ok {
		t.Fatal("PollFirst on empty deque should return false")
	}
	if _, ok := q.PollLast(); ok {
		t.Fatal("PollLast on empty deque should return false")
	}
	q.RemoveFirst()
	q.RemoveLast()

	q.Clear()
	q.PushFirst(1)
	q.PushLast(2)
	if v, ok := q.PollLast(); !ok || v != 2 {
		t.Fatalf("PollLast = (%d,%v), want (2,true)", v, ok)
	}
	if v, ok := q.PollFirst(); !ok || v != 1 {
		t.Fatalf("PollFirst = (%d,%v), want (1,true)", v, ok)
	}
}

func TestNewDequeNegativeCapacityPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("NewDeque(-1) should panic")
		}
	}()
	queue.NewDeque[int](-1)
}
