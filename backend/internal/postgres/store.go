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
	codeUniqueViolation    = "23505"
	referenceConstraint    = "bookings_reference_key"
)

// maxReferenceAttempts is how many random references CreateBooking tries
// before giving up. A collision is already extremely unlikely.
const maxReferenceAttempts = 3

// errDuplicateReference means the random reference was already taken.
var errDuplicateReference = errors.New("duplicate booking reference")

// Store reads and writes rooms and bookings.
type Store struct {
	pool         *pgxpool.Pool
	newReference func() string // replaceable in tests
}

// New returns a Store backed by the given connection pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, newReference: booking.NewReference}
}

// Ping checks that the database is reachable.
func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// AvailableRooms returns every room that matches the filter and has no
// confirmed booking overlapping the stay.
func (s *Store) AvailableRooms(ctx context.Context, f booking.RoomFilter) ([]booking.Room, error) {
	const q = `
		SELECT r.id, r.number, r.type, r.capacity, r.price_per_night_cents, r.description, r.amenities
		FROM rooms r
		WHERE r.capacity >= $3
		  AND ($4 = '' OR r.type = $4)
		  AND NOT EXISTS (
			SELECT 1 FROM bookings b
			WHERE b.room_id = r.id
			  AND b.status = 'confirmed'
			  AND b.stay && daterange($1::date, $2::date, '[)')
		  )
		ORDER BY r.number`

	rows, err := s.pool.Query(ctx, q, f.Stay.CheckIn, f.Stay.CheckOut, f.Guests, f.Type)
	if err != nil {
		return nil, fmt.Errorf("query available rooms: %w", err)
	}
	rooms, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (booking.Room, error) {
		var r booking.Room
		err := row.Scan(&r.ID, &r.Number, &r.Type, &r.Capacity, &r.PricePerNightCents, &r.Description, &r.Amenities)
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
	for range maxReferenceAttempts {
		b, err := s.createBookingOnce(ctx, nb, s.newReference())
		if errors.Is(err, errDuplicateReference) {
			continue // astronomically rare: just draw a new reference
		}
		return b, err
	}
	return booking.Booking{}, fmt.Errorf("create booking: %w after %d attempts", errDuplicateReference, maxReferenceAttempts)
}

func (s *Store) createBookingOnce(ctx context.Context, nb booking.NewBooking, ref string) (booking.Booking, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return booking.Booking{}, fmt.Errorf("begin transaction: %w", err)
	}
	// Rollback is a no-op after a successful Commit, so deferring it is the
	// simple way to make sure every early return releases the transaction.
	defer tx.Rollback(context.WithoutCancel(ctx)) //nolint:errcheck

	var room booking.Room
	err = tx.QueryRow(ctx,
		`SELECT number, type, capacity, price_per_night_cents FROM rooms WHERE id = $1 FOR UPDATE`, nb.RoomID,
	).Scan(&room.Number, &room.Type, &room.Capacity, &room.PricePerNightCents)
	if errors.Is(err, pgx.ErrNoRows) {
		return booking.Booking{}, fmt.Errorf("room %d: %w", nb.RoomID, booking.ErrRoomNotFound)
	}
	if err != nil {
		return booking.Booking{}, fmt.Errorf("lock room %d: %w", nb.RoomID, err)
	}
	if nb.Guests > room.Capacity {
		return booking.Booking{}, fmt.Errorf("%w: room %s fits up to %d guests",
			booking.ErrCapacityExceeded, room.Number, room.Capacity)
	}

	const q = `
		INSERT INTO bookings (reference, room_id, guest_name, guest_email, guests, stay, total_cents)
		VALUES ($1, $2, $3, $4, $5, daterange($6::date, $7::date, '[)'), $8)
		RETURNING id, reference, room_id, guest_name, guest_email, guests,
		          lower(stay), upper(stay), total_cents, status, created_at`

	b := booking.Booking{RoomNumber: room.Number, RoomType: room.Type}
	err = tx.QueryRow(ctx, q,
		ref, nb.RoomID, nb.GuestName, nb.GuestEmail, nb.Guests, nb.Stay.CheckIn, nb.Stay.CheckOut,
		room.PricePerNightCents*nb.Stay.Nights(),
	).Scan(
		&b.ID, &b.Reference, &b.RoomID, &b.GuestName, &b.GuestEmail, &b.Guests,
		&b.Stay.CheckIn, &b.Stay.CheckOut, &b.TotalCents, &b.Status, &b.CreatedAt,
	)
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == codeExclusionViolation:
		return booking.Booking{}, fmt.Errorf("room %s: %w", room.Number, booking.ErrRoomUnavailable)
	case errors.As(err, &pgErr) && pgErr.Code == codeUniqueViolation && pgErr.ConstraintName == referenceConstraint:
		return booking.Booking{}, errDuplicateReference
	case err != nil:
		return booking.Booking{}, fmt.Errorf("insert booking: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return booking.Booking{}, fmt.Errorf("commit booking: %w", err)
	}
	return b, nil
}

// GetBooking returns a booking (confirmed or cancelled) by its reference.
func (s *Store) GetBooking(ctx context.Context, ref string) (booking.Booking, error) {
	const q = `
		SELECT b.id, b.reference, b.room_id, r.number, r.type, b.guest_name, b.guest_email, b.guests,
		       lower(b.stay), upper(b.stay), b.total_cents, b.status, b.created_at
		FROM bookings b JOIN rooms r ON r.id = b.room_id
		WHERE b.reference = $1`

	var b booking.Booking
	err := s.pool.QueryRow(ctx, q, ref).Scan(
		&b.ID, &b.Reference, &b.RoomID, &b.RoomNumber, &b.RoomType, &b.GuestName, &b.GuestEmail, &b.Guests,
		&b.Stay.CheckIn, &b.Stay.CheckOut, &b.TotalCents, &b.Status, &b.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return booking.Booking{}, fmt.Errorf("booking %s: %w", ref, booking.ErrBookingNotFound)
	}
	if err != nil {
		return booking.Booking{}, fmt.Errorf("get booking %s: %w", ref, err)
	}
	return b, nil
}

// CancelBooking marks a confirmed booking as cancelled. The row is kept for
// history; the exclusion constraint only covers confirmed bookings, so the
// dates become free again.
func (s *Store) CancelBooking(ctx context.Context, ref string) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE bookings SET status = 'cancelled' WHERE reference = $1 AND status = 'confirmed'`, ref)
	if err != nil {
		return fmt.Errorf("cancel booking %s: %w", ref, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("booking %s: %w", ref, booking.ErrBookingNotFound)
	}
	return nil
}

// RoomCalendar returns the confirmed stays of a room that overlap the window,
// ordered by check-in. Guest details are not included: anyone may see when a
// room is busy, but not who is staying.
func (s *Store) RoomCalendar(ctx context.Context, roomID int64, window booking.Stay) ([]booking.Stay, error) {
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rooms WHERE id = $1)`, roomID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check room %d: %w", roomID, err)
	}
	if !exists {
		return nil, fmt.Errorf("room %d: %w", roomID, booking.ErrRoomNotFound)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT lower(stay), upper(stay) FROM bookings
		WHERE room_id = $1 AND status = 'confirmed'
		  AND stay && daterange($2::date, $3::date, '[)')
		ORDER BY lower(stay)`, roomID, window.CheckIn, window.CheckOut)
	if err != nil {
		return nil, fmt.Errorf("query calendar: %w", err)
	}
	stays, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (booking.Stay, error) {
		var st booking.Stay
		err := row.Scan(&st.CheckIn, &st.CheckOut)
		return st, err
	})
	if err != nil {
		return nil, fmt.Errorf("scan calendar: %w", err)
	}
	return stays, nil
}
