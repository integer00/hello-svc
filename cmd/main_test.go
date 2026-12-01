package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestReadyz(t *testing.T) {
	ready := make(chan struct{})
	mux := newMux("test", ready)

	if code := get(t, mux, "/readyz").Code; code != http.StatusServiceUnavailable {
		t.Fatalf("before ready: got %d, want 503", code)
	}
	close(ready)
	if code := get(t, mux, "/readyz").Code; code != http.StatusOK {
		t.Fatalf("after ready: got %d, want 200", code)
	}
}

func TestRootAndMetrics(t *testing.T) {
	mux := newMux("test", make(chan struct{}))

	before := testutil.ToFloat64(httpRequests.WithLabelValues("/", "get", "200"))
	rec := get(t, mux, "/some/unknown/path") // falls through to "/"
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"env":"test"`) {
		t.Fatalf("root: got %d %q", rec.Code, rec.Body.String())
	}
	if got := testutil.ToFloat64(httpRequests.WithLabelValues("/", "get", "200")) - before; got != 1 {
		t.Fatalf("http_requests_total{handler=\"/\"} increased by %v, want 1", got)
	}

	body := get(t, mux, "/metrics").Body.String()
	for _, m := range []string{"http_requests_total", "http_request_duration_seconds_bucket", "http_requests_in_flight"} {
		if !strings.Contains(body, m) {
			t.Errorf("/metrics missing %s", m)
		}
	}
}
