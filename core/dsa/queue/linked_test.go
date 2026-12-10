package queue_test

import (
	"testing"

	"github.com/zhenhuasu/mgame/core/dsa/queue"
)

func TestLinkedFIFO(t *testing.T) {
	var q queue.Linked[int]
	q.Add(1, 2, 3)

	if got := q.Size(); got != 3 {
		t.Fatalf("Size = %d, want 3", got)
	}
	if v, ok := q.PeekFirst(); !ok || v != 1 {
		t.Fatalf("PeekFirst = (%d,%v), want (1,true)", v, ok)
	}

	if v, ok := q.PollFirst(); !ok || v != 1 {
		t.Fatalf("PollFirst = (%d,%v), want (1,true)", v, ok)
	}
	q.RemoveFirst()
	if v, ok := q.PeekFirst(); !ok || v != 3 {
		t.Fatalf("PeekFirst = (%d,%v), want (3,true)", v, ok)
	}
	if v, ok := q.PollFirst(); !ok || v != 3 {
		t.Fatalf("PollFirst = (%d,%v), want (3,true)", v, ok)
	}
	if !q.Empty() {
		t.Fatal("linked queue should be empty")
	}

	q.RemoveFirst()
	if _, ok := q.PollFirst(); ok {
		t.Fatal("PollFirst on empty linked queue should return false")
	}
	if _, ok := q.PeekFirst(); ok {
		t.Fatal("PeekFirst on empty linked queue should return false")
	}
}

func TestLinkedClearAndRange(t *testing.T) {
	q := queue.NewLinked[int]()
	q.Add(10, 20, 30, 40)

	var got []int
	q.Range(func(v int) bool {
		got = append(got, v)
		return len(got) < 3
	})
	if len(got) != 3 || got[0] != 10 || got[1] != 20 || got[2] != 30 {
		t.Fatalf("Range got %v, want [10 20 30]", got)
	}

	q.Clear()
	if !q.Empty() || q.Size() != 0 {
		t.Fatal("linked queue should be empty after Clear")
	}

	q.PushLast(7)
	if v, ok := q.PollFirst(); !ok || v != 7 {
		t.Fatalf("PollFirst after reuse = (%d,%v), want (7,true)", v, ok)
	}
}
