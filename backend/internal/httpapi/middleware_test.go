package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HTTuong/Hotel-Room-Booking/backend/internal/ratelimit"
)

func doFrom(t *testing.T, h http.Handler, method, path, body, ip string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = ip + ":51234"
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// ---- admin stats ----

func TestAdminStats_Auth(t *testing.T) {
	tests := []struct {
		name       string
		configured string // server's admin token
		header     string // Authorization header sent
		wantStatus int
	}{
		{name: "correct token", configured: "s3cret", header: "Bearer s3cret", wantStatus: http.StatusOK},
		{name: "no header", configured: "s3cret", header: "", wantStatus: http.StatusUnauthorized},
		{name: "wrong token", configured: "s3cret", header: "Bearer guess", wantStatus: http.StatusUnauthorized},
		{name: "token as a prefix", configured: "s3cret", header: "Bearer s3cretX", wantStatus: http.StatusUnauthorized},
		{name: "wrong scheme", configured: "s3cret", header: "Basic s3cret", wantStatus: http.StatusUnauthorized},
		{name: "admin disabled", configured: "", header: "Bearer ", wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestServer(newFakeStore(), WithAdminToken(tt.configured))
			rec := doFrom(t, h, http.MethodGet, "/admin/stats", "", "10.0.0.1",
				map[string]string{"Authorization": tt.header})
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tt.wantStatus, rec.Body)
			}
			if rec.Code == http.StatusUnauthorized && rec.Header().Get("WWW-Authenticate") == "" {
				t.Errorf("401 without a WWW-Authenticate header")
			}
		})
	}
}

func TestAdminStats_Body(t *testing.T) {
	h := newTestServer(newFakeStore(), WithAdminToken("s3cret"))
	book(t, h, bookingBody(2, 2, "2026-12-10", "2026-12-13")) // room 102, 3 nights × $90
	auth := map[string]string{"Authorization": "Bearer s3cret"}

	// Default window: the next 30 days from "today" (Dec 1).
	rec := doFrom(t, h, http.MethodGet, "/admin/stats", "", "10.0.0.1", auth)
	st := decode[statsJSON](t, rec)
	if st.From != "2026-12-01" || st.To != "2026-12-31" {
		t.Errorf("default window = %s..%s, want 2026-12-01..2026-12-31", st.From, st.To)
	}
	if st.Rooms != 3 || st.RoomNightsTotal != 90 || st.RoomNightsBooked != 3 || st.RevenueCents != 27000 {
		t.Errorf("unexpected totals: %+v", st)
	}
	if st.Occupancy < 0.033 || st.Occupancy > 0.034 { // 3 / 90
		t.Errorf("occupancy = %v, want 3/90", st.Occupancy)
	}
	if len(st.PerRoom) != 3 || st.PerRoom[1].Number != "102" || st.PerRoom[1].NightsBooked != 3 {
		t.Errorf("per room = %+v", st.PerRoom)
	}
	if len(st.Upcoming) != 1 || st.Upcoming[0].GuestName != "An Nguyen" {
		t.Errorf("upcoming = %+v", st.Upcoming)
	}

	// An explicit window, and a bad one.
	if rec := doFrom(t, h, http.MethodGet, "/admin/stats?from=2026-12-01&to=2026-12-08", "", "10.0.0.1", auth); rec.Code != http.StatusOK {
		t.Errorf("explicit window: status %d", rec.Code)
	}
	if rec := doFrom(t, h, http.MethodGet, "/admin/stats?from=2026-12-08&to=2026-12-01", "", "10.0.0.1", auth); rec.Code != http.StatusBadRequest {
		t.Errorf("reversed window: status %d, want 400", rec.Code)
	}
}

// ---- rate limiting ----

func TestRateLimit(t *testing.T) {
	h := newTestServer(newFakeStore(), WithRateLimit(ratelimit.New(60, 3)))

	// Three lookups from one IP pass (404: the reference does not exist), the fourth is refused.
	for i := range 3 {
		if rec := doFrom(t, h, http.MethodGet, "/bookings/ZZZZZZZZ", "", "10.0.0.1", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("request %d: status %d, want 404", i+1, rec.Code)
		}
	}
	rec := doFrom(t, h, http.MethodGet, "/bookings/ZZZZZZZZ", "", "10.0.0.1", nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("4th request: status %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") != "1" {
		t.Errorf("Retry-After = %q, want 1", rec.Header().Get("Retry-After"))
	}
	if code := decode[errorJSON](t, rec).Error.Code; code != "rate_limited" {
		t.Errorf("error code = %q", code)
	}

	// Another client is not affected, and neither are room searches.
	if rec := doFrom(t, h, http.MethodGet, "/bookings/ZZZZZZZZ", "", "10.0.0.2", nil); rec.Code != http.StatusNotFound {
		t.Errorf("other IP: status %d, want 404", rec.Code)
	}
	if rec := doFrom(t, h, http.MethodGet, "/rooms/available?from=2026-12-10&to=2026-12-12", "", "10.0.0.1", nil); rec.Code != http.StatusOK {
		t.Errorf("room search: status %d, want 200 (not rate limited)", rec.Code)
	}
}

func TestRateLimit_ProxyHeader(t *testing.T) {
	tests := []struct {
		name       string
		trustProxy bool
		wantStatus int // status of a request from a "new" X-Real-IP after the proxy IP used its allowance
	}{
		// Behind our nginx every request comes from the proxy's IP, so the real
		// client must come from X-Real-IP...
		{name: "trusted proxy header", trustProxy: true, wantStatus: http.StatusNotFound},
		// ...but if the header is not trusted, a client can't escape the limit by faking it.
		{name: "untrusted header is ignored", trustProxy: false, wantStatus: http.StatusTooManyRequests},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestServer(newFakeStore(), WithRateLimit(ratelimit.New(60, 1)), WithTrustProxy(tt.trustProxy))
			doFrom(t, h, http.MethodGet, "/bookings/ZZZZZZZZ", "", "172.18.0.5", map[string]string{"X-Real-IP": "203.0.113.1"})
			rec := doFrom(t, h, http.MethodGet, "/bookings/ZZZZZZZZ", "", "172.18.0.5", map[string]string{"X-Real-IP": "203.0.113.2"})
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

// ---- request IDs ----

func TestRequestID(t *testing.T) {
	h := newTestServer(newFakeStore())
	tests := []struct {
		name     string
		incoming string
		keep     bool
	}{
		{name: "generated when missing", incoming: "", keep: false},
		{name: "kept when valid", incoming: "abc-123_DEF.9", keep: true},
		{name: "replaced when unsafe", incoming: "bad id\nwith newline", keep: false},
		{name: "replaced when too long", incoming: strings.Repeat("a", 65), keep: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := doFrom(t, h, http.MethodGet, "/healthz", "", "10.0.0.1", map[string]string{"X-Request-ID": tt.incoming})
			got := rec.Header().Get("X-Request-ID")
			if tt.keep && got != tt.incoming {
				t.Fatalf("X-Request-ID = %q, want %q", got, tt.incoming)
			}
			if !tt.keep && (got == tt.incoming || len(got) != 16) {
				t.Fatalf("X-Request-ID = %q, want a new 16-char id", got)
			}
		})
	}
}
