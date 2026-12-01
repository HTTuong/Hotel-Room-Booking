// Two small, dependency-free charts for the dashboard. Both are single-series
// (one colour, so no legend: the card title says what is plotted), have a
// hover tooltip on every mark, and come with a table view for screen readers.
import { useState } from "react";
import { formatLong, formatShort, parseISO } from "../lib/dates";
import { capitalize, money, plural } from "../lib/format";
import type { RoomStats } from "../api";

interface DailyProps {
  data: { date: string; rooms_booked: number }[];
  rooms: number;
}

/** Columns: rooms occupied on each night of the window. */
export function DailyOccupancyChart({ data, rooms }: DailyProps) {
  const [hover, setHover] = useState<number | null>(null);
  const max = Math.max(rooms, 1);
  const ticks = [0, Math.round(max / 2), max];
  const labelEvery = data.length > 45 ? 14 : data.length > 14 ? 7 : 1;

  return (
    <figure className="chart" aria-label="Rooms occupied per night">
      <div className="chart-plot daily">
        <div className="chart-yaxis" aria-hidden="true">
          {[...ticks].reverse().map((t) => <span key={t}>{t}</span>)}
        </div>
        <div className="chart-area">
          <div className="columns" onMouseLeave={() => setHover(null)}>
            {ticks.map((t) => (
              <div key={t} className="chart-grid" style={{ bottom: `${(t / max) * 100}%` }} aria-hidden="true" />
            ))}
            {data.map((d, i) => (
              <div key={d.date} className={`column-slot ${hover === i ? "is-hover" : ""}`}
                onMouseEnter={() => setHover(i)} data-testid="daily-column">
                <div className="column" style={{ height: `${(d.rooms_booked / max) * 100}%` }} />
                {hover === i && (
                  <div className="chart-tooltip" role="tooltip"
                    style={{ left: `${((i + 0.5) / data.length) * 100}%` }}>
                    <strong>{formatLong(d.date)}</strong>
                    <span>{d.rooms_booked} of {rooms} rooms · {Math.round((d.rooms_booked / max) * 100)}%</span>
                  </div>
                )}
              </div>
            ))}
          </div>
          <div className="chart-xaxis" aria-hidden="true">
            {data.map((d, i) => (
              <span key={d.date}>{i % labelEvery === 0 ? formatShort(d.date) : ""}</span>
            ))}
          </div>
        </div>
      </div>
      <details className="chart-table">
        <summary>View as table</summary>
        <table>
          <thead><tr><th>Night</th><th>Rooms occupied</th></tr></thead>
          <tbody>
            {data.map((d) => (
              <tr key={d.date}>
                <td>{parseISO(d.date).toLocaleDateString("en-US", { weekday: "short", month: "short", day: "numeric", timeZone: "UTC" })}</td>
                <td>{d.rooms_booked} / {rooms}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </details>
    </figure>
  );
}

/** Horizontal bars: occupancy of each room, value at the tip. */
export function RoomOccupancyChart({ data, nights }: { data: RoomStats[]; nights: number }) {
  const [hover, setHover] = useState<number | null>(null);
  const sorted = [...data].sort((a, b) => b.occupancy - a.occupancy || a.number.localeCompare(b.number));

  return (
    <figure className="chart" aria-label="Occupancy by room">
      <ul className="hbars" onMouseLeave={() => setHover(null)}>
        {sorted.map((r, i) => (
          <li key={r.room_id} className={`hbar-row ${hover === i ? "is-hover" : ""}`} onMouseEnter={() => setHover(i)}>
            <span className="hbar-label">
              <span className={`type-dot type-${r.type}`} aria-hidden="true" />
              {r.number}
            </span>
            <span className="hbar-track">
              <span className="hbar" style={{ width: `${r.occupancy * 100}%` }} />
              <span className="hbar-value">{Math.round(r.occupancy * 100)}%</span>
              {hover === i && (
                <span className="chart-tooltip hbar-tooltip" role="tooltip">
                  <strong>Room {r.number} · {capitalize(r.type)}</strong>
                  <span>{plural(r.nights_booked, "night")} of {nights} booked</span>
                  <span>{money(r.revenue_cents)} revenue</span>
                </span>
              )}
            </span>
          </li>
        ))}
      </ul>
    </figure>
  );
}
