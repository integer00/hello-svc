package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	"go.opentelemetry.io/otel/trace"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

var version = "undefined"

var tracer = otel.Tracer("app")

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

// traceExemplar links a metric sample to the request's trace. otelhttp wraps
// the mux, so the server span is already in the request context here.
func traceExemplar(ctx context.Context) prometheus.Labels {
	if sc := trace.SpanContextFromContext(ctx); sc.IsSampled() {
		return prometheus.Labels{"trace_id": sc.TraceID().String()}
	}
	return nil
}

func instrument(handler string, h http.Handler) http.Handler {
	l := prometheus.Labels{"handler": handler}
	ex := promhttp.WithExemplarFromContext(traceExemplar)
	return promhttp.InstrumentHandlerInFlight(httpInFlight,
		promhttp.InstrumentHandlerDuration(httpDuration.MustCurryWith(l),
			promhttp.InstrumentHandlerCounter(httpRequests.MustCurryWith(l), h, ex), ex))
}

// newResource describes this service on every span. resource.New applies options
// in order and later ones win, so the hard-coded fallback name goes first and
// WithFromEnv (OTEL_SERVICE_NAME, OTEL_RESOURCE_ATTRIBUTES set by the chart) goes last.
func newResource(ctx context.Context) (*resource.Resource, error) {
	return resource.New(ctx,
		resource.WithAttributes(semconv.ServiceName("hello-svc")),
		resource.WithProcess(),
		resource.WithTelemetrySDK(),
		resource.WithFromEnv(),
	)
}

func initTracer(ctx context.Context) (*sdktrace.TracerProvider, error) {
	exporter, err := otlptracegrpc.New(ctx)
	// exporter, err := stdouttrace.New()
	if err != nil {
		return nil, err
	}

	res, err := newResource(ctx)
	if err != nil {
		return nil, err
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
	)

	otel.SetTracerProvider(tp)
	// Required to extract/inject trace context across HTTP headers (W3C TraceContext)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return tp, nil
}

func doSomeWork(ctx context.Context) {
	_, child := tracer.Start(ctx, "db request")
	defer child.End()
	time.Sleep(time.Duration(rand.IntN(80)) * time.Millisecond)
}

func newMux(env string, ready <-chan struct{}) *http.ServeMux {
	mux := http.NewServeMux()

	mux.Handle("GET /{$}", instrument("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)

		data := Response{
			Version: version,
			Env:     env,
		}

		doSomeWork(r.Context())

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
	mux.Handle("/metrics", promhttp.HandlerFor(prometheus.DefaultGatherer, promhttp.HandlerOpts{
		EnableOpenMetrics: true,
	}))

	return mux
}

// traceRequest decides which requests get a server span. Kubelet probes,
// Prometheus scrapes and browser favicon requests are skipped: they are frequent,
// carry no user work, and would drown real requests in Tempo.
func traceRequest(r *http.Request) bool {
	switch r.URL.Path {
	case "/healthz", "/readyz", "/metrics", "/favicon.ico":
		return false
	}
	return true
}

func main() {
	// Wrapping logic in run() ensures all defers execute before os.Exit(1)
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Application terminated with error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	var listen = flag.String("listen", "0.0.0.0:8080", "a webserver listen to address")
	flag.Parse()

	env := os.Getenv("APP_ENV")
	if env == "" {
		env = "local"
	}
	buildInfo.WithLabelValues(version, env).Set(1)

	rootCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	tp, err := initTracer(rootCtx)
	if err != nil {
		log.Fatalf("failed to initialize tracer: %v", err)
	}

	ready := make(chan struct{})

	//loading something before serving requests
	go func() {
		time.Sleep(5 * time.Second)
		close(ready)
	}()

	wrapped := otelhttp.NewHandler(newMux(env, ready), "hello-service",
		otelhttp.WithFilter(traceRequest))

	srv := &http.Server{
		Addr:              *listen,
		Handler:           wrapped,
		ReadHeaderTimeout: 5 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		fmt.Printf("Starting web server at %s\n", *listen)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	var runErr error

	select {
	case <-rootCtx.Done():
		fmt.Println("\nShutdown signal received.")
	case err := <-serverErr:
		runErr = fmt.Errorf("\nHTTP server crashed: %v\n", err)
	}

	stop() // Allow immediate force-quit on second Ctrl+C
	if runErr == nil {

		httpShutdownCtx, cancelHTTP := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelHTTP()

		if err := srv.Shutdown(httpShutdownCtx); err != nil {
			runErr = fmt.Errorf("http shutdown: %w", err)
		} else {
			fmt.Println("HTTP server drained cleanly.")
		}
	}

	tracerCtx, cancelTracer := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelTracer()

	if err := tp.Shutdown(tracerCtx); err != nil {
		runErr = errors.Join(runErr, fmt.Errorf("tracer shutdown: %w", err))
	} else {
		fmt.Println("tracer stopped.")
	}

	if runErr == nil {
		fmt.Println("exit cleanly")
	}

	return runErr
}
