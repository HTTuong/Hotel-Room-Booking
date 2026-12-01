import { useEffect, useState } from "react";
import { api, type DateRange } from "../api";
import { addDays, eachDay, isBooked, parseISO, startOfWeek, todayISO } from "../lib/dates";

const WEEKS = 5;
const WEEKDAYS = ["Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"];

interface Props {
  roomId: number;
  from: string; // the guest's stay
  to: string;
}

/**
 * A 5-week grid around the requested stay, showing which nights the room is
 * already booked (from GET /rooms/{id}/calendar) and the nights selected.
 */
export function AvailabilityCalendar({ roomId, from, to }: Props) {
  const start = startOfWeek(addDays(from, -7));
  const end = addDays(start, WEEKS * 7);
  const [booked, setBooked] = useState<DateRange[] | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let cancelled = false;
    api.roomCalendar(roomId, start, end)
      .then((c) => !cancelled && setBooked(c.booked))
      .catch(() => !cancelled && setFailed(true));
    return () => { cancelled = true; };
  }, [roomId, start, end]);

  const today = todayISO();
  const days = eachDay(start, end);

  return (
    <div className="calendar" aria-label="Availability calendar">
      <div className="calendar-grid">
        {WEEKDAYS.map((d) => <div key={d} className="calendar-weekday">{d}</div>)}
        {days.map((day) => {
          const selected = from <= day && day < to;
          const taken = booked ? isBooked(day, booked) : false;
          const past = day < today;
          const cls = ["calendar-day",
            selected && "is-selected",
            selected && day === from && "is-start",
            selected && day === addDays(to, -1) && "is-end",
            taken && "is-booked",
            past && "is-past",
            !booked && !failed && "is-loading",
          ].filter(Boolean).join(" ");
          const date = parseISO(day);
          return (
            <div key={day} className={cls} data-date={day}
              title={taken ? "Booked" : selected ? "Your stay" : undefined}>
              {date.getUTCDate() === 1 && (
                <span className="calendar-month">
                  {date.toLocaleString("en-US", { month: "short", timeZone: "UTC" })}
                </span>
              )}
              {date.getUTCDate()}
            </div>
          );
        })}
      </div>
      <div className="calendar-legend">
        <span><i className="dot dot-selected" /> Your stay</span>
        <span><i className="dot dot-booked" /> Booked</span>
        <span><i className="dot dot-free" /> Available</span>
      </div>
      {failed && <p className="muted small">Couldn't load the calendar.</p>}
    </div>
  );
}
