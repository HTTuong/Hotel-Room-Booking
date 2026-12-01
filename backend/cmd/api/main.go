// Command api runs the hotel room booking HTTP API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/HTTuong/Hotel-Room-Booking/backend/internal/httpapi"
	"github.com/HTTuong/Hotel-Room-Booking/backend/internal/postgres"
	"github.com/HTTuong/Hotel-Room-Booking/backend/internal/ratelimit"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("server stopped with error", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// ctx is cancelled on Ctrl+C or when Docker sends SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return fmt.Errorf("create database pool: %w", err)
	}
	defer pool.Close()

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}

	// Rate limit for bookings, lookups and cancels, per client IP.
	limiter := ratelimit.New(envFloat("RATE_LIMIT_PER_MINUTE", 30), int(envFloat("RATE_LIMIT_BURST", 10)))
	go limiter.RunCleanup(ctx, time.Minute, 10*time.Minute) // stops when ctx is cancelled

	adminToken := os.Getenv("ADMIN_TOKEN")
	if adminToken == "" {
		log.Info("ADMIN_TOKEN not set: admin endpoints are disabled")
	}

	handler := httpapi.NewServer(postgres.New(pool), log,
		httpapi.WithAdminToken(adminToken),
		httpapi.WithRateLimit(limiter),
		httpapi.WithTrustProxy(os.Getenv("TRUST_PROXY") == "true"),
	)

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// ListenAndServe blocks, so it runs on its own goroutine. The server then
	// starts one goroutine per incoming connection.
	serverErr := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr)
		serverErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
		log.Info("shutting down, waiting for in-flight requests")
	}

	// Graceful shutdown: stop accepting new connections and give in-flight
	// requests up to 10 seconds to finish.
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

// envFloat reads a number from the environment, or returns def.
func envFloat(key string, def float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(key), 64); err == nil && v > 0 {
		return v
	}
	return def
}
