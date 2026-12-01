// Package postgres implements the booking store on PostgreSQL using pgx.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/HTTuong/Hotel-Room-Booking/backend/internal/booking"
)

// Postgres error codes we translate into domain errors.
// See https://www.postgresql.org/docs/current/errcodes-appendix.html
const (
	codeExclusionViolation = "23P01" // our no_double_booking constraint fired
)

// Store reads and writes rooms and bookings.
type Store struct {
	pool *pgxpool.Pool
}

// New returns a Store backed by the given connection pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Ping checks that the database is reachable.
func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// AvailableRooms returns every room with no confirmed booking overlapping the stay.
func (s *Store) AvailableRooms(ctx context.Context, stay booking.Stay) ([]booking.Room, error) {
	const q = `
		SELECT r.id, r.number, r.type, r.capacity, r.price_per_night_cents
		FROM rooms r
		WHERE NOT EXISTS (
			SELECT 1 FROM bookings b
			WHERE b.room_id = r.id
			  AND b.status = 'confirmed'
			  AND b.stay && daterange($1::date, $2::date, '[)')
		)
		ORDER BY r.number`

	rows, err := s.pool.Query(ctx, q, stay.CheckIn, stay.CheckOut)
	if err != nil {
		return nil, fmt.Errorf("query available rooms: %w", err)
	}
	rooms, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (booking.Room, error) {
		var r booking.Room
		err := row.Scan(&r.ID, &r.Number, &r.Type, &r.Capacity, &r.PricePerNightCents)
		return r, err
	})
	if err != nil {
		return nil, fmt.Errorf("scan available rooms: %w", err)
	}
	return rooms, nil
}

// CreateBooking inserts a confirmed booking.
//
// Two layers work together here:
//
//  1. The guarantee: the no_double_booking exclusion constraint. Whatever
//     happens in Go, Postgres will never store two overlapping confirmed
//     bookings for one room. If we lose the race we get error 23P01.
//
//  2. Orderly waiting: SELECT ... FOR UPDATE locks the room's row, so
//     concurrent bookings for the SAME room queue up one after another
//     (bookings for other rooms are not blocked). Without this lock, many
//     concurrent inserts that hit the exclusion constraint wait on each other
//     and Postgres has to break the cycles with "deadlock detected" (40P01),
//     about one second each. TestConcurrentBooking_OnlyOneWins found this.
//
// Note there is still no "is the room free?" SELECT before the INSERT: the
// constraint does that check atomically. See
// TestNaiveCheckThenInsert_AllowsDoubleBooking for why a manual check fails.
func (s *Store) CreateBooking(ctx context.Context, nb booking.NewBooking) (booking.Booking, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return booking.Booking{}, fmt.Errorf("begin transaction: %w", err)
	}
	// Rollback is a no-op after a successful Commit, so deferring it is the
	// simple way to make sure every early return releases the transaction.
	defer tx.Rollback(context.WithoutCancel(ctx)) //nolint:errcheck

	var pricePerNight int
	err = tx.QueryRow(ctx,
		`SELECT price_per_night_cents FROM rooms WHERE id = $1 FOR UPDATE`, nb.RoomID,
	).Scan(&pricePerNight)
	if errors.Is(err, pgx.ErrNoRows) {
		return booking.Booking{}, fmt.Errorf("room %d: %w", nb.RoomID, booking.ErrRoomNotFound)
	}
	if err != nil {
		return booking.Booking{}, fmt.Errorf("lock room %d: %w", nb.RoomID, err)
	}

	const q = `
		INSERT INTO bookings (room_id, guest_name, guest_email, stay, total_cents)
		VALUES ($1, $2, $3, daterange($4::date, $5::date, '[)'), $6)
		RETURNING id, room_id, guest_name, guest_email,
		          lower(stay), upper(stay), total_cents, status, created_at`

	var b booking.Booking
	err = tx.QueryRow(ctx, q,
		nb.RoomID, nb.GuestName, nb.GuestEmail, nb.Stay.CheckIn, nb.Stay.CheckOut,
		pricePerNight*nb.Stay.Nights(),
	).Scan(
		&b.ID, &b.RoomID, &b.GuestName, &b.GuestEmail,
		&b.Stay.CheckIn, &b.Stay.CheckOut, &b.TotalCents, &b.Status, &b.CreatedAt,
	)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == codeExclusionViolation {
		return booking.Booking{}, fmt.Errorf("room %d: %w", nb.RoomID, booking.ErrRoomUnavailable)
	}
	if err != nil {
		return booking.Booking{}, fmt.Errorf("insert booking: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return booking.Booking{}, fmt.Errorf("commit booking: %w", err)
	}
	return b, nil
}

// CancelBooking marks a confirmed booking as cancelled. The row is kept for
// history; the exclusion constraint only covers confirmed bookings, so the
// dates become free again.
func (s *Store) CancelBooking(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE bookings SET status = 'cancelled' WHERE id = $1 AND status = 'confirmed'`, id)
	if err != nil {
		return fmt.Errorf("cancel booking %d: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("booking %d: %w", id, booking.ErrBookingNotFound)
	}
	return nil
}
