import { useEffect, useRef, useState, type FormEvent } from "react";
import { api, ApiError, type Booking, type Room } from "../api";
import { formatLong } from "../lib/dates";
import { capitalize, money, plural } from "../lib/format";
import { AvailabilityCalendar } from "./AvailabilityCalendar";
import { CheckIcon, CopyIcon, XIcon } from "./Icons";
import { RoomVisual } from "./RoomCard";

interface Props {
  room: Room;
  from: string;
  to: string;
  nights: number;
  guests: number;
  onClose: () => void;
  onBooked: (b: Booking) => void;
  onConflict: (room: Room) => void;
}

export function BookingDialog({ room, from, to, nights, guests, onClose, onBooked, onConflict }: Props) {
  const ref = useRef<HTMLDialogElement>(null);
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [error, setError] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [confirmed, setConfirmed] = useState<Booking | null>(null);

  useEffect(() => {
    const d = ref.current;
    if (!d || d.open) return;
    // showModal puts the dialog in the top layer with a backdrop and traps focus.
    if (typeof d.showModal === "function") d.showModal();
    else d.setAttribute("open", ""); // very old browsers / test DOMs
    return () => { if (typeof d.close === "function") d.close(); };
  }, []);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setSubmitting(true);
    setError("");
    try {
      const b = await api.createBooking({
        room_id: room.id, guest_name: name.trim(), guest_email: email.trim(), guests, check_in: from, check_out: to,
      });
      setConfirmed(b);
      onBooked(b);
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        onConflict(room);
      } else {
        setError((err as Error).message);
      }
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <dialog ref={ref} className="dialog" onCancel={onClose} aria-labelledby="dialog-title">
      <button className="icon-btn dialog-close" aria-label="Close" onClick={onClose}><XIcon /></button>
      {confirmed ? (
        <Confirmation booking={confirmed} onClose={onClose} />
      ) : (
        <div className="dialog-grid">
          <section className="dialog-side">
            <RoomVisual room={room} compact />
            <h2 id="dialog-title">{capitalize(room.type)} room {room.number}</h2>
            <p className="muted">{room.description}</p>
            <AvailabilityCalendar roomId={room.id} from={from} to={to} />
          </section>

          <section className="dialog-main">
            <dl className="summary">
              <div><dt>Check-in</dt><dd>{formatLong(from)}</dd></div>
              <div><dt>Check-out</dt><dd>{formatLong(to)}</dd></div>
              <div><dt>Guests</dt><dd>{plural(guests, "guest")}</dd></div>
            </dl>
            <div className="price-breakdown">
              <div><span>{money(room.price_per_night_cents)} × {plural(nights, "night")}</span><span>{money(room.price_per_night_cents * nights)}</span></div>
              <div className="total"><span>Total</span><span>{money(room.price_per_night_cents * nights)}</span></div>
            </div>

            <form className="booking-form" onSubmit={submit}>
              <label className="field">
                <span className="field-label">Full name</span>
                <input value={name} required maxLength={100} autoComplete="name" placeholder="An Nguyen"
                  onChange={(e) => setName(e.target.value)} />
              </label>
              <label className="field">
                <span className="field-label">Email</span>
                <input type="email" value={email} required autoComplete="email" placeholder="an@example.com"
                  onChange={(e) => setEmail(e.target.value)} />
              </label>
              {error && <p className="form-error" role="alert">{error}</p>}
              <button type="submit" className="btn btn-primary btn-block" disabled={submitting}>
                {submitting ? "Booking…" : `Confirm booking · ${money(room.price_per_night_cents * nights)}`}
              </button>
              <p className="muted small center">Free cancellation with your booking reference.</p>
            </form>
          </section>
        </div>
      )}
    </dialog>
  );
}

function Confirmation({ booking, onClose }: { booking: Booking; onClose: () => void }) {
  const [copied, setCopied] = useState(false);

  async function copy() {
    try {
      await navigator.clipboard.writeText(booking.reference);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      /* clipboard not available: the code is still visible */
    }
  }

  return (
    <div className="confirmation">
      <div className="confirmation-badge"><CheckIcon size={32} /></div>
      <h2 id="dialog-title">You're booked!</h2>
      <p className="muted">
        Room {booking.room_number} · {formatLong(booking.check_in)} → {formatLong(booking.check_out)}
      </p>
      <div className="reference">
        <span className="reference-label">Booking reference</span>
        <code data-testid="booking-reference">{booking.reference}</code>
        <button className="btn btn-ghost" onClick={copy}>
          {copied ? <><CheckIcon size={16} /> Copied</> : <><CopyIcon size={16} /> Copy</>}
        </button>
      </div>
      <p className="muted small">Keep this code to view or cancel your booking.</p>
      <div className="confirmation-total">
        <span>{plural(booking.nights, "night")} · {plural(booking.guests, "guest")}</span>
        <strong>{money(booking.total_cents)}</strong>
      </div>
      <button className="btn btn-primary btn-block" onClick={onClose}>Done</button>
    </div>
  );
}
