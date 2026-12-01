package postgres

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/HTTuong/Hotel-Room-Booking/backend/internal/booking"
)

// These are integration tests: they need a real PostgreSQL. Set
// TEST_DATABASE_URL to run them; without it they are skipped.
// WARNING: each test wipes the database's public schema.
//
//	TEST_DATABASE_URL=postgres://booking:booking@localhost:5433/booking_test?sslmode=disable go test -race ./...

func setup(t *testing.T) (*Store, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping integration test")
	}

	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("parse database url: %v", err)
	}
	cfg.MaxConns = 60 // enough for 50 truly concurrent goroutines
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	schema, err := os.ReadFile("../../migrations/001_init.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	reset := `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`
	if _, err := pool.Exec(ctx, reset); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if _, err := pool.Exec(ctx, string(schema)); err != nil {
		t.Fatalf("apply migration: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO rooms (id, number, type, capacity, price_per_night_cents) VALUES
		(1, '101', 'single', 1, 6500),
		(2, '102', 'double', 2, 9000)`); err != nil {
		t.Fatalf("insert rooms: %v", err)
	}
	return New(pool), pool
}

// warmPool opens n connections up front. Otherwise most goroutines would
// spend their time waiting for a new connection to be set up, and they would
// reach the database one by one instead of all at once.
func warmPool(t *testing.T, pool *pgxpool.Pool, n int) {
	t.Helper()
	conns := make([]*pgxpool.Conn, 0, n)
	for range n {
		c, err := pool.Acquire(context.Background())
		if err != nil {
			t.Fatalf("acquire connection: %v", err)
		}
		conns = append(conns, c)
	}
	for _, c := range conns {
		c.Release()
	}
}

func date(s string) time.Time {
	d, err := time.Parse(booking.DateLayout, s)
	if err != nil {
		panic(err)
	}
	return d
}

func stay(in, out string) booking.Stay {
	return booking.Stay{CheckIn: date(in), CheckOut: date(out)}
}

func newBooking(roomID int64, s booking.Stay) booking.NewBooking {
	return booking.NewBooking{RoomID: roomID, GuestName: "Test Guest", GuestEmail: "guest@example.com", Stay: s}
}

func TestCreateBooking_ComputesTotalPrice(t *testing.T) {
	store, _ := setup(t)

	b, err := store.CreateBooking(context.Background(), newBooking(1, stay("2027-03-10", "2027-03-13")))
	if err != nil {
		t.Fatalf("CreateBooking: %v", err)
	}
	if b.TotalCents != 3*6500 {
		t.Errorf("TotalCents = %d, want %d", b.TotalCents, 3*6500)
	}
	if b.Status != booking.StatusConfirmed {
		t.Errorf("Status = %q, want %q", b.Status, booking.StatusConfirmed)
	}
	if !b.Stay.CheckIn.Equal(date("2027-03-10")) || !b.Stay.CheckOut.Equal(date("2027-03-13")) {
		t.Errorf("Stay = %v..%v, want 2027-03-10..2027-03-13", b.Stay.CheckIn, b.Stay.CheckOut)
	}
}

func TestCreateBooking_Overlaps(t *testing.T) {
	// Existing booking for room 1: [Mar 10, Mar 12)
	tests := []struct {
		name    string
		roomID  int64
		stay    booking.Stay
		wantErr error
	}{
		{name: "same dates", roomID: 1, stay: stay("2027-03-10", "2027-03-12"), wantErr: booking.ErrRoomUnavailable},
		{name: "overlaps the start", roomID: 1, stay: stay("2027-03-08", "2027-03-11"), wantErr: booking.ErrRoomUnavailable},
		{name: "inside the existing stay", roomID: 1, stay: stay("2027-03-11", "2027-03-12"), wantErr: booking.ErrRoomUnavailable},
		{name: "check-in on previous check-out day", roomID: 1, stay: stay("2027-03-12", "2027-03-14")},
		{name: "check-out on previous check-in day", roomID: 1, stay: stay("2027-03-08", "2027-03-10")},
		{name: "same dates, different room", roomID: 2, stay: stay("2027-03-10", "2027-03-12")},
		{name: "room does not exist", roomID: 999, stay: stay("2027-03-10", "2027-03-12"), wantErr: booking.ErrRoomNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, _ := setup(t)
			ctx := context.Background()
			if _, err := store.CreateBooking(ctx, newBooking(1, stay("2027-03-10", "2027-03-12"))); err != nil {
				t.Fatalf("create existing booking: %v", err)
			}

			_, err := store.CreateBooking(ctx, newBooking(tt.roomID, tt.stay))
			if tt.wantErr == nil && err != nil {
				t.Fatalf("want success, got %v", err)
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("want %v, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestCancelBooking_FreesTheDates(t *testing.T) {
	store, _ := setup(t)
	ctx := context.Background()
	s := stay("2027-03-10", "2027-03-12")

	b, err := store.CreateBooking(ctx, newBooking(1, s))
	if err != nil {
		t.Fatalf("CreateBooking: %v", err)
	}
	if err := store.CancelBooking(ctx, b.ID); err != nil {
		t.Fatalf("CancelBooking: %v", err)
	}
	if _, err := store.CreateBooking(ctx, newBooking(1, s)); err != nil {
		t.Fatalf("rebooking cancelled dates should succeed, got %v", err)
	}
	if err := store.CancelBooking(ctx, b.ID); !errors.Is(err, booking.ErrBookingNotFound) {
		t.Fatalf("cancelling twice: want ErrBookingNotFound, got %v", err)
	}
}

func TestAvailableRooms(t *testing.T) {
	store, _ := setup(t)
	ctx := context.Background()
	if _, err := store.CreateBooking(ctx, newBooking(1, stay("2027-03-10", "2027-03-12"))); err != nil {
		t.Fatalf("CreateBooking: %v", err)
	}

	rooms, err := store.AvailableRooms(ctx, stay("2027-03-11", "2027-03-15"))
	if err != nil {
		t.Fatalf("AvailableRooms: %v", err)
	}
	if len(rooms) != 1 || rooms[0].Number != "102" {
		t.Fatalf("overlapping stay: want only room 102, got %+v", rooms)
	}

	rooms, err = store.AvailableRooms(ctx, stay("2027-03-12", "2027-03-15"))
	if err != nil {
		t.Fatalf("AvailableRooms: %v", err)
	}
	if len(rooms) != 2 {
		t.Fatalf("stay starting on check-out day: want both rooms, got %+v", rooms)
	}
}

// TestConcurrentBooking_OnlyOneWins is the headline test of the project:
// 50 goroutines try to book the same room for the same dates at the same
// moment. Exactly one must succeed; the other 49 must get ErrRoomUnavailable.
func TestConcurrentBooking_OnlyOneWins(t *testing.T) {
	store, pool := setup(t)
	const workers = 50
	warmPool(t, pool, workers)
	s := stay("2027-03-10", "2027-03-12")

	var (
		wg        sync.WaitGroup
		start     = make(chan struct{}) // closed once to release all goroutines together
		successes atomic.Int32
		conflicts atomic.Int32
		otherErrs = make(chan error, workers)
	)

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := store.CreateBooking(context.Background(), newBooking(1, s))
			switch {
			case err == nil:
				successes.Add(1)
			case errors.Is(err, booking.ErrRoomUnavailable):
				conflicts.Add(1)
			default:
				otherErrs <- err
			}
		}()
	}
	close(start)
	wg.Wait()
	close(otherErrs)

	for err := range otherErrs {
		t.Errorf("unexpected error: %v", err)
	}
	if successes.Load() != 1 || conflicts.Load() != workers-1 {
		t.Fatalf("want 1 success and %d conflicts, got %d successes and %d conflicts",
			workers-1, successes.Load(), conflicts.Load())
	}

	var rows int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM bookings WHERE room_id = 1`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("want exactly 1 booking row in the database, got %d", rows)
	}
	t.Logf("%d concurrent requests: %d succeeded, %d rejected with ErrRoomUnavailable",
		workers, successes.Load(), conflicts.Load())
}

// TestNaiveCheckThenInsert_AllowsDoubleBooking shows the bug that the
// exclusion constraint prevents. It uses a table without the constraint and
// the "obvious" approach: check whether the room is free, then insert.
// Between the check and the insert, other goroutines run the same check,
// also see the room as free, and also insert. This is a check-then-act race,
// the same class of bug as a duplicate alert being raised twice.
func TestNaiveCheckThenInsert_AllowsDoubleBooking(t *testing.T) {
	_, pool := setup(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
		CREATE TABLE naive_bookings (
			id      BIGSERIAL PRIMARY KEY,
			room_id BIGINT    NOT NULL,
			stay    DATERANGE NOT NULL
		)`); err != nil {
		t.Fatal(err)
	}

	naiveBook := func(roomID int64, in, out time.Time) (bool, error) {
		var taken bool
		err := pool.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM naive_bookings
			               WHERE room_id = $1 AND stay && daterange($2::date, $3::date, '[)'))`,
			roomID, in, out).Scan(&taken)
		if err != nil || taken {
			return false, err
		}
		// Real code does work here (validation, pricing, logging...).
		// The sleep makes the race window visible on every run.
		time.Sleep(20 * time.Millisecond)
		_, err = pool.Exec(ctx,
			`INSERT INTO naive_bookings (room_id, stay) VALUES ($1, daterange($2::date, $3::date, '[)'))`,
			roomID, in, out)
		return err == nil, err
	}

	const workers = 50
	warmPool(t, pool, workers)
	s := stay("2027-03-10", "2027-03-12")
	var (
		wg        sync.WaitGroup
		start     = make(chan struct{})
		successes atomic.Int32
	)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			ok, err := naiveBook(1, s.CheckIn, s.CheckOut)
			if err != nil {
				t.Errorf("naiveBook: %v", err)
			}
			if ok {
				successes.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if successes.Load() <= 1 {
		t.Fatalf("expected the naive approach to double-book, but only %d booking succeeded", successes.Load())
	}
	t.Logf("naive check-then-insert: %d of %d concurrent requests booked the SAME room for the SAME dates",
		successes.Load(), workers)
}
