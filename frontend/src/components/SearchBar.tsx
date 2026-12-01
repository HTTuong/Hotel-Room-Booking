import { useState, type FormEvent } from "react";
import { ROOM_TYPES, type RoomSearch } from "../api";
import { addDays, nightsBetween, todayISO } from "../lib/dates";
import { capitalize, plural } from "../lib/format";
import { CalendarIcon, MinusIcon, PlusIcon, SearchIcon, UsersIcon } from "./Icons";

const MAX_GUESTS = 10;
const MAX_NIGHTS = 30;

interface Props {
  initial: RoomSearch;
  loading: boolean;
  onSearch: (s: RoomSearch) => void;
}

export function SearchBar({ initial, loading, onSearch }: Props) {
  const [s, setS] = useState<RoomSearch>(initial);
  const today = todayISO();
  const nights = s.from && s.to ? nightsBetween(s.from, s.to) : 0;
  const error =
    !s.from || !s.to ? "Pick a check-in and a check-out date."
      : nights < 1 ? "Check-out must be after check-in."
      : nights > MAX_NIGHTS ? `Stays can be at most ${MAX_NIGHTS} nights.`
        : s.from < today ? "Check-in cannot be in the past." : "";

  function setFrom(from: string) {
    // Keep the stay length when moving check-in, so check-out never ends up before it.
    // A cleared date input gives "", which must not crash the date maths.
    setS((prev) => ({ ...prev, from, to: !from || prev.to > from ? prev.to : addDays(from, 1) }));
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!error) onSearch(s);
  }

  return (
    <form className="searchbar" onSubmit={submit} aria-label="Search rooms">
      <label className="field">
        <span className="field-label"><CalendarIcon size={16} /> Check-in</span>
        <input type="date" value={s.from} min={today} required aria-label="Check-in"
          onChange={(e) => setFrom(e.target.value)} />
      </label>
      <label className="field">
        <span className="field-label"><CalendarIcon size={16} /> Check-out</span>
        <input type="date" value={s.to} min={s.from ? addDays(s.from, 1) : today} required aria-label="Check-out"
          onChange={(e) => setS({ ...s, to: e.target.value })} />
      </label>
      <div className="field">
        <span className="field-label"><UsersIcon size={16} /> Guests</span>
        <div className="stepper">
          <button type="button" className="icon-btn" aria-label="Fewer guests"
            disabled={s.guests <= 1} onClick={() => setS({ ...s, guests: s.guests - 1 })}>
            <MinusIcon size={16} />
          </button>
          <span aria-live="polite" data-testid="guest-count">{plural(s.guests, "guest")}</span>
          <button type="button" className="icon-btn" aria-label="More guests"
            disabled={s.guests >= MAX_GUESTS} onClick={() => setS({ ...s, guests: s.guests + 1 })}>
            <PlusIcon size={16} />
          </button>
        </div>
      </div>
      <label className="field">
        <span className="field-label">Room type</span>
        <select value={s.type} aria-label="Room type"
          onChange={(e) => setS({ ...s, type: e.target.value as RoomSearch["type"] })}>
          <option value="">Any type</option>
          {ROOM_TYPES.map((t) => <option key={t} value={t}>{capitalize(t)}</option>)}
        </select>
      </label>
      <button type="submit" className="btn btn-primary btn-search" disabled={loading || !!error}>
        <SearchIcon size={18} />
        {loading ? "Searching…" : "Search"}
      </button>
      {error && <p className="searchbar-error" role="alert">{error}</p>}
    </form>
  );
}
