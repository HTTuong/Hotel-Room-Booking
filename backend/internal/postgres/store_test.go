package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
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

	if _, err := pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	// Apply every migration in order, exactly as a fresh database would get them.
	files, err := filepath.Glob("../../migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("find migrations: %v (found %d)", err, len(files))
	}
	for _, f := range files {
		sql, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("apply %s: %v", f, err)
		}
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO rooms (id, number, type, capacity, price_per_night_cents, amenities) VALUES
		(1, '101', 'single', 1,  6500, '{"Wi-Fi"}'),
		(2, '102', 'double', 2,  9000, '{"Wi-Fi","Queen bed"}'),
		(3, '203', 'family', 4, 14000, '{}')`); err != nil {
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
	return booking.NewBooking{RoomID: roomID, GuestName: "Test Guest", GuestEmail: "guest@example.com", Guests: 1, Stay: s}
}

func mustBook(t *testing.T, store *Store, roomID int64, s booking.Stay) booking.Booking {
	t.Helper()
	b, err := store.CreateBooking(context.Background(), newBooking(roomID, s))
	if err != nil {
		t.Fatalf("CreateBooking(room %d): %v", roomID, err)
	}
	return b
}

// ---- basic behaviour ----

func TestCreateBooking_ReturnsFullBooking(t *testing.T) {
	store, _ := setup(t)

	nb := newBooking(2, stay("2027-03-10", "2027-03-13"))
	nb.Guests = 2
	b, err := store.CreateBooking(context.Background(), nb)
	if err != nil {
		t.Fatalf("CreateBooking: %v", err)
	}
	if b.TotalCents != 3*9000 {
		t.Errorf("TotalCents = %d, want %d", b.TotalCents, 3*9000)
	}
	if b.Status != booking.StatusConfirmed || b.Guests != 2 || b.RoomNumber != "102" || b.RoomType != "double" {
		t.Errorf("unexpected booking: %+v", b)
	}
	if _, ok := booking.NormalizeReference(b.Reference); !ok {
		t.Errorf("reference %q has the wrong format", b.Reference)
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
		{name: "wraps the existing stay", roomID: 1, stay: stay("2027-03-01", "2027-03-20"), wantErr: booking.ErrRoomUnavailable},
		{name: "check-in on previous check-out day", roomID: 1, stay: stay("2027-03-12", "2027-03-14")},
		{name: "check-out on previous check-in day", roomID: 1, stay: stay("2027-03-08", "2027-03-10")},
		{name: "same dates, different room", roomID: 2, stay: stay("2027-03-10", "2027-03-12")},
		{name: "room does not exist", roomID: 999, stay: stay("2027-03-10", "2027-03-12"), wantErr: booking.ErrRoomNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, _ := setup(t)
			mustBook(t, store, 1, stay("2027-03-10", "2027-03-12"))

			_, err := store.CreateBooking(context.Background(), newBooking(tt.roomID, tt.stay))
			if tt.wantErr == nil && err != nil {
				t.Fatalf("want success, got %v", err)
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("want %v, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestCreateBooking_CapacityExceeded(t *testing.T) {
	store, pool := setup(t)
	nb := newBooking(2, stay("2027-03-10", "2027-03-12")) // room 102 fits 2
	nb.Guests = 3

	_, err := store.CreateBooking(context.Background(), nb)
	if !errors.Is(err, booking.ErrCapacityExceeded) {
		t.Fatalf("want ErrCapacityExceeded, got %v", err)
	}
	var n int
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM bookings`).Scan(&n)
	if n != 0 {
		t.Fatalf("a rejected booking left %d rows behind", n)
	}
}

// TestExclusionConstraint_RejectsRawSQL proves the guarantee lives in the
// database itself: even an INSERT that bypasses the Go code entirely (a
// script, another service, a manual fix) cannot create a double booking.
func TestExclusionConstraint_RejectsRawSQL(t *testing.T) {
	_, pool := setup(t)
	ctx := context.Background()
	insert := `INSERT INTO bookings (reference, room_id, guest_name, guest_email, stay, total_cents)
	           VALUES ($1, 1, 'x', 'x@example.com', daterange('2027-03-10', '2027-03-12', '[)'), 0)`

	if _, err := pool.Exec(ctx, insert, "AAAAAAAA"); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	_, err := pool.Exec(ctx, insert, "BBBBBBBB")
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != codeExclusionViolation || pgErr.ConstraintName != "no_double_booking" {
		t.Fatalf("want exclusion violation on no_double_booking, got %v", err)
	}
}

// ---- booking references ----

// sequence returns a reference generator that yields refs in order.
func sequence(refs ...string) func() string {
	var mu sync.Mutex
	i := 0
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		r := refs[min(i, len(refs)-1)]
		i++
		return r
	}
}

func TestCreateBooking_RetriesOnDuplicateReference(t *testing.T) {
	store, _ := setup(t)
	// The second booking first draws a reference that is already taken.
	store.newReference = sequence("AAAAAAAA", "AAAAAAAA", "BBBBBBBB")

	first := mustBook(t, store, 1, stay("2027-03-10", "2027-03-12"))
	second := mustBook(t, store, 2, stay("2027-03-10", "2027-03-12"))

	if first.Reference != "AAAAAAAA" || second.Reference != "BBBBBBBB" {
		t.Fatalf("references = %q, %q; want AAAAAAAA, BBBBBBBB", first.Reference, second.Reference)
	}
}

func TestCreateBooking_GivesUpAfterRepeatedCollisions(t *testing.T) {
	store, _ := setup(t)
	store.newReference = sequence("AAAAAAAA") // always the same

	mustBook(t, store, 1, stay("2027-03-10", "2027-03-12"))
	_, err := store.CreateBooking(context.Background(), newBooking(2, stay("2027-03-10", "2027-03-12")))
	if !errors.Is(err, errDuplicateReference) {
		t.Fatalf("want errDuplicateReference, got %v", err)
	}
}

func TestGetBooking(t *testing.T) {
	store, _ := setup(t)
	ctx := context.Background()
	created := mustBook(t, store, 3, stay("2027-03-10", "2027-03-12"))

	got, err := store.GetBooking(ctx, created.Reference)
	if err != nil {
		t.Fatalf("GetBooking: %v", err)
	}
	if got.ID != created.ID || got.RoomNumber != "203" || got.RoomType != "family" || got.TotalCents != created.TotalCents {
		t.Errorf("got %+v, want %+v", got, created)
	}

	if _, err := store.GetBooking(ctx, "ZZZZZZZZ"); !errors.Is(err, booking.ErrBookingNotFound) {
		t.Errorf("unknown reference: want ErrBookingNotFound, got %v", err)
	}
}

func TestCancelBooking_FreesTheDates(t *testing.T) {
	store, _ := setup(t)
	ctx := context.Background()
	s := stay("2027-03-10", "2027-03-12")

	b := mustBook(t, store, 1, s)
	if err := store.CancelBooking(ctx, b.Reference); err != nil {
		t.Fatalf("CancelBooking: %v", err)
	}
	if got, _ := store.GetBooking(ctx, b.Reference); got.Status != booking.StatusCancelled {
		t.Errorf("status after cancel = %q, want cancelled (row kept as history)", got.Status)
	}
	mustBook(t, store, 1, s) // the dates are free again
	if err := store.CancelBooking(ctx, b.Reference); !errors.Is(err, booking.ErrBookingNotFound) {
		t.Fatalf("cancelling twice: want ErrBookingNotFound, got %v", err)
	}
}

// ---- search and calendar ----

func TestAvailableRooms(t *testing.T) {
	store, _ := setup(t)
	mustBook(t, store, 1, stay("2027-03-10", "2027-03-12"))

	tests := []struct {
		name   string
		filter booking.RoomFilter
		want   []string
	}{
		{name: "overlapping stay hides room 101", filter: booking.RoomFilter{Stay: stay("2027-03-11", "2027-03-15"), Guests: 1}, want: []string{"102", "203"}},
		{name: "stay starting on check-out day", filter: booking.RoomFilter{Stay: stay("2027-03-12", "2027-03-15"), Guests: 1}, want: []string{"101", "102", "203"}},
		{name: "at least 2 guests", filter: booking.RoomFilter{Stay: stay("2027-04-01", "2027-04-02"), Guests: 2}, want: []string{"102", "203"}},
		{name: "only family rooms", filter: booking.RoomFilter{Stay: stay("2027-04-01", "2027-04-02"), Guests: 1, Type: "family"}, want: []string{"203"}},
		{name: "nothing fits", filter: booking.RoomFilter{Stay: stay("2027-04-01", "2027-04-02"), Guests: 5}, want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rooms, err := store.AvailableRooms(context.Background(), tt.filter)
			if err != nil {
				t.Fatalf("AvailableRooms: %v", err)
			}
			got := []string{}
			for _, r := range rooms {
				got = append(got, r.Number)
			}
			if fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Errorf("rooms = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAvailableRooms_ReturnsAmenities(t *testing.T) {
	store, _ := setup(t)
	rooms, err := store.AvailableRooms(context.Background(),
		booking.RoomFilter{Stay: stay("2027-04-01", "2027-04-02"), Guests: 2, Type: "double"})
	if err != nil || len(rooms) != 1 {
		t.Fatalf("AvailableRooms: %v, %d rooms", err, len(rooms))
	}
	if fmt.Sprint(rooms[0].Amenities) != "[Wi-Fi Queen bed]" {
		t.Errorf("amenities = %v", rooms[0].Amenities)
	}
}

func TestRoomCalendar(t *testing.T) {
	store, _ := setup(t)
	ctx := context.Background()
	mustBook(t, store, 1, stay("2027-03-20", "2027-03-22"))
	mustBook(t, store, 1, stay("2027-03-05", "2027-03-08"))
	mustBook(t, store, 1, stay("2027-02-27", "2027-03-02")) // starts before the window
	mustBook(t, store, 1, stay("2027-05-01", "2027-05-03")) // outside the window
	cancelled := mustBook(t, store, 1, stay("2027-03-12", "2027-03-14"))
	if err := store.CancelBooking(ctx, cancelled.Reference); err != nil {
		t.Fatal(err)
	}

	stays, err := store.RoomCalendar(ctx, 1, stay("2027-03-01", "2027-04-01"))
	if err != nil {
		t.Fatalf("RoomCalendar: %v", err)
	}
	var got []string
	for _, s := range stays {
		got = append(got, s.CheckIn.Format("01-02")+".."+s.CheckOut.Format("01-02"))
	}
	want := "[02-27..03-02 03-05..03-08 03-20..03-22]" // ordered, cancelled and out-of-window left out
	if fmt.Sprint(got) != want {
		t.Errorf("calendar = %v, want %s", got, want)
	}

	if _, err := store.RoomCalendar(ctx, 999, stay("2027-03-01", "2027-04-01")); !errors.Is(err, booking.ErrRoomNotFound) {
		t.Errorf("unknown room: want ErrRoomNotFound, got %v", err)
	}
}

// ---- concurrency ----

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

// TestConcurrentBooking_EachRoomHasOneWinner: 45 goroutines, 15 per room, all
// for the same dates. The row lock is per room, so each of the 3 rooms gets
// exactly one booking. This checks the lock does not serialise the whole
// hotel and that no room is wrongly blocked by another room's booking.
func TestConcurrentBooking_EachRoomHasOneWinner(t *testing.T) {
	store, pool := setup(t)
	const perRoom, rooms = 15, 3
	warmPool(t, pool, perRoom*rooms)
	s := stay("2027-03-10", "2027-03-12")

	var (
		wg    sync.WaitGroup
		start = make(chan struct{})
		wins  [rooms + 1]atomic.Int32 // index = room id
	)
	for i := range perRoom * rooms {
		roomID := int64(i%rooms + 1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := store.CreateBooking(context.Background(), newBooking(roomID, s))
			switch {
			case err == nil:
				wins[roomID].Add(1)
			case !errors.Is(err, booking.ErrRoomUnavailable):
				t.Errorf("room %d: unexpected error: %v", roomID, err)
			}
		}()
	}
	close(start)
	wg.Wait()

	for id := 1; id <= rooms; id++ {
		if n := wins[id].Load(); n != 1 {
			t.Errorf("room %d: %d successful bookings, want exactly 1", id, n)
		}
	}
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
