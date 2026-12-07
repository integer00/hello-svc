package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

var version = "undefined"

type Response struct {
	Version string `json:"version"`
	Env     string `json:"env"`
}

// HTTP metrics. The "handler" label is the fixed route name (not the raw
// URL path), so cardinality stays bounded no matter what clients request.
var (
	httpRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "HTTP requests processed, by handler, method and status code.",
	}, []string{"handler", "method", "code"})

	httpDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "HTTP request latency, by handler, method and status code.",
		Buckets: []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5},
	}, []string{"handler", "method", "code"})

	httpInFlight = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "http_requests_in_flight",
		Help: "HTTP requests currently being served.",
	})

	buildInfo = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "hello_build_info",
		Help: "Always 1; labels carry the running version and environment.",
	}, []string{"version", "env"})
)

func instrument(handler string, h http.Handler) http.Handler {
	l := prometheus.Labels{"handler": handler}
	return promhttp.InstrumentHandlerInFlight(httpInFlight,
		promhttp.InstrumentHandlerDuration(httpDuration.MustCurryWith(l),
			promhttp.InstrumentHandlerCounter(httpRequests.MustCurryWith(l), h)))
}

func newMux(env string, ready <-chan struct{}) *http.ServeMux {
	mux := http.NewServeMux()

	mux.Handle("/", instrument("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)

		data := Response{
			Version: version,
			Env:     env,
		}

		if err := json.NewEncoder(w).Encode(data); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	})))
	mux.Handle("/healthz", instrument("/healthz", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"OK"}`))
	})))
	mux.Handle("/readyz", instrument("/readyz", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		select {
		case <-ready:
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"status":"OK"}`))
		default:
			http.Error(w, `{"status":"NOT READY"}`, http.StatusServiceUnavailable)
		}
	})))
	// /metrics is left uninstrumented: promhttp already exports
	// promhttp_metric_handler_requests_total for it.
	mux.Handle("/metrics", promhttp.Handler())

	return mux
}

func main() {
	var listen = flag.String("listen", "0.0.0.0:8080", "a webserver listen to address")
	flag.Parse()

	env := os.Getenv("APP_ENV")
	if env == "" {
		env = "local"
	}
	buildInfo.WithLabelValues(version, env).Set(1)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	ready := make(chan struct{})

	//loading something before serving requests
	go func() {
		time.Sleep(5 * time.Second)
		close(ready)
	}()

	wrapped := otelhttp.NewHandler(newMux(env, ready), "hello-service")

	srv := &http.Server{
		Addr:              *listen,
		Handler:           wrapped,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		fmt.Printf("Starting web server at %s\n", *listen)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("ListenAndServe error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("Shutdown signal received")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("Forced shutdown: %v", err)
	}

	log.Println("Server exited cleanly")
}
