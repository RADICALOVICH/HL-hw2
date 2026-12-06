package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gorilla/mux"

	"hw2/users/handlers"
	"hw2/users/metrics"
	"hw2/users/services"
	"hw2/users/utils"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(ctx); err != nil {
		slog.Error("service stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	limiter, err := utils.RateLimiterFromEnv()
	if err != nil {
		return err
	}
	initContext, cancelInit := context.WithTimeout(ctx, 15*time.Second)
	audit, err := services.NewAuditLog(initContext, os.Getenv("S3_ENDPOINT"), os.Getenv("S3_ACCESS_KEY"),
		os.Getenv("S3_SECRET_KEY"), os.Getenv("S3_BUCKET"))
	cancelInit()
	if err != nil {
		return err
	}

	metrics := metrics.NewHTTPMetrics()
	limit := utils.LimitRequests(limiter)
	api := mux.NewRouter()
	api.Use(metrics.Observe, limit)
	api.NotFoundHandler = metrics.Observe(limit(http.NotFoundHandler()))
	api.MethodNotAllowedHandler = metrics.Observe(limit(http.HandlerFunc(methodNotAllowed)))
	handlers.RegisterUsers(api, services.NewUsers(audit.Enqueue))

	router := http.NewServeMux()
	router.Handle("GET /metrics", metrics.Handler())
	router.Handle("/", api)
	server := &http.Server{
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	listener, err := net.Listen("tcp", ":8080")
	if err != nil {
		return fmt.Errorf("listen on :8080: %w", err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	slog.Info("users API listening", "address", ":8080", "rate_limit", limiter.Limit(), "rate_burst", limiter.Burst())

	select {
	case <-ctx.Done():
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	shutdownContext, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := server.Shutdown(shutdownContext); err != nil {
		return fmt.Errorf("drain HTTP handlers: %w", err)
	}
	auditContext, cancelAudit := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancelAudit()
	if err := audit.Close(auditContext); err != nil {
		return fmt.Errorf("drain audit queue: %w", err)
	}
	return nil
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/users" {
		w.Header().Set("Allow", "GET, POST")
	} else {
		w.Header().Set("Allow", "GET, PUT, DELETE")
	}
	http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
}
