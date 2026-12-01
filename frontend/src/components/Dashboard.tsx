import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api, ApiError, type Stats } from "../api";
import { addDays, formatRange, nightsBetween, todayISO } from "../lib/dates";
import { capitalize, money, plural } from "../lib/format";
import { DailyOccupancyChart, RoomOccupancyChart } from "./Charts";
import { ShieldIcon } from "./Icons";

const TOKEN_KEY = "hotel-booking:admin-token";
const RANGES = [7, 30, 90] as const;

/**
 * Admin dashboard: occupancy, revenue and upcoming arrivals from
 * GET /admin/stats. The token lives in sessionStorage, so it is forgotten
 * when the tab is closed.
 */
export function Dashboard() {
  const [token, setToken] = useState(() => sessionStorage.getItem(TOKEN_KEY) ?? "");
  const [days, setDays] = useState<(typeof RANGES)[number]>(30);
  const [stats, setStats] = useState<Stats | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  const load = useCallback(async (tok: string, nDays: number) => {
    setLoading(true);
    setError("");
    try {
      const from = todayISO();
      setStats(await api.adminStats(tok, from, addDays(from, nDays)));
      sessionStorage.setItem(TOKEN_KEY, tok);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        sessionStorage.removeItem(TOKEN_KEY);
        setToken("");
        setStats(null);
      }
      setError((err as Error).message);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (token && !stats) load(token, days);
    // Only on first render, with a remembered token.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (!stats) {
    return <TokenForm loading={loading} error={error} onSubmit={(t) => { setToken(t); load(t, days); }} />;
  }

  const nights = nightsBetween(stats.from, stats.to);
  const peak = stats.daily.reduce((m, d) => Math.max(m, d.rooms_booked), 0);

  return (
    <div className="dashboard">
      <div className="dashboard-head">
        <div>
          <h1>Dashboard</h1>
          <p className="muted">{formatRange(stats.from, stats.to)} · {plural(nights, "night")} · {plural(stats.rooms, "room")}</p>
        </div>
        <div className="row">
          <div className="segmented" role="group" aria-label="Time range">
            {RANGES.map((d) => (
              <button key={d} className={d === days ? "active" : ""} aria-pressed={d === days}
                onClick={() => { setDays(d); load(token, d); }}>
                Next {d} days
              </button>
            ))}
          </div>
          <button className="btn btn-ghost btn-sm" onClick={() => {
            sessionStorage.removeItem(TOKEN_KEY); setToken(""); setStats(null);
          }}>Sign out</button>
        </div>
      </div>

      {error && <p className="form-error" role="alert">{error}</p>}

      <section className={`kpis ${loading ? "is-loading" : ""}`} aria-label="Key figures">
        <Kpi label="Occupancy" value={`${Math.round(stats.occupancy * 100)}%`}
          note={`${stats.room_nights_booked} of ${stats.room_nights_total} room-nights`} />
        <Kpi label="Revenue" value={money(stats.revenue_cents)} note="from nights in this period" />
        <Kpi label="Bookings" value={String(stats.confirmed_bookings)}
          note={`${stats.cancelled_bookings} cancelled`} />
        <Kpi label="Average stay" value={`${stats.average_stay_nights.toFixed(1)} nights`}
          note={`busiest night: ${peak} of ${stats.rooms} rooms`} />
      </section>

      <div className="dashboard-grid">
        <section className="panel">
          <div className="panel-title">
            <h2>Rooms occupied per night</h2>
            <p className="muted small">Hover a column for details</p>
          </div>
          <DailyOccupancyChart data={stats.daily} rooms={stats.rooms} />
        </section>

        <section className="panel">
          <div className="panel-title">
            <h2>Occupancy by room</h2>
            <p className="muted small">Share of nights booked</p>
          </div>
          <RoomOccupancyChart data={stats.per_room} nights={nights} />
        </section>
      </div>

      <section className="panel">
        <div className="panel-title">
          <h2>Upcoming arrivals</h2>
          <p className="muted small">Next confirmed check-ins</p>
        </div>
        {stats.upcoming.length === 0 ? (
          <p className="muted">No upcoming arrivals.</p>
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr><th>Check-in</th><th>Guest</th><th>Room</th><th>Nights</th><th>Guests</th><th className="num">Total</th><th>Reference</th></tr>
              </thead>
              <tbody>
                {stats.upcoming.map((b) => (
                  <tr key={b.reference}>
                    <td>{formatRange(b.check_in, b.check_out)}</td>
                    <td><strong>{b.guest_name}</strong><br /><span className="muted small">{b.guest_email}</span></td>
                    <td><span className={`type-dot type-${b.room_type}`} aria-hidden="true" /> {b.room_number} · {capitalize(b.room_type)}</td>
                    <td>{b.nights}</td>
                    <td>{b.guests}</td>
                    <td className="num">{money(b.total_cents)}</td>
                    <td><code className="mono">{b.reference}</code></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}

function Kpi({ label, value, note }: { label: string; value: string; note: string }) {
  return (
    <div className="kpi">
      <span className="kpi-label">{label}</span>
      <span className="kpi-value">{value}</span>
      <span className="kpi-note">{note}</span>
    </div>
  );
}

function TokenForm({ loading, error, onSubmit }: { loading: boolean; error: string; onSubmit: (t: string) => void }) {
  const [value, setValue] = useState("");
  function submit(e: FormEvent) {
    e.preventDefault();
    onSubmit(value.trim());
  }
  return (
    <section className="panel signin">
      <div className="panel-head">
        <ShieldIcon />
        <div>
          <h2>Staff dashboard</h2>
          <p className="muted">Enter the admin token to see occupancy, revenue and arrivals.</p>
        </div>
      </div>
      <form className="lookup" onSubmit={submit}>
        <input type="password" value={value} required aria-label="Admin token" placeholder="Admin token"
          autoComplete="current-password" onChange={(e) => setValue(e.target.value)} />
        <button type="submit" className="btn btn-primary" disabled={loading}>
          {loading ? "Checking…" : "Open dashboard"}
        </button>
      </form>
      {error && <p className="form-error" role="alert">{error}</p>}
      <p className="muted small">With Docker Compose the demo token is <code className="mono">demo-admin-token</code>.</p>
    </section>
  );
}
