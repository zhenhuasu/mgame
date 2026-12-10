package maps

import (
	"math/rand"
	"slices"
	"testing"
)

func newIntStringTree() *TreeMap[int, string] {
	return NewTreeMap[int, string](intLess)
}

func TestNewTreeMapNilComparator(t *testing.T) {
	mustPanic(t, func() {
		NewTreeMap[int, int](nil)
	})
}

func TestTreeMapBasic(t *testing.T) {
	m := newIntStringTree()
	if !m.Empty() {
		t.Fatal("new tree should be empty")
	}
	if m.Size() != 0 {
		t.Fatalf("Size() = %d, want 0", m.Size())
	}
	if m.String() != "{}" {
		t.Fatalf("String() = %q, want {}", m.String())
	}

	m.Store(3, "c")
	m.Store(1, "a")
	m.Store(2, "b")
	m.Store(2, "bb")

	if m.Size() != 3 {
		t.Fatalf("Size() = %d, want 3", m.Size())
	}
	assertIntSlice(t, m.Keys(), []int{1, 2, 3})
	if v, ok := m.Load(2); !ok || v != "bb" {
		t.Fatalf("Load(2) = %q, %v", v, ok)
	}
	if v := m.Get(2); v != "bb" {
		t.Fatalf("Get(2) = %q", v)
	}
	if m.Get(99) != "" {
		t.Fatalf("Get(99) = %q, want empty", m.Get(99))
	}
	if _, ok := m.Load(99); ok {
		t.Fatal("Load(99) should miss")
	}
	if !m.HasKey(1) || m.HasKey(99) {
		t.Fatalf("HasKey(1) = %v, HasKey(99) = %v", m.HasKey(1), m.HasKey(99))
	}

	var keys []int
	m.Range(func(k int, _ string) bool {
		keys = append(keys, k)
		return true
	})
	assertIntSlice(t, keys, []int{1, 2, 3})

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

	if got, want := m.String(), "{1: a, 2: bb, 3: c}"; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}

	m.Delete(2)
	m.Delete(99)
	assertIntSlice(t, m.Keys(), []int{1, 3})

	m.Clear()
	if !m.Empty() {
		t.Fatal("after Clear map should be empty")
	}
}

func TestTreeMapNavigable(t *testing.T) {
	m := newIntStringTree()
	for _, kv := range []struct {
		k int
		v string
	}{
		{10, "a"},
		{20, "b"},
		{30, "c"},
		{40, "d"},
	} {
		m.Store(kv.k, kv.v)
	}

	if k, ok := m.FirstKey(); !ok || k != 10 {
		t.Fatalf("FirstKey() = %d, %v", k, ok)
	}
	if k, ok := m.LastKey(); !ok || k != 40 {
		t.Fatalf("LastKey() = %d, %v", k, ok)
	}

	floorCases := []struct {
		key    int
		wantK  int
		wantV  string
		wantOK bool
	}{
		{9, 0, "", false},
		{10, 10, "a", true},
		{25, 20, "b", true},
		{40, 40, "d", true},
		{45, 40, "d", true},
	}
	for _, tc := range floorCases {
		k, v, ok := m.Floor(tc.key)
		if k != tc.wantK || v != tc.wantV || ok != tc.wantOK {
			t.Fatalf("Floor(%d) = %d, %q, %v; want %d, %q, %v", tc.key, k, v, ok, tc.wantK, tc.wantV, tc.wantOK)
		}
	}

	ceilingCases := []struct {
		key    int
		wantK  int
		wantV  string
		wantOK bool
	}{
		{9, 10, "a", true},
		{10, 10, "a", true},
		{25, 30, "c", true},
		{40, 40, "d", true},
		{41, 0, "", false},
	}
	for _, tc := range ceilingCases {
		k, v, ok := m.Ceiling(tc.key)
		if k != tc.wantK || v != tc.wantV || ok != tc.wantOK {
			t.Fatalf("Ceiling(%d) = %d, %q, %v; want %d, %q, %v", tc.key, k, v, ok, tc.wantK, tc.wantV, tc.wantOK)
		}
	}

	rangeCases := []struct {
		from int
		want []string
	}{
		{5, []string{"a", "b", "c", "d"}},
		{10, []string{"a", "b", "c", "d"}},
		{20, []string{"b", "c", "d"}},
		{25, []string{"c", "d"}},
		{40, []string{"d"}},
		{50, nil},
	}
	for _, tc := range rangeCases {
		var got []string
		m.RangeTail(tc.from, func(v string) bool {
			got = append(got, v)
			return true
		})
		if !slices.Equal(got, tc.want) {
			t.Fatalf("RangeTail(%d) = %v, want %v", tc.from, got, tc.want)
		}
	}

	visits := 0
	m.RangeTail(10, func(string) bool {
		visits++
		return false
	})
	if visits != 1 {
		t.Fatalf("RangeTail early stop visits = %d, want 1", visits)
	}

	if got, want := m.PrettyString(), "{10: a, 20: b, 30: c, 40: d}"; got != want {
		t.Fatalf("PrettyString() = %q, want %q", got, want)
	}
}

func TestTreeMapNavigableEmpty(t *testing.T) {
	m := newIntStringTree()

	if _, ok := m.FirstKey(); ok {
		t.Fatal("FirstKey() should miss")
	}
	if _, ok := m.LastKey(); ok {
		t.Fatal("LastKey() should miss")
	}
	if _, _, ok := m.Floor(1); ok {
		t.Fatal("Floor() should miss")
	}
	if _, _, ok := m.Ceiling(1); ok {
		t.Fatal("Ceiling() should miss")
	}
	m.RangeTail(1, func(string) bool {
		t.Fatal("RangeTail() should not invoke callback")
		return false
	})
}

func TestTreeMapRank(t *testing.T) {
	m := newIntStringTree()
	for _, k := range []int{10, 20, 30, 40} {
		m.Store(k, string(rune('a'+k/10-1)))
	}

	for i, want := range []int{10, 20, 30, 40} {
		k, _, ok := m.FindNth(i)
		if !ok || k != want {
			t.Fatalf("FindNth(%d) = %d, %v; want %d", i, k, ok, want)
		}
	}
	if _, _, ok := m.FindNth(-1); ok {
		t.Fatal("FindNth(-1) should miss")
	}
	if _, _, ok := m.FindNth(4); ok {
		t.Fatal("FindNth(4) should miss")
	}

	forecastCases := []struct {
		key       int
		wantN     int
		wantExist bool
	}{
		{5, 0, false},
		{10, 0, true},
		{15, 1, false},
		{20, 1, true},
		{25, 2, false},
		{40, 3, true},
		{45, 4, false},
	}
	for _, tc := range forecastCases {
		n, exist := m.Forecast(tc.key)
		if n != tc.wantN || exist != tc.wantExist {
			t.Fatalf("Forecast(%d) = %d, %v; want %d, %v", tc.key, n, exist, tc.wantN, tc.wantExist)
		}
	}
}

func TestTreeMapDelete(t *testing.T) {
	m := newIntStringTree()
	for _, k := range []int{4, 2, 6, 1, 3, 5, 7} {
		m.Store(k, string(rune('a'+k-1)))
	}

	m.Delete(4)
	assertIntSlice(t, m.Keys(), []int{1, 2, 3, 5, 6, 7})

	m.Delete(1)
	m.Delete(6)
	m.Delete(7)
	assertIntSlice(t, m.Keys(), []int{2, 3, 5})

	m.Delete(100)
	assertIntSlice(t, m.Keys(), []int{2, 3, 5})
}

func TestTreeMapCustomComparator(t *testing.T) {
	m := NewTreeMap[int, int](reversedIntLess)
	m.Store(1, 10)
	m.Store(2, 20)
	m.Store(3, 30)

	assertIntSlice(t, m.Keys(), []int{3, 2, 1})
	if k, ok := m.FirstKey(); !ok || k != 3 {
		t.Fatalf("FirstKey() = %d, %v", k, ok)
	}
	if k, ok := m.LastKey(); !ok || k != 1 {
		t.Fatalf("LastKey() = %d, %v", k, ok)
	}
	if k, v, ok := m.FindNth(0); !ok || k != 3 || v != 30 {
		t.Fatalf("FindNth(0) = %d, %d, %v", k, v, ok)
	}
	if n, exist := m.Forecast(2); n != 1 || !exist {
		t.Fatalf("Forecast(2) = %d, %v", n, exist)
	}
}

func TestTreeMapRandomizedAgainstModel(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	m := NewTreeMap[int, int](intLess)
	model := make(map[int]int)

	for step := 0; step < 5000; step++ {
		k := rng.Intn(200)
		switch rng.Intn(4) {
		case 0, 1:
			v := rng.Intn(10000)
			m.Store(k, v)
			model[k] = v
		case 2:
			m.Delete(k)
			delete(model, k)
		case 3:
			if rng.Intn(20) == 0 {
				m.Clear()
				clear(model)
			}
		}

		if m.Size() != len(model) {
			t.Fatalf("step %d: Size() = %d, want %d", step, m.Size(), len(model))
		}

		keys := make([]int, 0, len(model))
		for key := range model {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		if got := m.Keys(); !slices.Equal(got, keys) {
			t.Fatalf("step %d: Keys() = %v, want %v", step, got, keys)
		}

		for i, key := range keys {
			gotK, gotV, ok := m.FindNth(i)
			if !ok || gotK != key || gotV != model[key] {
				t.Fatalf("step %d: FindNth(%d) = %d, %d, %v; want %d, %d", step, i, gotK, gotV, ok, key, model[key])
			}
		}
		if _, _, ok := m.FindNth(-1); ok {
			t.Fatalf("step %d: FindNth(-1) should miss", step)
		}
		if _, _, ok := m.FindNth(len(keys)); ok {
			t.Fatalf("step %d: FindNth(%d) should miss", step, len(keys))
		}

		for _, probe := range []int{-1, 0, 1, 50, 100, 199, 200} {
			gotN, gotExist := m.Forecast(probe)
			wantN := 0
			for key := range model {
				if key < probe {
					wantN++
				}
			}
			_, wantExist := model[probe]
			if gotN != wantN || gotExist != wantExist {
				t.Fatalf("step %d: Forecast(%d) = %d, %v; want %d, %v", step, probe, gotN, gotExist, wantN, wantExist)
			}
		}
	}
}
