package booking

import "time"

// Stats summarises how full the hotel is over a window of dates. Only
// confirmed bookings count, and a booking that sticks out of the window only
// counts for the nights inside it.
type Stats struct {
	Window            Stay
	Rooms             int
	RoomNightsTotal   int // rooms × nights in the window
	RoomNightsBooked  int
	RevenueCents      int
	ConfirmedBookings int // confirmed bookings overlapping the window
	CancelledBookings int // cancelled bookings overlapping the window
	PerRoom           []RoomStats
	Daily             []DayStats
	UpcomingCheckIns  []Booking // next confirmed arrivals from today on
	AverageStayNights float64   // average length of the confirmed bookings
}

// RoomStats is one room's share of the window.
type RoomStats struct {
	Room         Room
	NightsBooked int
	RevenueCents int
}

// DayStats is how many rooms are occupied on the night of Date.
type DayStats struct {
	Date        time.Time
	RoomsBooked int
}

// Occupancy is the fraction (0..1) of room-nights that are booked.
func (s Stats) Occupancy() float64 {
	if s.RoomNightsTotal == 0 {
		return 0
	}
	return float64(s.RoomNightsBooked) / float64(s.RoomNightsTotal)
}
