package booking_test

import (
	"errors"
	"fmt"
	"time"

	"github.com/HTTuong/Hotel-Room-Booking/backend/internal/booking"
)

// Example functions are compiled, run by `go test`, and checked against their
// "Output:" comment, so this documentation can never go out of date.
func ExampleParseStay() {
	today := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	stay, err := booking.ParseStay("2026-12-10", "2026-12-13", today)
	fmt.Println(stay.Nights(), err)

	_, err = booking.ParseStay("2026-12-13", "2026-12-10", today)
	fmt.Println(errors.Is(err, booking.ErrInvalidInput))
	// Output:
	// 3 <nil>
	// true
}

func ExampleStay_Overlaps() {
	day := func(d int) time.Time { return time.Date(2027, 3, d, 0, 0, 0, 0, time.UTC) }
	first := booking.Stay{CheckIn: day(10), CheckOut: day(12)}

	fmt.Println(first.Overlaps(booking.Stay{CheckIn: day(11), CheckOut: day(13)}))
	fmt.Println(first.Overlaps(booking.Stay{CheckIn: day(12), CheckOut: day(14)})) // check-in on check-out day
	// Output:
	// true
	// false
}
