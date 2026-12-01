import { useEffect, useState, type FormEvent } from "react";
import { api, ApiError, type Booking, type Room } from "./api";

const STORAGE_KEY = "my-bookings";

function toISODate(d: Date): string {
  return d.toISOString().slice(0, 10);
}

function addDays(iso: string, days: number): string {
  const d = new Date(iso + "T00:00:00Z");
  d.setUTCDate(d.getUTCDate() + days);
  return toISODate(d);
}

function nightsBetween(from: string, to: string): number {
  return Math.round((Date.parse(to) - Date.parse(from)) / 86_400_000);
}

const money = (cents: number) =>
  (cents / 100).toLocaleString("en-US", { style: "currency", currency: "USD" });

type Notice = { kind: "success" | "error"; text: string } | null;

export default function App() {
  const today = toISODate(new Date());
  const [from, setFrom] = useState(addDays(today, 7));
  const [to, setTo] = useState(addDays(today, 9));
  const [searched, setSearched] = useState<{ from: string; to: string } | null>(null);
  const [rooms, setRooms] = useState<Room[]>([]);
  const [loading, setLoading] = useState(false);
  const [notice, setNotice] = useState<Notice>(null);
  const [selected, setSelected] = useState<Room | null>(null);
  const [myBookings, setMyBookings] = useState<Booking[]>(() =>
    JSON.parse(localStorage.getItem(STORAGE_KEY) ?? "[]"),
  );

  useEffect(() => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(myBookings));
  }, [myBookings]);

  // Show results for the default dates right away.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => { search(); }, []);

  async function search(range = { from, to }) {
    setLoading(true);
    setSelected(null);
    try {
      setRooms(await api.availableRooms(range.from, range.to));
      setSearched(range);
    } catch (err) {
      setRooms([]);
      setSearched(null);
      setNotice({ kind: "error", text: (err as Error).message });
    } finally {
      setLoading(false);
    }
  }

  function onSearch(e: FormEvent) {
    e.preventDefault();
    setNotice(null);
    search();
  }

  async function onBooked(b: Booking) {
    setMyBookings((prev) => [b, ...prev]);
    setNotice({
      kind: "success",
      text: `Booked room ${selected?.number} from ${b.check_in} to ${b.check_out}. Booking #${b.id}.`,
    });
    if (searched) await search(searched);
  }

  async function onConflict(message: string) {
    setNotice({ kind: "error", text: message });
    if (searched) await search(searched); // refresh: the room is gone now
  }

  async function cancel(b: Booking) {
    try {
      await api.cancelBooking(b.id);
      setNotice({ kind: "success", text: `Booking #${b.id} was cancelled.` });
    } catch (err) {
      // 404 means it was already cancelled; treat it as cancelled locally.
      if (!(err instanceof ApiError && err.status === 404)) {
        setNotice({ kind: "error", text: (err as Error).message });
        return;
      }
    }
    setMyBookings((prev) =>
      prev.map((x) => (x.id === b.id ? { ...x, status: "cancelled" } : x)),
    );
    if (searched) await search(searched);
  }

  const nights = searched ? nightsBetween(searched.from, searched.to) : 0;

  return (
    <main>
      <header>
        <h1>Hotel Room Booking</h1>
        <p className="muted">Pick your dates, find a free room, book it.</p>
      </header>

      <form className="card search" onSubmit={onSearch}>
        <label>
          Check-in
          <input type="date" value={from} min={today} required
            onChange={(e) => setFrom(e.target.value)} />
        </label>
        <label>
          Check-out
          <input type="date" value={to} min={addDays(from, 1)} required
            onChange={(e) => setTo(e.target.value)} />
        </label>
        <button type="submit" disabled={loading}>
          {loading ? "Searching…" : "Search"}
        </button>
      </form>

      {notice && (
        <div className={`notice ${notice.kind}`} role="status">
          {notice.text}
        </div>
      )}

      {searched && (
        <section>
          <h2>
            {rooms.length} room{rooms.length === 1 ? "" : "s"} available · {searched.from} → {searched.to} ({nights} night{nights === 1 ? "" : "s"})
          </h2>
          {rooms.length === 0 && <p className="muted">No rooms are free for these dates. Try other dates.</p>}
          <div className="rooms">
            {rooms.map((r) => (
              <article key={r.id} className={`card room ${selected?.id === r.id ? "active" : ""}`}>
                <div className="room-head">
                  <strong>Room {r.number}</strong>
                  <span className="tag">{r.type}</span>
                </div>
                <p className="muted">Up to {r.capacity} guest{r.capacity === 1 ? "" : "s"}</p>
                <p>
                  {money(r.price_per_night_cents)} / night
                  <br />
                  <strong>{money(r.price_per_night_cents * nights)}</strong> total
                </p>
                {selected?.id === r.id ? (
                  <BookingForm room={r} from={searched.from} to={searched.to}
                    onBooked={onBooked} onConflict={onConflict}
                    onCancel={() => setSelected(null)} />
                ) : (
                  <button onClick={() => { setSelected(r); setNotice(null); }}>Book</button>
                )}
              </article>
            ))}
          </div>
        </section>
      )}

      {myBookings.length > 0 && (
        <section>
          <h2>My bookings</h2>
          <ul className="bookings">
            {myBookings.map((b) => (
              <li key={b.id} className="card">
                <div>
                  <strong>#{b.id}</strong> · {b.check_in} → {b.check_out} · {money(b.total_cents)}
                  <span className={`tag ${b.status}`}>{b.status}</span>
                </div>
                {b.status === "confirmed" && (
                  <button className="secondary" onClick={() => cancel(b)}>Cancel</button>
                )}
              </li>
            ))}
          </ul>
        </section>
      )}
    </main>
  );
}

interface BookingFormProps {
  room: Room;
  from: string;
  to: string;
  onBooked: (b: Booking) => void;
  onConflict: (message: string) => void;
  onCancel: () => void;
}

function BookingForm({ room, from, to, onBooked, onConflict, onCancel }: BookingFormProps) {
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [error, setError] = useState("");
  const [submitting, setSubmitting] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setSubmitting(true);
    setError("");
    try {
      const b = await api.createBooking({
        room_id: room.id, guest_name: name, guest_email: email, check_in: from, check_out: to,
      });
      onBooked(b);
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        onConflict(`Sorry, room ${room.number} was just booked by someone else. Please pick another room.`);
      } else {
        setError((err as Error).message);
      }
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <form className="booking-form" onSubmit={submit}>
      <input placeholder="Full name" value={name} required maxLength={100}
        onChange={(e) => setName(e.target.value)} />
      <input type="email" placeholder="Email" value={email} required
        onChange={(e) => setEmail(e.target.value)} />
      {error && <p className="error-text">{error}</p>}
      <div className="row">
        <button type="submit" disabled={submitting}>
          {submitting ? "Booking…" : "Confirm booking"}
        </button>
        <button type="button" className="secondary" onClick={onCancel}>Back</button>
      </div>
    </form>
  );
}
