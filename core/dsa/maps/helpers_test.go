package maps

import (
	"slices"
	"testing"
)

func intLess(a, b int) bool {
	return a < b
}

func reversedIntLess(a, b int) bool {
	return a > b
}

func mustPanic(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	fn()
}

func assertIntSlice(t *testing.T, got, want []int) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func assertIntSliceUnordered(t *testing.T, got, want []int) {
	t.Helper()
	got = slices.Clone(got)
	want = slices.Clone(want)
	slices.Sort(got)
	slices.Sort(want)
	assertIntSlice(t, got, want)
}
