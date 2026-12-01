// Package httpapi exposes the booking system as a JSON HTTP API.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/HTTuong/Hotel-Room-Booking/backend/internal/booking"
	"github.com/HTTuong/Hotel-Room-Booking/backend/internal/ratelimit"
)

// Store is what the HTTP layer needs from storage. It is declared here, where
// it is used, not next to the Postgres code. postgres.Store satisfies it
// implicitly (Go has no "implements" keyword), and tests use an in-memory fake,
// so handlers can be tested without a database.
type Store interface {
	AvailableRooms(ctx context.Context, f booking.RoomFilter) ([]booking.Room, error)
	RoomCalendar(ctx context.Context, roomID int64, window booking.Stay) ([]booking.Stay, error)
	CreateBooking(ctx context.Context, nb booking.NewBooking) (booking.Booking, error)
	GetBooking(ctx context.Context, ref string) (booking.Booking, error)
	CancelBooking(ctx context.Context, ref string) error
	Stats(ctx context.Context, window booking.Stay, today time.Time) (booking.Stats, error)
	Ping(ctx context.Context) error
}

// Server holds the dependencies of the HTTP handlers.
type Server struct {
	store          Store
	log            *slog.Logger
	now            func() time.Time
	requestTimeout time.Duration
	adminToken     string             // empty: admin endpoints are disabled
	limiter        *ratelimit.Limiter // nil: no rate limiting
	trustProxy     bool               // read the client IP from X-Real-IP (set by our nginx)
}

// Option customizes a Server.
type Option func(*Server)

// WithClock replaces time.Now, so tests can fix "today".
func WithClock(now func() time.Time) Option {
	return func(s *Server) { s.now = now }
}

// WithRequestTimeout sets how long a request may run before its context is cancelled.
func WithRequestTimeout(d time.Duration) Option {
	return func(s *Server) { s.requestTimeout = d }
}

// WithAdminToken enables the admin endpoints, protected by this bearer token.
func WithAdminToken(token string) Option {
	return func(s *Server) { s.adminToken = token }
}

// WithRateLimit limits booking, lookup and cancel requests per client IP.
func WithRateLimit(l *ratelimit.Limiter) Option {
	return func(s *Server) { s.limiter = l }
}

// WithTrustProxy makes the server take the client IP from the X-Real-IP
// header. Only enable it behind a proxy that sets the header, otherwise
// clients could pick any IP and escape the rate limit.
func WithTrustProxy(trust bool) Option {
	return func(s *Server) { s.trustProxy = trust }
}

// NewServer returns the API's http.Handler with all routes and middleware.
func NewServer(store Store, log *slog.Logger, opts ...Option) http.Handler {
	s := &Server{store: store, log: log, now: time.Now, requestTimeout: 5 * time.Second}
	for _, opt := range opts {
		opt(s)
	}

	// Go 1.22+ routing: method and path wildcards in the standard library.
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /rooms/available", s.availableRooms)
	mux.HandleFunc("GET /rooms/{id}/calendar", s.roomCalendar)
	// Writes and reference lookups are rate limited: this stops a client from
	// flooding bookings or trying references until one matches.
	mux.Handle("POST /bookings", s.rateLimited(s.createBooking))
	mux.Handle("GET /bookings/{ref}", s.rateLimited(s.getBooking))
	mux.Handle("DELETE /bookings/{ref}", s.rateLimited(s.cancelBooking))
	mux.Handle("GET /admin/stats", s.adminOnly(s.stats))

	// Outermost middleware runs first.
	return s.withRequestID(s.recoverPanic(s.logRequests(securityHeaders(s.withTimeout(mux)))))
}
