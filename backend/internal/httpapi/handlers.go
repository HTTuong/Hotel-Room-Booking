package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/HTTuong/Hotel-Room-Booking/backend/internal/booking"
)

// ---- JSON shapes ----

type roomJSON struct {
	ID                 int64    `json:"id"`
	Number             string   `json:"number"`
	Type               string   `json:"type"`
	Capacity           int      `json:"capacity"`
	PricePerNightCents int      `json:"price_per_night_cents"`
	Description        string   `json:"description"`
	Amenities          []string `json:"amenities"`
}

type bookingJSON struct {
	Reference  string    `json:"reference"`
	RoomID     int64     `json:"room_id"`
	RoomNumber string    `json:"room_number"`
	RoomType   string    `json:"room_type"`
	GuestName  string    `json:"guest_name"`
	GuestEmail string    `json:"guest_email"`
	Guests     int       `json:"guests"`
	CheckIn    string    `json:"check_in"`
	CheckOut   string    `json:"check_out"`
	Nights     int       `json:"nights"`
	TotalCents int       `json:"total_cents"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"created_at"`
}

type rangeJSON struct {
	CheckIn  string `json:"check_in"`
	CheckOut string `json:"check_out"`
}

type calendarJSON struct {
	RoomID int64       `json:"room_id"`
	From   string      `json:"from"`
	To     string      `json:"to"`
	Booked []rangeJSON `json:"booked"`
}

type createBookingRequest struct {
	RoomID     int64  `json:"room_id"`
	GuestName  string `json:"guest_name"`
	GuestEmail string `json:"guest_email"`
	Guests     *int   `json:"guests"` // optional, defaults to 1
	CheckIn    string `json:"check_in"`
	CheckOut   string `json:"check_out"`
}

type errorJSON struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ---- handlers ----

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		s.log.Error("health check failed", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "database unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) availableRooms(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter, err := booking.ParseRoomFilter(q.Get("from"), q.Get("to"), q.Get("guests"), q.Get("type"), s.now())
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	rooms, err := s.store.AvailableRooms(r.Context(), filter)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	out := make([]roomJSON, 0, len(rooms)) // non-nil, so JSON is [] not null
	for _, rm := range rooms {
		out = append(out, toRoomJSON(rm))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) roomCalendar(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.writeError(w, r, fmt.Errorf("%w: room id must be a positive number", booking.ErrInvalidInput))
		return
	}
	window, err := booking.ParseCalendarRange(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	stays, err := s.store.RoomCalendar(r.Context(), id, window)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	out := calendarJSON{
		RoomID: id,
		From:   window.CheckIn.Format(booking.DateLayout),
		To:     window.CheckOut.Format(booking.DateLayout),
		Booked: make([]rangeJSON, 0, len(stays)),
	}
	for _, st := range stays {
		out.Booked = append(out.Booked, rangeJSON{
			CheckIn:  st.CheckIn.Format(booking.DateLayout),
			CheckOut: st.CheckOut.Format(booking.DateLayout),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createBooking(w http.ResponseWriter, r *http.Request) {
	var req createBookingRequest
	if err := decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, err)
		return
	}

	stay, err := booking.ParseStay(req.CheckIn, req.CheckOut, s.now())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	guests := 1
	if req.Guests != nil {
		guests = *req.Guests
	}
	nb := booking.NewBooking{
		RoomID: req.RoomID, GuestName: req.GuestName, GuestEmail: req.GuestEmail, Guests: guests, Stay: stay,
	}
	if err := nb.Validate(); err != nil {
		s.writeError(w, r, err)
		return
	}

	b, err := s.store.CreateBooking(r.Context(), nb)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	w.Header().Set("Location", "/bookings/"+b.Reference)
	writeJSON(w, http.StatusCreated, toBookingJSON(b))
}

func (s *Server) getBooking(w http.ResponseWriter, r *http.Request) {
	ref, ok := booking.NormalizeReference(r.PathValue("ref"))
	if !ok {
		s.writeError(w, r, errBadReference)
		return
	}
	b, err := s.store.GetBooking(r.Context(), ref)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toBookingJSON(b))
}

func (s *Server) cancelBooking(w http.ResponseWriter, r *http.Request) {
	ref, ok := booking.NormalizeReference(r.PathValue("ref"))
	if !ok {
		s.writeError(w, r, errBadReference)
		return
	}
	if err := s.store.CancelBooking(r.Context(), ref); err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var errBadReference = fmt.Errorf("%w: a booking reference has %d letters and digits, like K7MPQ2XA",
	booking.ErrInvalidInput, booking.ReferenceLength)

// ---- helpers ----

func toRoomJSON(r booking.Room) roomJSON {
	amenities := r.Amenities
	if amenities == nil {
		amenities = []string{}
	}
	return roomJSON{
		ID: r.ID, Number: r.Number, Type: r.Type, Capacity: r.Capacity,
		PricePerNightCents: r.PricePerNightCents, Description: r.Description, Amenities: amenities,
	}
}

func toBookingJSON(b booking.Booking) bookingJSON {
	return bookingJSON{
		Reference:  b.Reference,
		RoomID:     b.RoomID,
		RoomNumber: b.RoomNumber,
		RoomType:   b.RoomType,
		GuestName:  b.GuestName,
		GuestEmail: b.GuestEmail,
		Guests:     b.Guests,
		CheckIn:    b.Stay.CheckIn.Format(booking.DateLayout),
		CheckOut:   b.Stay.CheckOut.Format(booking.DateLayout),
		Nights:     b.Stay.Nights(),
		TotalCents: b.TotalCents,
		Status:     b.Status,
		CreatedAt:  b.CreatedAt,
	}
}

const maxBodyBytes = 1 << 20 // 1 MiB

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: request body is not valid JSON: %v", booking.ErrInvalidInput, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: request body must contain a single JSON object", booking.ErrInvalidInput)
	}
	return nil
}

// writeError maps a domain error to an HTTP status. This is the one place
// where errors.Is turns Go errors into API responses.
func (s *Server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var (
		status int
		code   string
		msg    = err.Error()
	)
	switch {
	case errors.Is(err, booking.ErrInvalidInput):
		status, code = http.StatusBadRequest, "invalid_input"
	case errors.Is(err, booking.ErrRoomNotFound):
		status, code = http.StatusNotFound, "room_not_found"
	case errors.Is(err, booking.ErrBookingNotFound):
		status, code = http.StatusNotFound, "booking_not_found"
	case errors.Is(err, booking.ErrCapacityExceeded):
		status, code = http.StatusUnprocessableEntity, "capacity_exceeded"
	case errors.Is(err, booking.ErrRoomUnavailable):
		status, code = http.StatusConflict, "room_unavailable"
		msg = "This room was just booked by someone else for these dates."
	case errors.Is(err, context.DeadlineExceeded):
		s.log.Warn("request timed out", "method", r.Method, "path", r.URL.Path, "request_id", requestIDFrom(r.Context()))
		status, code, msg = http.StatusGatewayTimeout, "timeout", "The request took too long. Please try again."
	default:
		// Never leak internal details (SQL, hostnames...) to the client.
		s.log.Error("internal error", "method", r.Method, "path", r.URL.Path, "err", err,
			"request_id", requestIDFrom(r.Context()))
		status, code, msg = http.StatusInternalServerError, "internal_error", "Something went wrong. Please try again."
	}
	writeJSON(w, status, errorJSON{Error: errorBody{Code: code, Message: msg}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the client may be gone; nothing useful to do
}
