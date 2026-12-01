package booking

import (
	"fmt"
	"time"
)

// DateLayout is the date format used by the API: YYYY-MM-DD.
const DateLayout = "2006-01-02"

// MaxNights is the longest stay that can be booked at once.
const MaxNights = 30

// MaxCalendarDays is the widest window the availability calendar returns.
const MaxCalendarDays = 93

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

// Overlaps reports whether two half-open ranges share at least one night.
// [10,12) and [12,14) do not overlap: one guest leaves the day the next arrives.
func (s Stay) Overlaps(o Stay) bool {
	return s.CheckIn.Before(o.CheckOut) && o.CheckIn.Before(s.CheckOut)
}

// ParseStay parses and validates a stay that a guest wants to book. today is
// passed in (instead of calling time.Now inside) so tests can control the clock.
func ParseStay(checkIn, checkOut string, today time.Time) (Stay, error) {
	s, err := parseRange(checkIn, checkOut)
	if err != nil {
		return Stay{}, err
	}
	switch {
	case s.CheckIn.Before(DateOf(today)):
		return Stay{}, fmt.Errorf("%w: check-in date cannot be in the past", ErrInvalidInput)
	case s.Nights() > MaxNights:
		return Stay{}, fmt.Errorf("%w: a stay can be at most %d nights", ErrInvalidInput, MaxNights)
	}
	return s, nil
}

// ParseCalendarRange parses the window of an availability calendar. Unlike a
// stay it may start in the past, but it is limited to MaxCalendarDays.
func ParseCalendarRange(from, to string) (Stay, error) {
	s, err := parseRange(from, to)
	if err != nil {
		return Stay{}, err
	}
	if s.Nights() > MaxCalendarDays {
		return Stay{}, fmt.Errorf("%w: a calendar can span at most %d days", ErrInvalidInput, MaxCalendarDays)
	}
	return s, nil
}

func parseRange(from, to string) (Stay, error) {
	in, err := time.Parse(DateLayout, from)
	if err != nil {
		return Stay{}, fmt.Errorf("%w: date %q must be in YYYY-MM-DD format", ErrInvalidInput, from)
	}
	out, err := time.Parse(DateLayout, to)
	if err != nil {
		return Stay{}, fmt.Errorf("%w: date %q must be in YYYY-MM-DD format", ErrInvalidInput, to)
	}
	if !out.After(in) {
		return Stay{}, fmt.Errorf("%w: check-out date must be after check-in date", ErrInvalidInput)
	}
	return Stay{CheckIn: in, CheckOut: out}, nil
}

// DateOf drops the time-of-day part, returning midnight UTC of t's date.
func DateOf(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
