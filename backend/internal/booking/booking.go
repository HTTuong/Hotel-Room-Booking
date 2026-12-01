// Package booking holds the domain types and rules of the hotel booking
// system. It has no dependency on HTTP or on the database.
package booking

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
)

// Sentinel errors. Lower layers wrap them with fmt.Errorf("...: %w", err)
// and the HTTP layer checks them with errors.Is to pick a status code.
var (
	ErrInvalidInput    = errors.New("invalid input")
	ErrRoomNotFound    = errors.New("room not found")
	ErrRoomUnavailable = errors.New("room is not available for these dates")
	ErrBookingNotFound = errors.New("booking not found")
)

// Booking statuses.
const (
	StatusConfirmed = "confirmed"
	StatusCancelled = "cancelled"
)

// Room is a bookable hotel room.
type Room struct {
	ID                 int64
	Number             string
	Type               string
	Capacity           int
	PricePerNightCents int
}

// Booking is a reservation of one room for one stay.
type Booking struct {
	ID         int64
	RoomID     int64
	GuestName  string
	GuestEmail string
	Stay       Stay
	TotalCents int
	Status     string
	CreatedAt  time.Time
}

// NewBooking is the input needed to create a booking.
type NewBooking struct {
	RoomID     int64
	GuestName  string
	GuestEmail string
	Stay       Stay
}

const maxNameLen = 100

// Validate checks the guest fields. The stay is validated by ParseStay.
func (n NewBooking) Validate() error {
	if n.RoomID <= 0 {
		return fmt.Errorf("%w: room_id must be a positive number", ErrInvalidInput)
	}
	name := strings.TrimSpace(n.GuestName)
	if name == "" {
		return fmt.Errorf("%w: guest_name is required", ErrInvalidInput)
	}
	if len(name) > maxNameLen {
		return fmt.Errorf("%w: guest_name must be at most %d characters", ErrInvalidInput, maxNameLen)
	}
	addr, err := mail.ParseAddress(n.GuestEmail)
	if err != nil || addr.Address != strings.TrimSpace(n.GuestEmail) {
		return fmt.Errorf("%w: guest_email is not a valid email address", ErrInvalidInput)
	}
	return nil
}
