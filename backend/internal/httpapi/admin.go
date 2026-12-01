package httpapi

import (
	"net/http"

	"github.com/HTTuong/Hotel-Room-Booking/backend/internal/booking"
)

// defaultStatsDays is the window used when the dashboard does not ask for one.
const defaultStatsDays = 30

type statsJSON struct {
	From              string          `json:"from"`
	To                string          `json:"to"`
	Rooms             int             `json:"rooms"`
	RoomNightsTotal   int             `json:"room_nights_total"`
	RoomNightsBooked  int             `json:"room_nights_booked"`
	Occupancy         float64         `json:"occupancy"`
	RevenueCents      int             `json:"revenue_cents"`
	ConfirmedBookings int             `json:"confirmed_bookings"`
	CancelledBookings int             `json:"cancelled_bookings"`
	AverageStayNights float64         `json:"average_stay_nights"`
	PerRoom           []roomStatsJSON `json:"per_room"`
	Daily             []dayStatsJSON  `json:"daily"`
	Upcoming          []bookingJSON   `json:"upcoming"`
}

type roomStatsJSON struct {
	RoomID       int64   `json:"room_id"`
	Number       string  `json:"number"`
	Type         string  `json:"type"`
	NightsBooked int     `json:"nights_booked"`
	Occupancy    float64 `json:"occupancy"`
	RevenueCents int     `json:"revenue_cents"`
}

type dayStatsJSON struct {
	Date        string `json:"date"`
	RoomsBooked int    `json:"rooms_booked"`
}

// stats serves GET /admin/stats?from&to (both optional: the default is the
// next 30 days). It is wrapped in adminOnly.
func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	today := booking.DateOf(s.now())
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if from == "" && to == "" {
		from = today.Format(booking.DateLayout)
		to = today.AddDate(0, 0, defaultStatsDays).Format(booking.DateLayout)
	}
	window, err := booking.ParseCalendarRange(from, to)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	st, err := s.store.Stats(r.Context(), window, today)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toStatsJSON(st))
}

func toStatsJSON(st booking.Stats) statsJSON {
	nights := st.Window.Nights()
	out := statsJSON{
		From:              st.Window.CheckIn.Format(booking.DateLayout),
		To:                st.Window.CheckOut.Format(booking.DateLayout),
		Rooms:             st.Rooms,
		RoomNightsTotal:   st.RoomNightsTotal,
		RoomNightsBooked:  st.RoomNightsBooked,
		Occupancy:         st.Occupancy(),
		RevenueCents:      st.RevenueCents,
		ConfirmedBookings: st.ConfirmedBookings,
		CancelledBookings: st.CancelledBookings,
		AverageStayNights: st.AverageStayNights,
		PerRoom:           make([]roomStatsJSON, 0, len(st.PerRoom)),
		Daily:             make([]dayStatsJSON, 0, len(st.Daily)),
		Upcoming:          make([]bookingJSON, 0, len(st.UpcomingCheckIns)),
	}
	for _, rs := range st.PerRoom {
		occ := 0.0
		if nights > 0 {
			occ = float64(rs.NightsBooked) / float64(nights)
		}
		out.PerRoom = append(out.PerRoom, roomStatsJSON{
			RoomID: rs.Room.ID, Number: rs.Room.Number, Type: rs.Room.Type,
			NightsBooked: rs.NightsBooked, Occupancy: occ, RevenueCents: rs.RevenueCents,
		})
	}
	for _, d := range st.Daily {
		out.Daily = append(out.Daily, dayStatsJSON{Date: d.Date.Format(booking.DateLayout), RoomsBooked: d.RoomsBooked})
	}
	for _, b := range st.UpcomingCheckIns {
		out.Upcoming = append(out.Upcoming, toBookingJSON(b))
	}
	return out
}
