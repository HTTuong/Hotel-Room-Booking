import { useState } from "react";
import type { Booking } from "../api";
import { formatRange } from "../lib/dates";
import { capitalize, money, plural } from "../lib/format";
import { CalendarIcon, UsersIcon } from "./Icons";

interface Props {
  booking: Booking;
  onCancel?: (b: Booking) => Promise<void>;
}

/** A booking shown as a ticket, with a two-step cancel button. */
export function BookingTicket({ booking: b, onCancel }: Props) {
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);

  async function cancel() {
    if (!onCancel) return;
    setBusy(true);
    try {
      await onCancel(b);
    } catch {
      // The parent already told the user what went wrong.
    } finally {
      setBusy(false);
      setConfirming(false);
    }
  }

  return (
    <article className={`ticket ticket-${b.status}`} aria-label={`Booking ${b.reference}`}>
      <div className={`ticket-stub type-${b.room_type}`}>
        <span className="ticket-room">{b.room_number}</span>
        <span className="ticket-type">{capitalize(b.room_type)}</span>
      </div>
      <div className="ticket-body">
        <div className="ticket-head">
          <code className="ticket-ref">{b.reference}</code>
          <span className={`status status-${b.status}`}>{b.status}</span>
        </div>
        <p className="ticket-meta">
          <span><CalendarIcon size={15} /> {formatRange(b.check_in, b.check_out)} · {plural(b.nights, "night")}</span>
          <span><UsersIcon size={15} /> {plural(b.guests, "guest")}</span>
        </p>
        <p className="ticket-guest">{b.guest_name} · {b.guest_email}</p>
        <div className="ticket-foot">
          <strong>{money(b.total_cents)}</strong>
          {onCancel && b.status === "confirmed" && (
            confirming ? (
              <div className="row">
                <button className="btn btn-danger btn-sm" disabled={busy} onClick={cancel}>
                  {busy ? "Cancelling…" : "Yes, cancel"}
                </button>
                <button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => setConfirming(false)}>
                  Keep it
                </button>
              </div>
            ) : (
              <button className="btn btn-ghost btn-sm" onClick={() => setConfirming(true)}>
                Cancel booking
              </button>
            )
          )}
        </div>
      </div>
    </article>
  );
}
