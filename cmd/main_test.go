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
	rec := get(t, mux, "/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"env":"test"`) {
		t.Fatalf("root: got %d %q", rec.Code, rec.Body.String())
	}
	if got := testutil.ToFloat64(httpRequests.WithLabelValues("/", "get", "200")) - before; got != 1 {
		t.Fatalf("http_requests_total{handler=\"/\"} increased by %v, want 1", got)
	}

	// "GET /{$}" matches only "/" exactly; other paths are not routed to it.
	if code := get(t, mux, "/some/unknown/path").Code; code != http.StatusNotFound {
		t.Fatalf("unknown path: got %d, want 404", code)
	}

	body := get(t, mux, "/metrics").Body.String()
	for _, m := range []string{"http_requests_total", "http_request_duration_seconds_bucket", "http_requests_in_flight"} {
		if !strings.Contains(body, m) {
			t.Errorf("/metrics missing %s", m)
		}
	}
}

func TestResourceServiceName(t *testing.T) {
	name := func(t *testing.T) string {
		t.Helper()
		res, err := newResource(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		v, _ := res.Set().Value("service.name")
		return v.AsString()
	}

	t.Run("fallback", func(t *testing.T) {
		t.Setenv("OTEL_SERVICE_NAME", "")
		if got := name(t); got != "hello-svc" {
			t.Fatalf("got %q, want hello-svc", got)
		}
	})
	t.Run("env wins", func(t *testing.T) {
		t.Setenv("OTEL_SERVICE_NAME", "from-env")
		t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "deployment.environment.name=dev")
		res, err := newResource(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if v, _ := res.Set().Value("service.name"); v.AsString() != "from-env" {
			t.Fatalf("service.name = %q, want from-env", v.AsString())
		}
		if v, _ := res.Set().Value("deployment.environment.name"); v.AsString() != "dev" {
			t.Fatalf("deployment.environment.name = %q, want dev", v.AsString())
		}
	})
}

func TestTraceRequest(t *testing.T) {
	for path, want := range map[string]bool{
		"/":            true,
		"/healthz":     false,
		"/readyz":      false,
		"/metrics":     false,
		"/favicon.ico": false,
	} {
		if got := traceRequest(httptest.NewRequest(http.MethodGet, path, nil)); got != want {
			t.Errorf("traceRequest(%s) = %v, want %v", path, got, want)
		}
	}
}
