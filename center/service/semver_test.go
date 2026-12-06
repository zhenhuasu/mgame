package service

import "testing"

func TestCompareVersion(t *testing.T) {
	tests := []struct {
		a, b string
		want int
		bad  bool
	}{
		{a: "1.2.3", b: "1.2.3", want: 0},
		{a: "v1.2.3", b: "1.2.4", want: -1},
		{a: "1.10.0", b: "1.9.9", want: 1},
		{a: "2.0", b: "2.0.0", want: 0},
		{a: "1.0.0-beta", b: "1.0.0", want: -1},
		{a: "1.0.0", b: "1.0.0-beta", want: 1},
		{a: "1..0", b: "1.0.0", bad: true},
		{a: "1.0.0", b: "x", bad: true},
	}
	for _, tt := range tests {
		got, err := CompareVersion(tt.a, tt.b)
		if tt.bad {
			if err == nil {
				t.Fatalf("CompareVersion(%q,%q) expected error", tt.a, tt.b)
			}
			continue
		}
		if err != nil {
			t.Fatalf("CompareVersion(%q,%q): %v", tt.a, tt.b, err)
		}
		if got != tt.want {
			t.Fatalf("CompareVersion(%q,%q)=%d want %d", tt.a, tt.b, got, tt.want)
		}
	}
}
