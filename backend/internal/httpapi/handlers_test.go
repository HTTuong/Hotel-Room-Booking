package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HTTuong/Hotel-Room-Booking/backend/internal/booking"
)

// fakeStore is an in-memory Store. Because handlers depend on the Store
// interface, not on Postgres, they can be tested without a database.
// The mutex matters: handlers run on many goroutines, and without it
// `go test -race` reports a data race on the bookings map.
type fakeStore struct {
	mu       sync.Mutex
	rooms    map[int64]booking.Room
	bookings map[int64]booking.Booking
	nextID   int64

	// block, if set, makes CreateBooking wait until the context is done.
	block bool
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		rooms: map[int64]booking.Room{
			1: {ID: 1, Number: "101", Type: "single", Capacity: 1, PricePerNightCents: 6500},
			2: {ID: 2, Number: "102", Type: "double", Capacity: 2, PricePerNightCents: 9000},
		},
		bookings: map[int64]booking.Booking{},
	}
}

func overlaps(a, b booking.Stay) bool {
	return a.CheckIn.Before(b.CheckOut) && b.CheckIn.Before(a.CheckOut)
}

func (f *fakeStore) AvailableRooms(_ context.Context, stay booking.Stay) ([]booking.Room, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []booking.Room
	for id := int64(1); id <= int64(len(f.rooms)); id++ {
		free := true
		for _, b := range f.bookings {
			if b.RoomID == id && b.Status == booking.StatusConfirmed && overlaps(b.Stay, stay) {
				free = false
			}
		}
		if free {
			out = append(out, f.rooms[id])
		}
	}
	return out, nil
}

func (f *fakeStore) CreateBooking(ctx context.Context, nb booking.NewBooking) (booking.Booking, error) {
	if f.block {
		<-ctx.Done()
		return booking.Booking{}, fmt.Errorf("insert booking: %w", ctx.Err())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	room, ok := f.rooms[nb.RoomID]
	if !ok {
		return booking.Booking{}, booking.ErrRoomNotFound
	}
	for _, b := range f.bookings {
		if b.RoomID == nb.RoomID && b.Status == booking.StatusConfirmed && overlaps(b.Stay, nb.Stay) {
			return booking.Booking{}, booking.ErrRoomUnavailable
		}
	}
	f.nextID++
	b := booking.Booking{
		ID: f.nextID, RoomID: nb.RoomID, GuestName: nb.GuestName, GuestEmail: nb.GuestEmail,
		Stay: nb.Stay, TotalCents: room.PricePerNightCents * nb.Stay.Nights(),
		Status: booking.StatusConfirmed, CreatedAt: time.Now(),
	}
	f.bookings[b.ID] = b
	return b, nil
}

func (f *fakeStore) CancelBooking(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.bookings[id]
	if !ok || b.Status != booking.StatusConfirmed {
		return booking.ErrBookingNotFound
	}
	b.Status = booking.StatusCancelled
	f.bookings[id] = b
	return nil
}

func (f *fakeStore) Ping(context.Context) error { return nil }

// ---- test helpers ----

var fixedNow = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func newTestServer(store Store, opts ...Option) http.Handler {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewServer(store, log, append([]Option{WithClock(func() time.Time { return fixedNow })}, opts...)...)
}

func do(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var e errorJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("response is not an error JSON: %q", rec.Body.String())
	}
	return e.Error.Code
}

const validBody = `{"room_id":1,"guest_name":"An Nguyen","guest_email":"an@example.com","check_in":"2026-12-10","check_out":"2026-12-12"}`

// ---- tests ----

func TestCreateBooking(t *testing.T) {
	tests := []struct {
		name       string
		existing   string // a booking made before the request under test
		body       string
		wantStatus int
		wantCode   string
	}{
		{name: "success", body: validBody, wantStatus: http.StatusCreated},
		{name: "malformed JSON", body: `{"room_id":`, wantStatus: http.StatusBadRequest, wantCode: "invalid_input"},
		{name: "unknown field", body: `{"room":1}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_input"},
		{
			name:       "check-out before check-in",
			body:       `{"room_id":1,"guest_name":"An","guest_email":"an@example.com","check_in":"2026-12-12","check_out":"2026-12-10"}`,
			wantStatus: http.StatusBadRequest, wantCode: "invalid_input",
		},
		{
			name:       "invalid email",
			body:       `{"room_id":1,"guest_name":"An","guest_email":"nope","check_in":"2026-12-10","check_out":"2026-12-12"}`,
			wantStatus: http.StatusBadRequest, wantCode: "invalid_input",
		},
		{
			name:       "room does not exist",
			body:       `{"room_id":99,"guest_name":"An","guest_email":"an@example.com","check_in":"2026-12-10","check_out":"2026-12-12"}`,
			wantStatus: http.StatusNotFound, wantCode: "room_not_found",
		},
		{name: "room already booked", existing: validBody, body: validBody, wantStatus: http.StatusConflict, wantCode: "room_unavailable"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestServer(newFakeStore())
			if tt.existing != "" {
				if rec := do(t, h, http.MethodPost, "/bookings", tt.existing); rec.Code != http.StatusCreated {
					t.Fatalf("setup booking: status %d", rec.Code)
				}
			}

			rec := do(t, h, http.MethodPost, "/bookings", tt.body)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tt.wantStatus, rec.Body)
			}
			if tt.wantCode != "" {
				if got := errorCode(t, rec); got != tt.wantCode {
					t.Errorf("error code = %q, want %q", got, tt.wantCode)
				}
			}
		})
	}
}

func TestCreateBooking_ResponseBody(t *testing.T) {
	h := newTestServer(newFakeStore())
	rec := do(t, h, http.MethodPost, "/bookings", validBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d", rec.Code)
	}

	var got bookingJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.CheckIn != "2026-12-10" || got.CheckOut != "2026-12-12" || got.Nights != 2 ||
		got.TotalCents != 13000 || got.Status != "confirmed" {
		t.Errorf("unexpected booking: %+v", got)
	}
	if loc := rec.Header().Get("Location"); loc != fmt.Sprintf("/bookings/%d", got.ID) {
		t.Errorf("Location = %q", loc)
	}
}

func TestAvailableRooms(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantStatus int
		wantRooms  []string
	}{
		{name: "both rooms free", query: "from=2026-12-20&to=2026-12-22", wantStatus: http.StatusOK, wantRooms: []string{"101", "102"}},
		{name: "room 101 booked", query: "from=2026-12-11&to=2026-12-13", wantStatus: http.StatusOK, wantRooms: []string{"102"}},
		{name: "check-in on check-out day", query: "from=2026-12-12&to=2026-12-13", wantStatus: http.StatusOK, wantRooms: []string{"101", "102"}},
		{name: "missing dates", query: "", wantStatus: http.StatusBadRequest},
		{name: "date in the past", query: "from=2026-11-01&to=2026-11-03", wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestServer(newFakeStore())
			do(t, h, http.MethodPost, "/bookings", validBody) // books room 101, Dec 10-12

			rec := do(t, h, http.MethodGet, "/rooms/available?"+tt.query, "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tt.wantStatus, rec.Body)
			}
			if tt.wantStatus != http.StatusOK {
				return
			}
			var rooms []roomJSON
			if err := json.Unmarshal(rec.Body.Bytes(), &rooms); err != nil {
				t.Fatal(err)
			}
			var numbers []string
			for _, r := range rooms {
				numbers = append(numbers, r.Number)
			}
			if fmt.Sprint(numbers) != fmt.Sprint(tt.wantRooms) {
				t.Errorf("rooms = %v, want %v", numbers, tt.wantRooms)
			}
		})
	}
}

func TestCancelBooking(t *testing.T) {
	h := newTestServer(newFakeStore())
	do(t, h, http.MethodPost, "/bookings", validBody) // creates booking 1

	tests := []struct {
		name       string
		path       string
		wantStatus int
	}{
		{name: "cancel existing booking", path: "/bookings/1", wantStatus: http.StatusNoContent},
		{name: "cancel it again", path: "/bookings/1", wantStatus: http.StatusNotFound},
		{name: "unknown booking", path: "/bookings/42", wantStatus: http.StatusNotFound},
		{name: "id is not a number", path: "/bookings/abc", wantStatus: http.StatusBadRequest},
	}
	// Subtests run in order and share the server, so "cancel it again" sees the first cancel.
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if rec := do(t, h, http.MethodDelete, tt.path, ""); rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tt.wantStatus, rec.Body)
			}
		})
	}

	// After cancelling, the same dates can be booked again.
	if rec := do(t, h, http.MethodPost, "/bookings", validBody); rec.Code != http.StatusCreated {
		t.Fatalf("rebooking after cancel: status = %d", rec.Code)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	h := newTestServer(newFakeStore())
	if rec := do(t, h, http.MethodPut, "/bookings", validBody); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

// TestRequestTimeout shows context cancellation: the store blocks until the
// request's context is cancelled, and the API answers 504 instead of hanging.
func TestRequestTimeout(t *testing.T) {
	store := newFakeStore()
	store.block = true
	h := newTestServer(store, WithRequestTimeout(50*time.Millisecond))

	start := time.Now()
	rec := do(t, h, http.MethodPost, "/bookings", validBody)

	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504", rec.Code)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("request took %v; the timeout did not cancel it", elapsed)
	}
}

// TestConcurrentRequests sends 50 parallel booking requests through the real
// handler stack. Run with -race: if fakeStore had no mutex, the race detector
// would report concurrent writes to its map.
func TestConcurrentRequests(t *testing.T) {
	h := newTestServer(newFakeStore())
	const workers = 50

	var wg sync.WaitGroup
	statuses := make(chan int, workers)
	start := make(chan struct{})
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			req := httptest.NewRequest(http.MethodPost, "/bookings", strings.NewReader(validBody))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			statuses <- rec.Code
		}()
	}
	close(start)
	wg.Wait()
	close(statuses)

	counts := map[int]int{}
	for s := range statuses {
		counts[s]++
	}
	if counts[http.StatusCreated] != 1 || counts[http.StatusConflict] != workers-1 {
		t.Fatalf("want 1×201 and %d×409, got %v", workers-1, counts)
	}
}
