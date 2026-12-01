import { useState, type FormEvent } from "react";
import { api, type Booking } from "../api";
import { BookingTicket } from "./BookingTicket";
import { SearchIcon, TicketIcon } from "./Icons";

interface Props {
  myBookings: Booking[];
  onCancel: (b: Booking) => Promise<void>;
  onFound: (b: Booking) => void;
}

/** Look up any booking by reference, and list the bookings made in this browser. */
export function ManageBooking({ myBookings, onCancel, onFound }: Props) {
  const [ref, setRef] = useState("");
  const [found, setFound] = useState<Booking | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  async function lookup(e: FormEvent) {
    e.preventDefault();
    setLoading(true);
    setError("");
    setFound(null);
    try {
      const b = await api.getBooking(ref);
      setFound(b);
      onFound(b);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setLoading(false);
    }
  }

  async function cancelFound(b: Booking) {
    await onCancel(b);
    setFound({ ...b, status: "cancelled" });
  }

  return (
    <div className="manage">
      <section className="panel">
        <div className="panel-head">
          <TicketIcon />
          <div>
            <h2>Find a booking</h2>
            <p className="muted">Enter the 8-character reference from your confirmation.</p>
          </div>
        </div>
        <form className="lookup" onSubmit={lookup}>
          <input value={ref} placeholder="K7MPQ2XA" aria-label="Booking reference" maxLength={12}
            className="mono" required onChange={(e) => setRef(e.target.value.toUpperCase())} />
          <button type="submit" className="btn btn-primary" disabled={loading}>
            <SearchIcon size={18} /> {loading ? "Looking…" : "Find"}
          </button>
        </form>
        {error && <p className="form-error" role="alert">{error}</p>}
        {found && <BookingTicket booking={found} onCancel={cancelFound} />}
      </section>

      <section>
        <h2 className="section-title">Booked in this browser</h2>
        {myBookings.length === 0 ? (
          <div className="empty">
            <TicketIcon size={36} />
            <p>No bookings yet. Your bookings will show up here.</p>
          </div>
        ) : (
          <div className="tickets">
            {myBookings.map((b) => <BookingTicket key={b.reference} booking={b} onCancel={onCancel} />)}
          </div>
        )}
      </section>
    </div>
  );
}
