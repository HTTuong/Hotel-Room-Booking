package booking

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestNewBookingValidate(t *testing.T) {
	valid := NewBooking{RoomID: 1, GuestName: "An Nguyen", GuestEmail: "an@example.com", Guests: 2}

	tests := []struct {
		name    string
		modify  func(*NewBooking)
		wantErr bool
	}{
		{name: "valid booking", modify: func(*NewBooking) {}},
		{name: "missing room id", modify: func(n *NewBooking) { n.RoomID = 0 }, wantErr: true},
		{name: "blank guest name", modify: func(n *NewBooking) { n.GuestName = "   " }, wantErr: true},
		{name: "name too long", modify: func(n *NewBooking) { n.GuestName = strings.Repeat("a", 101) }, wantErr: true},
		{name: "invalid email", modify: func(n *NewBooking) { n.GuestEmail = "not-an-email" }, wantErr: true},
		{name: "email with display name", modify: func(n *NewBooking) { n.GuestEmail = "An <an@example.com>" }, wantErr: true},
		{name: "zero guests", modify: func(n *NewBooking) { n.Guests = 0 }, wantErr: true},
		{name: "too many guests", modify: func(n *NewBooking) { n.Guests = MaxGuests + 1 }, wantErr: true},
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

func TestParseRoomFilter(t *testing.T) {
	tests := []struct {
		name       string
		guests     string
		roomType   string
		wantGuests int
		wantType   string
		wantErr    bool
	}{
		{name: "defaults", wantGuests: 1},
		{name: "guests and type", guests: "3", roomType: "family", wantGuests: 3, wantType: "family"},
		{name: "type is case-insensitive", roomType: " Suite ", wantGuests: 1, wantType: "suite"},
		{name: "guests not a number", guests: "two", wantErr: true},
		{name: "guests zero", guests: "0", wantErr: true},
		{name: "guests too many", guests: "11", wantErr: true},
		{name: "unknown type", roomType: "penthouse", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := ParseRoomFilter("2026-12-10", "2026-12-12", tt.guests, tt.roomType, today)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidInput) {
					t.Fatalf("want ErrInvalidInput, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if f.Guests != tt.wantGuests || f.Type != tt.wantType {
				t.Errorf("got guests=%d type=%q, want guests=%d type=%q", f.Guests, f.Type, tt.wantGuests, tt.wantType)
			}
		})
	}
}

func TestNewReference(t *testing.T) {
	seen := make(map[string]bool)
	for range 1000 {
		ref := NewReference()
		if _, ok := NormalizeReference(ref); !ok {
			t.Fatalf("NewReference produced an invalid reference %q", ref)
		}
		if seen[ref] {
			t.Fatalf("duplicate reference %q in 1000 draws", ref)
		}
		seen[ref] = true
	}
}

func TestNormalizeReference(t *testing.T) {
	tests := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{in: "K7MPQ2XA", want: "K7MPQ2XA", wantOK: true},
		{in: " k7mpq2xa ", want: "K7MPQ2XA", wantOK: true},
		{in: "K7MPQ2X", wantOK: false},   // too short
		{in: "K7MPQ2XAB", wantOK: false}, // too long
		{in: "K7MPQ2X0", wantOK: false},  // 0 is not in the alphabet
		{in: "K7MPQ-XA", wantOK: false},
		{in: "", wantOK: false},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%q", tt.in), func(t *testing.T) {
			got, ok := NormalizeReference(tt.in)
			if ok != tt.wantOK || got != tt.want {
				t.Errorf("NormalizeReference(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
