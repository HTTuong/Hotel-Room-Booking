package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/HTTuong/Hotel-Room-Booking/backend/internal/booking"
)

// upcomingLimit is how many next arrivals the dashboard shows.
const upcomingLimit = 8

// Stats computes the dashboard numbers for a window of dates.
//
// It runs several queries, so they all run inside one REPEATABLE READ,
// READ ONLY transaction: every query sees the same snapshot of the data. A
// booking made between two queries can't make the totals disagree with the
// per-room breakdown.
func (s *Store) Stats(ctx context.Context, window booking.Stay, today time.Time) (booking.Stats, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return booking.Stats{}, fmt.Errorf("begin stats transaction: %w", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx)) //nolint:errcheck

	st := booking.Stats{Window: window}
	from, to := window.CheckIn, window.CheckOut

	// Per room: nights booked inside the window and the revenue from them.
	// `b.stay * w.r` is the intersection of two ranges.
	rows, err := tx.Query(ctx, `
		WITH w AS (SELECT daterange($1::date, $2::date, '[)') AS r)
		SELECT rm.id, rm.number, rm.type, rm.capacity, rm.price_per_night_cents,
		       COALESCE(SUM(upper(b.stay * w.r) - lower(b.stay * w.r)), 0)::int AS nights
		FROM rooms rm
		CROSS JOIN w
		LEFT JOIN bookings b
		       ON b.room_id = rm.id AND b.status = 'confirmed' AND b.stay && w.r
		GROUP BY rm.id
		ORDER BY rm.number`, from, to)
	if err != nil {
		return booking.Stats{}, fmt.Errorf("query room stats: %w", err)
	}
	st.PerRoom, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (booking.RoomStats, error) {
		var rs booking.RoomStats
		err := row.Scan(&rs.Room.ID, &rs.Room.Number, &rs.Room.Type, &rs.Room.Capacity,
			&rs.Room.PricePerNightCents, &rs.NightsBooked)
		rs.RevenueCents = rs.NightsBooked * rs.Room.PricePerNightCents
		return rs, err
	})
	if err != nil {
		return booking.Stats{}, fmt.Errorf("scan room stats: %w", err)
	}
	st.Rooms = len(st.PerRoom)
	st.RoomNightsTotal = st.Rooms * window.Nights()
	for _, rs := range st.PerRoom {
		st.RoomNightsBooked += rs.NightsBooked
		st.RevenueCents += rs.RevenueCents
	}

	// Rooms occupied on each night of the window.
	rows, err = tx.Query(ctx, `
		SELECT d::date, count(b.id)::int
		FROM generate_series($1::date, $2::date - 1, interval '1 day') AS d
		LEFT JOIN bookings b ON b.status = 'confirmed' AND b.stay @> d::date
		GROUP BY d
		ORDER BY d`, from, to)
	if err != nil {
		return booking.Stats{}, fmt.Errorf("query daily stats: %w", err)
	}
	st.Daily, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (booking.DayStats, error) {
		var ds booking.DayStats
		return ds, row.Scan(&ds.Date, &ds.RoomsBooked)
	})
	if err != nil {
		return booking.Stats{}, fmt.Errorf("scan daily stats: %w", err)
	}

	// Booking counts and average length of stay.
	err = tx.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE status = 'confirmed')::int,
		       count(*) FILTER (WHERE status = 'cancelled')::int,
		       COALESCE(avg(upper(stay) - lower(stay)) FILTER (WHERE status = 'confirmed'), 0)::float8
		FROM bookings
		WHERE stay && daterange($1::date, $2::date, '[)')`, from, to,
	).Scan(&st.ConfirmedBookings, &st.CancelledBookings, &st.AverageStayNights)
	if err != nil {
		return booking.Stats{}, fmt.Errorf("query booking counts: %w", err)
	}

	// Next arrivals, with guest details (this endpoint is admin-only).
	rows, err = tx.Query(ctx, `
		SELECT b.id, b.reference, b.room_id, r.number, r.type, b.guest_name, b.guest_email, b.guests,
		       lower(b.stay), upper(b.stay), b.total_cents, b.status, b.created_at
		FROM bookings b JOIN rooms r ON r.id = b.room_id
		WHERE b.status = 'confirmed' AND lower(b.stay) >= $1::date
		ORDER BY lower(b.stay), r.number
		LIMIT $2`, booking.DateOf(today), upcomingLimit)
	if err != nil {
		return booking.Stats{}, fmt.Errorf("query upcoming: %w", err)
	}
	st.UpcomingCheckIns, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (booking.Booking, error) {
		var b booking.Booking
		err := row.Scan(&b.ID, &b.Reference, &b.RoomID, &b.RoomNumber, &b.RoomType, &b.GuestName, &b.GuestEmail,
			&b.Guests, &b.Stay.CheckIn, &b.Stay.CheckOut, &b.TotalCents, &b.Status, &b.CreatedAt)
		return b, err
	})
	if err != nil {
		return booking.Stats{}, fmt.Errorf("scan upcoming: %w", err)
	}

	return st, tx.Commit(ctx)
}
