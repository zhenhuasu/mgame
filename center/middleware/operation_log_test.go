package middleware

import "testing"

func TestOperationAction(t *testing.T) {
	cases := []struct {
		method string
		route  string
		path   string
		want   string
	}{
		{"POST", "/api/v1/admin/gifts", "", "gift.create"},
		{"PUT", "/api/v1/admin/gifts/:id", "", "gift.update"},
		{"DELETE", "/api/v1/admin/hot-updates/:id", "", "hotupdate.delete"},
		{"POST", "", "/api/v1/admin/versions", "version.create"},
		{"PATCH", "/api/v1/admin/operation-logs/:id", "", "operationlog.update"},
	}
	for _, tc := range cases {
		if got := operationAction(tc.method, tc.route, tc.path); got != tc.want {
			t.Fatalf("operationAction(%q,%q,%q)=%q want %q", tc.method, tc.route, tc.path, got, tc.want)
		}
	}
}

func TestShouldRecordOperation(t *testing.T) {
	if shouldRecordOperation("GET") {
		t.Fatal("GET must not be recorded")
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		if !shouldRecordOperation(method) {
			t.Fatalf("%s must be recorded", method)
		}
	}
}
