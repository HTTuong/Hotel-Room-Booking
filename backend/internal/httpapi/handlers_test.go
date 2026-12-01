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
	rooms    []booking.Room
	bookings map[string]booking.Booking // by reference

	block   bool // CreateBooking waits until the request context is done
	doPanic bool // AvailableRooms panics, to test the recover middleware
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		rooms: []booking.Room{
			{ID: 1, Number: "101", Type: "single", Capacity: 1, PricePerNightCents: 6500},
			{ID: 2, Number: "102", Type: "double", Capacity: 2, PricePerNightCents: 9000, Amenities: []string{"Wi-Fi"}},
			{ID: 3, Number: "203", Type: "family", Capacity: 4, PricePerNightCents: 14000},
		},
		bookings: map[string]booking.Booking{},
	}
}

func (f *fakeStore) room(id int64) (booking.Room, bool) {
	for _, r := range f.rooms {
		if r.ID == id {
			return r, true
		}
	}
	return booking.Room{}, false
}

func (f *fakeStore) busy(roomID int64, s booking.Stay) bool {
	for _, b := range f.bookings {
		if b.RoomID == roomID && b.Status == booking.StatusConfirmed && b.Stay.Overlaps(s) {
			return true
		}
	}
	return false
}

func (f *fakeStore) AvailableRooms(_ context.Context, flt booking.RoomFilter) ([]booking.Room, error) {
	if f.doPanic {
		panic("boom")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []booking.Room
	for _, r := range f.rooms {
		if r.Capacity >= flt.Guests && (flt.Type == "" || r.Type == flt.Type) && !f.busy(r.ID, flt.Stay) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeStore) RoomCalendar(_ context.Context, roomID int64, window booking.Stay) ([]booking.Stay, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.room(roomID); !ok {
		return nil, booking.ErrRoomNotFound
	}
	var out []booking.Stay
	for _, b := range f.bookings {
		if b.RoomID == roomID && b.Status == booking.StatusConfirmed && b.Stay.Overlaps(window) {
			out = append(out, b.Stay)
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
	room, ok := f.room(nb.RoomID)
	if !ok {
		return booking.Booking{}, booking.ErrRoomNotFound
	}
	if nb.Guests > room.Capacity {
		return booking.Booking{}, fmt.Errorf("%w: room %s fits up to %d guests", booking.ErrCapacityExceeded, room.Number, room.Capacity)
	}
	if f.busy(nb.RoomID, nb.Stay) {
		return booking.Booking{}, booking.ErrRoomUnavailable
	}
	b := booking.Booking{
		ID: int64(len(f.bookings) + 1), Reference: booking.NewReference(),
		RoomID: room.ID, RoomNumber: room.Number, RoomType: room.Type,
		GuestName: nb.GuestName, GuestEmail: nb.GuestEmail, Guests: nb.Guests,
		Stay: nb.Stay, TotalCents: room.PricePerNightCents * nb.Stay.Nights(),
		Status: booking.StatusConfirmed, CreatedAt: time.Now(),
	}
	f.bookings[b.Reference] = b
	return b, nil
}

func (f *fakeStore) GetBooking(_ context.Context, ref string) (booking.Booking, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.bookings[ref]
	if !ok {
		return booking.Booking{}, booking.ErrBookingNotFound
	}
	return b, nil
}

func (f *fakeStore) CancelBooking(_ context.Context, ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.bookings[ref]
	if !ok || b.Status != booking.StatusConfirmed {
		return booking.ErrBookingNotFound
	}
	b.Status = booking.StatusCancelled
	f.bookings[ref] = b
	return nil
}

// Stats does a simple version of the real calculation: enough to test the
// HTTP layer (auth, defaults, JSON shape). The maths is tested against
// Postgres in the postgres package.
func (f *fakeStore) Stats(_ context.Context, window booking.Stay, _ time.Time) (booking.Stats, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := booking.Stats{Window: window, Rooms: len(f.rooms), RoomNightsTotal: len(f.rooms) * window.Nights()}
	for _, r := range f.rooms {
		rs := booking.RoomStats{Room: r}
		for _, b := range f.bookings {
			if b.RoomID == r.ID && b.Status == booking.StatusConfirmed && b.Stay.Overlaps(window) {
				rs.NightsBooked += b.Stay.Nights()
				st.ConfirmedBookings++
				st.UpcomingCheckIns = append(st.UpcomingCheckIns, b)
			}
		}
		rs.RevenueCents = rs.NightsBooked * r.PricePerNightCents
		st.RoomNightsBooked += rs.NightsBooked
		st.RevenueCents += rs.RevenueCents
		st.PerRoom = append(st.PerRoom, rs)
	}
	return st, nil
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

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %T from %q: %v", v, rec.Body.String(), err)
	}
	return v
}

// book creates a booking and returns its reference.
func book(t *testing.T, h http.Handler, body string) string {
	t.Helper()
	rec := do(t, h, http.MethodPost, "/bookings", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup booking: status %d, body %s", rec.Code, rec.Body)
	}
	return decode[bookingJSON](t, rec).Reference
}

func bookingBody(roomID int64, guests int, in, out string) string {
	return fmt.Sprintf(`{"room_id":%d,"guest_name":"An Nguyen","guest_email":"an@example.com","guests":%d,"check_in":%q,"check_out":%q}`,
		roomID, guests, in, out)
}

var validBody = bookingBody(1, 1, "2026-12-10", "2026-12-12")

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
		{
			name:       "guests defaults to 1",
			body:       `{"room_id":1,"guest_name":"An","guest_email":"an@example.com","check_in":"2026-12-10","check_out":"2026-12-12"}`,
			wantStatus: http.StatusCreated,
		},
		{name: "family of four in family room", body: bookingBody(3, 4, "2026-12-10", "2026-12-12"), wantStatus: http.StatusCreated},
		{name: "malformed JSON", body: `{"room_id":`, wantStatus: http.StatusBadRequest, wantCode: "invalid_input"},
		{name: "unknown field", body: `{"room":1}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_input"},
		{name: "two JSON objects", body: validBody + validBody, wantStatus: http.StatusBadRequest, wantCode: "invalid_input"},
		{name: "check-out before check-in", body: bookingBody(1, 1, "2026-12-12", "2026-12-10"), wantStatus: http.StatusBadRequest, wantCode: "invalid_input"},
		{name: "date in the past", body: bookingBody(1, 1, "2026-11-20", "2026-11-22"), wantStatus: http.StatusBadRequest, wantCode: "invalid_input"},
		{
			name:       "invalid email",
			body:       `{"room_id":1,"guest_name":"An","guest_email":"nope","check_in":"2026-12-10","check_out":"2026-12-12"}`,
			wantStatus: http.StatusBadRequest, wantCode: "invalid_input",
		},
		{name: "zero guests", body: bookingBody(1, 0, "2026-12-10", "2026-12-12"), wantStatus: http.StatusBadRequest, wantCode: "invalid_input"},
		{name: "more guests than the room fits", body: bookingBody(1, 2, "2026-12-10", "2026-12-12"), wantStatus: http.StatusUnprocessableEntity, wantCode: "capacity_exceeded"},
		{name: "room does not exist", body: bookingBody(99, 1, "2026-12-10", "2026-12-12"), wantStatus: http.StatusNotFound, wantCode: "room_not_found"},
		{name: "room already booked", existing: validBody, body: validBody, wantStatus: http.StatusConflict, wantCode: "room_unavailable"},
		{name: "back-to-back stay is fine", existing: validBody, body: bookingBody(1, 1, "2026-12-12", "2026-12-14"), wantStatus: http.StatusCreated},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestServer(newFakeStore())
			if tt.existing != "" {
				book(t, h, tt.existing)
			}

			rec := do(t, h, http.MethodPost, "/bookings", tt.body)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tt.wantStatus, rec.Body)
			}
			if tt.wantCode != "" {
				if got := decode[errorJSON](t, rec).Error.Code; got != tt.wantCode {
					t.Errorf("error code = %q, want %q", got, tt.wantCode)
				}
			}
		})
	}
}

func TestCreateBooking_ResponseBody(t *testing.T) {
	h := newTestServer(newFakeStore())
	rec := do(t, h, http.MethodPost, "/bookings", bookingBody(2, 2, "2026-12-10", "2026-12-13"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d", rec.Code)
	}

	got := decode[bookingJSON](t, rec)
	if _, ok := booking.NormalizeReference(got.Reference); !ok {
		t.Errorf("reference %q has the wrong format", got.Reference)
	}
	if got.CheckIn != "2026-12-10" || got.CheckOut != "2026-12-13" || got.Nights != 3 ||
		got.TotalCents != 27000 || got.Guests != 2 || got.RoomNumber != "102" || got.Status != "confirmed" {
		t.Errorf("unexpected booking: %+v", got)
	}
	if loc := rec.Header().Get("Location"); loc != "/bookings/"+got.Reference {
		t.Errorf("Location = %q", loc)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestAvailableRooms(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantStatus int
		wantRooms  []string
	}{
		{name: "all rooms free", query: "from=2026-12-20&to=2026-12-22", wantStatus: http.StatusOK, wantRooms: []string{"101", "102", "203"}},
		{name: "room 101 booked", query: "from=2026-12-11&to=2026-12-13", wantStatus: http.StatusOK, wantRooms: []string{"102", "203"}},
		{name: "check-in on check-out day", query: "from=2026-12-12&to=2026-12-13", wantStatus: http.StatusOK, wantRooms: []string{"101", "102", "203"}},
		{name: "filter by guests", query: "from=2026-12-20&to=2026-12-22&guests=3", wantStatus: http.StatusOK, wantRooms: []string{"203"}},
		{name: "filter by type", query: "from=2026-12-20&to=2026-12-22&type=double", wantStatus: http.StatusOK, wantRooms: []string{"102"}},
		{name: "nothing matches", query: "from=2026-12-20&to=2026-12-22&guests=2&type=single", wantStatus: http.StatusOK, wantRooms: []string{}},
		{name: "missing dates", query: "", wantStatus: http.StatusBadRequest},
		{name: "date in the past", query: "from=2026-11-01&to=2026-11-03", wantStatus: http.StatusBadRequest},
		{name: "bad guests", query: "from=2026-12-20&to=2026-12-22&guests=lots", wantStatus: http.StatusBadRequest},
		{name: "unknown type", query: "from=2026-12-20&to=2026-12-22&type=castle", wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestServer(newFakeStore())
			book(t, h, validBody) // room 101, Dec 10-12

			rec := do(t, h, http.MethodGet, "/rooms/available?"+tt.query, "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tt.wantStatus, rec.Body)
			}
			if tt.wantStatus != http.StatusOK {
				return
			}
			numbers := []string{}
			for _, r := range decode[[]roomJSON](t, rec) {
				numbers = append(numbers, r.Number)
				if r.Amenities == nil {
					t.Errorf("room %s: amenities must be [] not null", r.Number)
				}
			}
			if fmt.Sprint(numbers) != fmt.Sprint(tt.wantRooms) {
				t.Errorf("rooms = %v, want %v", numbers, tt.wantRooms)
			}
		})
	}
}

func TestGetBooking(t *testing.T) {
	h := newTestServer(newFakeStore())
	ref := book(t, h, validBody)

	tests := []struct {
		name       string
		ref        string
		wantStatus int
	}{
		{name: "existing booking", ref: ref, wantStatus: http.StatusOK},
		{name: "lower-case reference", ref: strings.ToLower(ref), wantStatus: http.StatusOK},
		{name: "unknown reference", ref: "ZZZZZZZZ", wantStatus: http.StatusNotFound},
		{name: "malformed reference", ref: "123", wantStatus: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, h, http.MethodGet, "/bookings/"+tt.ref, "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tt.wantStatus, rec.Body)
			}
			if rec.Code == http.StatusOK && decode[bookingJSON](t, rec).Reference != ref {
				t.Errorf("returned the wrong booking")
			}
		})
	}
}

func TestCancelBooking(t *testing.T) {
	h := newTestServer(newFakeStore())
	ref := book(t, h, validBody)

	tests := []struct {
		name       string
		ref        string
		wantStatus int
	}{
		{name: "cancel existing booking", ref: ref, wantStatus: http.StatusNoContent},
		{name: "cancel it again", ref: ref, wantStatus: http.StatusNotFound},
		{name: "unknown booking", ref: "ZZZZZZZZ", wantStatus: http.StatusNotFound},
		{name: "malformed reference", ref: "abc", wantStatus: http.StatusBadRequest},
	}
	// Subtests run in order and share the server, so "cancel it again" sees the first cancel.
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if rec := do(t, h, http.MethodDelete, "/bookings/"+tt.ref, ""); rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tt.wantStatus, rec.Body)
			}
		})
	}

	// The booking is still readable, now as cancelled...
	if got := decode[bookingJSON](t, do(t, h, http.MethodGet, "/bookings/"+ref, "")); got.Status != "cancelled" {
		t.Errorf("status after cancel = %q, want cancelled", got.Status)
	}
	// ...and the same dates can be booked again.
	book(t, h, validBody)
}

func TestRoomCalendar(t *testing.T) {
	h := newTestServer(newFakeStore())
	book(t, h, validBody) // room 101, Dec 10-12

	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantBooked int
	}{
		{name: "month with one booking", path: "/rooms/1/calendar?from=2026-12-01&to=2027-01-01", wantStatus: http.StatusOK, wantBooked: 1},
		{name: "free room", path: "/rooms/2/calendar?from=2026-12-01&to=2027-01-01", wantStatus: http.StatusOK, wantBooked: 0},
		{name: "unknown room", path: "/rooms/99/calendar?from=2026-12-01&to=2027-01-01", wantStatus: http.StatusNotFound},
		{name: "bad room id", path: "/rooms/abc/calendar?from=2026-12-01&to=2027-01-01", wantStatus: http.StatusBadRequest},
		{name: "window too wide", path: "/rooms/1/calendar?from=2026-01-01&to=2027-01-01", wantStatus: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, h, http.MethodGet, tt.path, "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tt.wantStatus, rec.Body)
			}
			if rec.Code != http.StatusOK {
				return
			}
			cal := decode[calendarJSON](t, rec)
			if len(cal.Booked) != tt.wantBooked {
				t.Fatalf("booked = %+v, want %d entries", cal.Booked, tt.wantBooked)
			}
			if tt.wantBooked == 1 && (cal.Booked[0].CheckIn != "2026-12-10" || cal.Booked[0].CheckOut != "2026-12-12") {
				t.Errorf("booked range = %+v", cal.Booked[0])
			}
			if strings.Contains(rec.Body.String(), "an@example.com") {
				t.Errorf("calendar must not expose guest details")
			}
		})
	}
}

func TestRouting(t *testing.T) {
	h := newTestServer(newFakeStore())
	tests := []struct {
		method, path string
		wantStatus   int
	}{
		{http.MethodPut, "/bookings", http.StatusMethodNotAllowed},
		{http.MethodPost, "/rooms/available", http.StatusMethodNotAllowed},
		{http.MethodGet, "/nope", http.StatusNotFound},
		{http.MethodGet, "/healthz", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			if rec := do(t, h, tt.method, tt.path, ""); rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

func TestSecurityHeaders(t *testing.T) {
	rec := do(t, newTestServer(newFakeStore()), http.MethodGet, "/healthz", "")
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
}

// TestPanicRecovery: a bug that panics inside a handler must produce a clean
// 500 response, not a dropped connection or a crashed server.
func TestPanicRecovery(t *testing.T) {
	store := newFakeStore()
	store.doPanic = true
	rec := do(t, newTestServer(store), http.MethodGet, "/rooms/available?from=2026-12-10&to=2026-12-12", "")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if body := rec.Body.String(); strings.Contains(body, "boom") {
		t.Errorf("panic value leaked to the client: %s", body)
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
