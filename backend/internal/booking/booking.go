// Package booking holds the domain types and rules of the hotel booking
// system. It has no dependency on HTTP or on the database.
package booking

import (
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Sentinel errors. Lower layers wrap them with fmt.Errorf("...: %w", err)
// and the HTTP layer checks them with errors.Is to pick a status code.
var (
	ErrInvalidInput     = errors.New("invalid input")
	ErrRoomNotFound     = errors.New("room not found")
	ErrRoomUnavailable  = errors.New("room is not available for these dates")
	ErrBookingNotFound  = errors.New("booking not found")
	ErrCapacityExceeded = errors.New("too many guests for this room")
)

// Booking statuses.
const (
	StatusConfirmed = "confirmed"
	StatusCancelled = "cancelled"
)

// RoomTypes lists the room types the hotel offers.
var RoomTypes = []string{"single", "double", "twin", "family", "suite"}

// MaxGuests is the largest party a single booking can hold.
const MaxGuests = 10

// Room is a bookable hotel room.
type Room struct {
	ID                 int64
	Number             string
	Type               string
	Capacity           int
	PricePerNightCents int
	Description        string
	Amenities          []string
}

// Booking is a reservation of one room for one stay.
type Booking struct {
	ID         int64
	Reference  string // short public code, e.g. "K7MPQ2XA"
	RoomID     int64
	RoomNumber string
	RoomType   string
	GuestName  string
	GuestEmail string
	Guests     int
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
	Guests     int
	Stay       Stay
}

const maxNameLen = 100

// Validate checks the guest fields. The stay is validated by ParseStay, and
// the room's capacity is checked by the store, which knows the room.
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
	if n.Guests < 1 || n.Guests > MaxGuests {
		return fmt.Errorf("%w: guests must be between 1 and %d", ErrInvalidInput, MaxGuests)
	}
	return nil
}

// RoomFilter describes a search for available rooms.
type RoomFilter struct {
	Stay   Stay
	Guests int    // the room must fit at least this many guests
	Type   string // empty means any type
}

// ParseRoomFilter parses the query parameters of a room search.
// guests and roomType are optional.
func ParseRoomFilter(from, to, guests, roomType string, today time.Time) (RoomFilter, error) {
	stay, err := ParseStay(from, to, today)
	if err != nil {
		return RoomFilter{}, err
	}
	f := RoomFilter{Stay: stay, Guests: 1, Type: strings.ToLower(strings.TrimSpace(roomType))}

	if guests != "" {
		n, err := strconv.Atoi(guests)
		if err != nil || n < 1 || n > MaxGuests {
			return RoomFilter{}, fmt.Errorf("%w: guests must be a whole number between 1 and %d", ErrInvalidInput, MaxGuests)
		}
		f.Guests = n
	}
	if f.Type != "" && !slices.Contains(RoomTypes, f.Type) {
		return RoomFilter{}, fmt.Errorf("%w: type must be one of %s", ErrInvalidInput, strings.Join(RoomTypes, ", "))
	}
	return f, nil
}
