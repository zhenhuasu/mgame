package maps

import (
	"sync"
	"testing"
)

func TestSyncMapBasics(t *testing.T) {
	raw := NewHashMap[int, string](0)
	m := NewSyncMap[int, string](raw)

	if !m.Empty() {
		t.Fatal("new map should be empty")
	}

	if v, loaded := m.LoadOrStore(1, "a"); loaded || v != "a" {
		t.Fatalf("first LoadOrStore = %q, %v", v, loaded)
	}
	if v, loaded := m.LoadOrStore(1, "b"); !loaded || v != "a" {
		t.Fatalf("second LoadOrStore = %q, %v", v, loaded)
	}
	if v, ok := m.LoadAndDelete(1); !ok || v != "a" {
		t.Fatalf("LoadAndDelete(1) = %q, %v", v, ok)
	}
	if v, ok := m.LoadAndDelete(1); ok || v != "" {
		t.Fatalf("second LoadAndDelete(1) = %q, %v", v, ok)
	}

	m.Store(2, "b")
	if v, ok := m.Load(2); !ok || v != "b" {
		t.Fatalf("Load(2) = %q, %v", v, ok)
	}
	if m.Get(2) != "b" {
		t.Fatalf("Get(2) = %q", m.Get(2))
	}
	if !m.HasKey(2) {
		t.Fatal("HasKey(2) should be true")
	}
	if m.Size() != 1 {
		t.Fatalf("Size() = %d, want 1", m.Size())
	}
	if m.String() == "" {
		t.Fatal("String() should not be empty")
	}

	dump := m.Dump()
	dump[2] = "changed"
	if m.Get(2) != "b" {
		t.Fatal("Dump() should return a copy")
	}

	m.Clear()
	if !m.Empty() {
		t.Fatal("after Clear map should be empty")
	}
}

func TestSyncMapRaise(t *testing.T) {
	raw := NewHashMap[int, string](0)
	m := NewSyncMap[int, string](raw)

	m.Store(1, "a")
	raised := m.Raise()
	if raised != raw {
		t.Fatal("Raise() should return the underlying map")
	}
	raised.Store(2, "b")
	if v, ok := m.Load(2); !ok || v != "b" {
		t.Fatalf("Load(2) = %q, %v", v, ok)
	}
}

func TestSyncMapRangeSnapshotAndReentry(t *testing.T) {
	m := NewSyncMap[int, string](NewHashMap[int, string](0))
	m.Store(1, "a")

	visited := 0
	m.Range(func(k int, v string) bool {
		visited++
		m.Store(2, "b")
		m.Delete(1)
		return true
	})
	if visited != 1 {
		t.Fatalf("snapshot visits = %d, want 1", visited)
	}
	if m.HasKey(1) {
		t.Fatal("callback deletes should apply")
	}
	if v, ok := m.Load(2); !ok || v != "b" {
		t.Fatalf("Load(2) = %q, %v", v, ok)
	}

	visits := 0
	m.Range(func(int, string) bool {
		visits++
		return false
	})
	if visits != 1 {
		t.Fatalf("early stop visits = %d, want 1", visits)
	}
}

func TestSyncMapConcurrent(t *testing.T) {
	const (
		workers = 8
		per     = 500
	)

	m := NewSyncMap[int, int](NewHashMap[int, int](workers * per))
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(base int) {
			defer wg.Done()
			for i := 0; i < per; i++ {
				k := base*per + i
				m.Store(k, k)
				if v, ok := m.Load(k); !ok || v != k {
					t.Errorf("Load(%d) = %d, %v", k, v, ok)
				}
				if v, loaded := m.LoadOrStore(k, -1); !loaded || v != k {
					t.Errorf("LoadOrStore(%d) = %d, %v", k, v, loaded)
				}
			}
		}(w)
	}

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				m.Range(func(int, int) bool { return true })
			}
		}
	}()

	wg.Wait()
	close(stop)
	<-done

	if got, want := m.Size(), workers*per; got != want {
		t.Fatalf("Size() = %d, want %d", got, want)
	}
}

func TestNewSyncMapNil(t *testing.T) {
	mustPanic(t, func() {
		NewSyncMap[int, int](nil)
	})
}
