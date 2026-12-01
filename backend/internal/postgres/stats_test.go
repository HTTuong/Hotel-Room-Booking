package postgres

import (
	"context"
	"math"
	"testing"
	"time"
)

func TestStats(t *testing.T) {
	store, _ := setup(t) // rooms: 101 ($65), 102 ($90), 203 ($140)
	ctx := context.Background()

	mustBook(t, store, 1, stay("2027-03-01", "2027-03-04")) // 3 nights inside
	mustBook(t, store, 2, stay("2027-03-09", "2027-03-12")) // sticks out: only Mar 9 counts
	mustBook(t, store, 2, stay("2027-02-25", "2027-03-02")) // sticks out the other way: Mar 1 counts
	mustBook(t, store, 3, stay("2027-04-01", "2027-04-03")) // outside the window
	cancelled := mustBook(t, store, 3, stay("2027-03-05", "2027-03-07"))
	if err := store.CancelBooking(ctx, cancelled.Reference); err != nil {
		t.Fatal(err)
	}

	window := stay("2027-03-01", "2027-03-10") // 9 nights
	today := time.Date(2027, 2, 20, 12, 0, 0, 0, time.UTC)
	st, err := store.Stats(ctx, window, today)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}

	if st.Rooms != 3 || st.RoomNightsTotal != 27 {
		t.Errorf("rooms=%d total=%d, want 3 and 27", st.Rooms, st.RoomNightsTotal)
	}
	if st.RoomNightsBooked != 5 { // 3 + 1 + 1
		t.Errorf("RoomNightsBooked = %d, want 5", st.RoomNightsBooked)
	}
	if want := 3*6500 + 2*9000; st.RevenueCents != want {
		t.Errorf("RevenueCents = %d, want %d (pro-rated to the window)", st.RevenueCents, want)
	}
	if st.ConfirmedBookings != 3 || st.CancelledBookings != 1 {
		t.Errorf("confirmed=%d cancelled=%d, want 3 and 1", st.ConfirmedBookings, st.CancelledBookings)
	}
	if math.Abs(st.AverageStayNights-11.0/3) > 1e-9 { // (3 + 3 + 5) / 3
		t.Errorf("AverageStayNights = %v, want %v", st.AverageStayNights, 11.0/3)
	}
	if got := st.Occupancy(); math.Abs(got-5.0/27) > 1e-9 {
		t.Errorf("Occupancy = %v, want %v", got, 5.0/27)
	}

	// Per room, in room-number order.
	want := map[string]int{"101": 3, "102": 2, "203": 0}
	for _, rs := range st.PerRoom {
		if rs.NightsBooked != want[rs.Room.Number] {
			t.Errorf("room %s: %d nights, want %d", rs.Room.Number, rs.NightsBooked, want[rs.Room.Number])
		}
	}

	// One entry per night; Mar 1 has two rooms occupied (101 and 102).
	if len(st.Daily) != 9 {
		t.Fatalf("Daily has %d days, want 9", len(st.Daily))
	}
	if d := st.Daily[0]; !d.Date.Equal(date("2027-03-01")) || d.RoomsBooked != 2 {
		t.Errorf("Daily[0] = %v %d, want 2027-03-01 with 2 rooms", d.Date, d.RoomsBooked)
	}
	if d := st.Daily[5]; d.RoomsBooked != 0 { // Mar 6: only the cancelled booking
		t.Errorf("Daily[5] (Mar 6) = %d rooms, want 0", d.RoomsBooked)
	}

	// Upcoming arrivals from "today" on, earliest first, cancelled left out.
	var arrivals []string
	for _, b := range st.UpcomingCheckIns {
		arrivals = append(arrivals, b.Stay.CheckIn.Format("01-02")+"/"+b.RoomNumber)
	}
	if got, want := fmtList(arrivals), "[02-25/102 03-01/101 03-09/102 04-01/203]"; got != want {
		t.Errorf("upcoming = %s, want %s", got, want)
	}
}

func TestStats_EmptyHotel(t *testing.T) {
	store, _ := setup(t)
	st, err := store.Stats(context.Background(), stay("2027-03-01", "2027-03-08"), time.Now())
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if st.RoomNightsBooked != 0 || st.RevenueCents != 0 || st.Occupancy() != 0 || st.AverageStayNights != 0 {
		t.Errorf("empty hotel should have zero stats, got %+v", st)
	}
	if len(st.Daily) != 7 || len(st.UpcomingCheckIns) != 0 {
		t.Errorf("daily=%d upcoming=%d, want 7 and 0", len(st.Daily), len(st.UpcomingCheckIns))
	}
}

func fmtList(s []string) string {
	out := "["
	for i, x := range s {
		if i > 0 {
			out += " "
		}
		out += x
	}
	return out + "]"
}
