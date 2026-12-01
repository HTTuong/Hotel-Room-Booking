package booking

import (
	"errors"
	"testing"
	"time"
)

var today = time.Date(2026, 12, 1, 15, 30, 0, 0, time.UTC)

func TestParseStay(t *testing.T) {
	tests := []struct {
		name       string
		checkIn    string
		checkOut   string
		wantErr    bool
		wantNights int
	}{
		{name: "valid two-night stay", checkIn: "2026-12-10", checkOut: "2026-12-12", wantNights: 2},
		{name: "check-in today is allowed", checkIn: "2026-12-01", checkOut: "2026-12-02", wantNights: 1},
		{name: "exactly max nights", checkIn: "2026-12-01", checkOut: "2026-12-31", wantNights: 30},
		{name: "across new year", checkIn: "2026-12-30", checkOut: "2027-01-02", wantNights: 3},
		{name: "check-out equals check-in", checkIn: "2026-12-10", checkOut: "2026-12-10", wantErr: true},
		{name: "check-out before check-in", checkIn: "2026-12-12", checkOut: "2026-12-10", wantErr: true},
		{name: "check-in in the past", checkIn: "2026-11-30", checkOut: "2026-12-02", wantErr: true},
		{name: "longer than max nights", checkIn: "2026-12-01", checkOut: "2027-01-01", wantErr: true},
		{name: "wrong date format", checkIn: "10/12/2026", checkOut: "2026-12-12", wantErr: true},
		{name: "impossible date", checkIn: "2026-02-30", checkOut: "2026-03-02", wantErr: true},
		{name: "empty dates", checkIn: "", checkOut: "", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stay, err := ParseStay(tt.checkIn, tt.checkOut, today)

			if tt.wantErr {
				if !errors.Is(err, ErrInvalidInput) {
					t.Fatalf("want ErrInvalidInput, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := stay.Nights(); got != tt.wantNights {
				t.Errorf("Nights() = %d, want %d", got, tt.wantNights)
			}
		})
	}
}

func TestParseCalendarRange(t *testing.T) {
	tests := []struct {
		name    string
		from    string
		to      string
		wantErr bool
	}{
		{name: "one month", from: "2026-12-01", to: "2027-01-01"},
		{name: "past dates are fine for a calendar", from: "2026-01-01", to: "2026-02-01"},
		{name: "exactly max days", from: "2026-12-01", to: "2027-03-04"},
		{name: "too wide", from: "2026-12-01", to: "2027-03-05", wantErr: true},
		{name: "reversed", from: "2027-01-01", to: "2026-12-01", wantErr: true},
		{name: "bad format", from: "2026-12", to: "2027-01", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseCalendarRange(tt.from, tt.to)
			if tt.wantErr != (err != nil) {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestStayOverlaps(t *testing.T) {
	d := func(day int) time.Time { return time.Date(2027, 3, day, 0, 0, 0, 0, time.UTC) }
	existing := Stay{CheckIn: d(10), CheckOut: d(12)}

	tests := []struct {
		name  string
		other Stay
		want  bool
	}{
		{name: "identical", other: Stay{d(10), d(12)}, want: true},
		{name: "starts inside", other: Stay{d(11), d(14)}, want: true},
		{name: "ends inside", other: Stay{d(8), d(11)}, want: true},
		{name: "wraps around", other: Stay{d(8), d(14)}, want: true},
		{name: "back-to-back after", other: Stay{d(12), d(14)}, want: false},
		{name: "back-to-back before", other: Stay{d(8), d(10)}, want: false},
		{name: "far away", other: Stay{d(20), d(22)}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := existing.Overlaps(tt.other); got != tt.want {
				t.Errorf("Overlaps = %v, want %v", got, tt.want)
			}
			// Overlap must be symmetric.
			if got := tt.other.Overlaps(existing); got != tt.want {
				t.Errorf("reverse Overlaps = %v, want %v", got, tt.want)
			}
		})
	}
}

// FuzzParseStay feeds random strings to ParseStay. Whatever the input, it
// must never panic, and any stay it accepts must satisfy every rule.
// Run longer with: go test -fuzz=FuzzParseStay ./internal/booking/
func FuzzParseStay(f *testing.F) {
	f.Add("2026-12-10", "2026-12-12")
	f.Add("2026-12-12", "2026-12-10")
	f.Add("", "")
	f.Add("2026-02-30", "9999-99-99")

	f.Fuzz(func(t *testing.T, in, out string) {
		stay, err := ParseStay(in, out, today)
		if err != nil {
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("error does not wrap ErrInvalidInput: %v", err)
			}
			return
		}
		if n := stay.Nights(); n < 1 || n > MaxNights {
			t.Fatalf("accepted stay with %d nights", n)
		}
		if stay.CheckIn.Before(DateOf(today)) {
			t.Fatalf("accepted stay starting in the past: %v", stay.CheckIn)
		}
	})
}
