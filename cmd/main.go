package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var version = "undefined"
var env = "undefined"

type Response struct {
	Version string `json:"version"`
	Env     string `json:"env"`
}

func defaultHandler(w http.ResponseWriter, req *http.Request) {

	//{"version": "<git sha>", "env": "<APP_ENV>"}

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
}

func main() {
	var listen = flag.String("listen", "0.0.0.0:8080", "a webserver listen to address")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	mux := http.NewServeMux()

	ready := make(chan struct{})

	//loading something before serving requests
	go func() {
		time.Sleep(5 * time.Second)
		close(ready)
	}()

	mux.HandleFunc("/", defaultHandler)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"OK"}`))
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		select {
		case <-ready:

			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"status":"OK"}`))
		default:
			http.Error(w, `{"status":"NOT READY"}`, http.StatusServiceUnavailable)
		}
	})
	mux.Handle("/metrics", promhttp.Handler())

	srv := &http.Server{
		Addr:    *listen,
		Handler: mux,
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
