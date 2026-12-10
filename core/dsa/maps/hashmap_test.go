package maps

import "testing"

func TestHashMapZeroValue(t *testing.T) {
	var m HashMap[int, string]

	if !m.Empty() {
		t.Fatal("zero value should be empty")
	}
	if m.Size() != 0 {
		t.Fatalf("Size() = %d, want 0", m.Size())
	}
	if _, ok := m.Load(1); ok {
		t.Fatal("Load() should miss")
	}
	if m.Get(1) != "" {
		t.Fatalf("Get() = %q, want empty", m.Get(1))
	}
	if m.HasKey(1) {
		t.Fatal("HasKey() should be false")
	}
	if len(m.Keys()) != 0 {
		t.Fatalf("Keys() = %v, want empty", m.Keys())
	}

	m.Store(2, "b")
	m.Store(1, "a")
	m.Store(3, "c")

	if m.Size() != 3 {
		t.Fatalf("Size() = %d, want 3", m.Size())
	}
	if v, ok := m.Load(2); !ok || v != "b" {
		t.Fatalf("Load(2) = %q, %v", v, ok)
	}
	if !m.HasKey(1) {
		t.Fatal("HasKey(1) should be true")
	}
	assertIntSliceUnordered(t, m.Keys(), []int{1, 2, 3})

	seen := make(map[int]string, m.Size())
	m.Range(func(k int, v string) bool {
		seen[k] = v
		return true
	})
	if len(seen) != 3 || seen[1] != "a" || seen[2] != "b" || seen[3] != "c" {
		t.Fatalf("Range() collected %v", seen)
	}

	visits := 0
	m.Range(func(int, string) bool {
		visits++
		return false
	})
	if visits != 1 {
		t.Fatalf("early stop visits = %d, want 1", visits)
	}

	dump := m.Dump()
	dump[1] = "changed"
	if m.Get(1) != "a" {
		t.Fatal("Dump() should return a copy")
	}

	if m.String() == "" {
		t.Fatal("String() should not be empty")
	}

	m.Delete(2)
	m.Delete(99)
	if m.Size() != 2 || m.HasKey(2) {
		t.Fatalf("after Delete Size() = %d, HasKey(2) = %v", m.Size(), m.HasKey(2))
	}

	m.Clear()
	if !m.Empty() {
		t.Fatal("after Clear map should be empty")
	}
}

func TestNewHashMap(t *testing.T) {
	m := NewHashMap[int, int](8)
	m.Store(1, 10)
	if v, ok := m.Load(1); !ok || v != 10 {
		t.Fatalf("Load(1) = %d, %v", v, ok)
	}

	mustPanic(t, func() {
		NewHashMap[int, int](-1)
	})
}
