package metrics

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerExposesRegisteredMetric(t *testing.T) {
	c := NewCounter("mgame_test_counter_total", "test counter")
	c.Add(2)

	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))

	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "mgame_test_counter_total 2") {
		t.Fatalf("metrics body missing counter:\n%s", body)
	}
	if !strings.Contains(body, "mgame_build_info") {
		t.Fatalf("metrics body missing build info:\n%s", body)
	}
}

func TestInitDisabled(t *testing.T) {
	if err := Init(Options{}); err != nil {
		t.Fatalf("Init disabled: %v", err)
	}
	Close(context.Background())
}
