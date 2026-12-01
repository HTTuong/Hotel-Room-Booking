package booking

import (
	"fmt"
	"time"
)

// DateLayout is the date format used by the API: YYYY-MM-DD.
const DateLayout = "2006-01-02"

// MaxNights is the longest stay that can be booked at once.
const MaxNights = 30

// Stay is a half-open date range [CheckIn, CheckOut).
// Both values are dates at midnight UTC.
type Stay struct {
	CheckIn  time.Time
	CheckOut time.Time
}

// Nights returns the number of nights in the stay.
func (s Stay) Nights() int {
	return int(s.CheckOut.Sub(s.CheckIn).Hours() / 24)
}

// ParseStay parses and validates a stay. today is passed in (instead of
// calling time.Now inside) so tests can control the clock.
func ParseStay(checkIn, checkOut string, today time.Time) (Stay, error) {
	in, err := time.Parse(DateLayout, checkIn)
	if err != nil {
		return Stay{}, fmt.Errorf("%w: check-in date %q must be in YYYY-MM-DD format", ErrInvalidInput, checkIn)
	}
	out, err := time.Parse(DateLayout, checkOut)
	if err != nil {
		return Stay{}, fmt.Errorf("%w: check-out date %q must be in YYYY-MM-DD format", ErrInvalidInput, checkOut)
	}

	s := Stay{CheckIn: in, CheckOut: out}
	today = DateOf(today)

	switch {
	case !out.After(in):
		return Stay{}, fmt.Errorf("%w: check-out date must be after check-in date", ErrInvalidInput)
	case in.Before(today):
		return Stay{}, fmt.Errorf("%w: check-in date cannot be in the past", ErrInvalidInput)
	case s.Nights() > MaxNights:
		return Stay{}, fmt.Errorf("%w: a stay can be at most %d nights", ErrInvalidInput, MaxNights)
	}
	return s, nil
}

// DateOf drops the time-of-day part, returning midnight UTC of t's date.
func DateOf(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
