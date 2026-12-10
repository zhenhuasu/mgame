package queue_test

import (
	"testing"

	"github.com/zhenhuasu/mgame/core/dsa/queue"
)

func TestPriorityMinHeap(t *testing.T) {
	q := queue.NewPriority[int](func(a, b int) bool { return a < b })
	q.Add(5, 1, 3, 1, 4)

	if got := q.Size(); got != 5 {
		t.Fatalf("Size = %d, want 5", got)
	}
	if v, ok := q.Peek(); !ok || v != 1 {
		t.Fatalf("Peek = (%d,%v), want (1,true)", v, ok)
	}

	want := []int{1, 1, 3, 4, 5}
	for _, expected := range want {
		if v, ok := q.Pop(); !ok || v != expected {
			t.Fatalf("Pop = (%d,%v), want (%d,true)", v, ok, expected)
		}
	}
	if !q.Empty() {
		t.Fatal("priority queue should be empty")
	}
}

func TestPriorityMaxHeap(t *testing.T) {
	q := queue.NewPriority[int](func(a, b int) bool { return a > b })
	q.Add(2, 5, 1, 4)

	want := []int{5, 4, 2, 1}
	for _, expected := range want {
		if v, ok := q.Pop(); !ok || v != expected {
			t.Fatalf("Pop = (%d,%v), want (%d,true)", v, ok, expected)
		}
	}
}

func TestPriorityRangeAndClear(t *testing.T) {
	q := queue.NewPriority[int](func(a, b int) bool { return a < b })
	q.Add(3, 1, 2)

	seen := make(map[int]bool)
	q.Range(func(v int) bool {
		seen[v] = true
		return true
	})
	if len(seen) != 3 || !seen[1] || !seen[2] || !seen[3] {
		t.Fatalf("Range saw %v, want {1,2,3}", seen)
	}

	q.Clear()
	if !q.Empty() || q.Size() != 0 {
		t.Fatal("priority queue should be empty after Clear")
	}
	if _, ok := q.Peek(); ok {
		t.Fatal("Peek on empty priority queue should return false")
	}

	q.Push(9)
	if v, ok := q.Pop(); !ok || v != 9 {
		t.Fatalf("Pop after reuse = (%d,%v), want (9,true)", v, ok)
	}
}

func TestNewPriorityNilLessPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("NewPriority(nil) should panic")
		}
	}()
	queue.NewPriority[int](nil)
}
