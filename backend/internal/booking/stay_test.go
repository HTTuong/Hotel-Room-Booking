package booking

import (
	"errors"
	"testing"
	"time"
)

func TestParseStay(t *testing.T) {
	today := time.Date(2026, 12, 1, 15, 30, 0, 0, time.UTC)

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

func TestNewBookingValidate(t *testing.T) {
	valid := NewBooking{RoomID: 1, GuestName: "An Nguyen", GuestEmail: "an@example.com"}

	tests := []struct {
		name    string
		modify  func(*NewBooking)
		wantErr bool
	}{
		{name: "valid booking", modify: func(*NewBooking) {}},
		{name: "missing room id", modify: func(n *NewBooking) { n.RoomID = 0 }, wantErr: true},
		{name: "blank guest name", modify: func(n *NewBooking) { n.GuestName = "   " }, wantErr: true},
		{name: "invalid email", modify: func(n *NewBooking) { n.GuestEmail = "not-an-email" }, wantErr: true},
		{name: "email with display name", modify: func(n *NewBooking) { n.GuestEmail = "An <an@example.com>" }, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := valid
			tt.modify(&n)
			err := n.Validate()
			if tt.wantErr != (err != nil) {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil && !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("want ErrInvalidInput, got %v", err)
			}
		})
	}
}
