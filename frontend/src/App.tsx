import { useEffect, useMemo, useState } from "react";
import { api, ApiError, type Booking, type Room, type RoomSearch } from "./api";
import { BookingDialog } from "./components/BookingDialog";
import { Dashboard } from "./components/Dashboard";
import { ThemeToggle } from "./components/ThemeToggle";
import { ShieldIcon, SparkleIcon, TicketIcon } from "./components/Icons";
import { ManageBooking } from "./components/ManageBooking";
import { RoomCard, RoomCardSkeleton } from "./components/RoomCard";
import { SearchBar } from "./components/SearchBar";
import { useToast } from "./components/Toasts";
import { addDays, formatRange, nightsBetween, todayISO } from "./lib/dates";
import { plural } from "./lib/format";
import { loadBookings, saveBookings, upsertBooking } from "./lib/storage";

type Tab = "search" | "manage" | "dashboard";
type Sort = "price-asc" | "price-desc" | "capacity";

const SORTS: Record<Sort, { label: string; compare: (a: Room, b: Room) => number }> = {
  "price-asc": { label: "Price: low to high", compare: (a, b) => a.price_per_night_cents - b.price_per_night_cents },
  "price-desc": { label: "Price: high to low", compare: (a, b) => b.price_per_night_cents - a.price_per_night_cents },
  capacity: { label: "Most guests", compare: (a, b) => b.capacity - a.capacity },
};

export default function App() {
  const notify = useToast();
  const [tab, setTab] = useState<Tab>("search");
  const [search, setSearch] = useState<RoomSearch | null>(null);
  const [rooms, setRooms] = useState<Room[]>([]);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState("");
  const [sort, setSort] = useState<Sort>("price-asc");
  const [selected, setSelected] = useState<Room | null>(null);
  const [myBookings, setMyBookings] = useState<Booking[]>(loadBookings);

  const initialSearch = useMemo<RoomSearch>(() => {
    const from = addDays(todayISO(), 7);
    return { from, to: addDays(from, 2), guests: 2, type: "" };
  }, []);

  useEffect(() => saveBookings(myBookings), [myBookings]);

  async function runSearch(s: RoomSearch) {
    setLoading(true);
    setLoadError("");
    try {
      setRooms(await api.availableRooms(s));
      setSearch(s);
    } catch (err) {
      setRooms([]);
      setLoadError((err as Error).message);
    } finally {
      setLoading(false);
    }
  }

  // Show results for the default search right away.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => { runSearch(initialSearch); }, []);

  function onBooked(b: Booking) {
    setMyBookings((list) => upsertBooking(list, b));
    if (search) runSearch(search); // the room is no longer free for these dates
  }

  function onConflict(room: Room) {
    setSelected(null);
    notify("error", `Room ${room.number} was just taken`,
      "Someone else booked it a moment ago. The list has been refreshed.");
    if (search) runSearch(search);
  }

  async function cancel(b: Booking) {
    try {
      await api.cancelBooking(b.reference);
      notify("success", "Booking cancelled", `Booking ${b.reference} is cancelled. The room is free again.`);
    } catch (err) {
      // 404: already cancelled (maybe from another device). Reflect that locally.
      if (!(err instanceof ApiError && err.status === 404)) {
        notify("error", "Could not cancel", (err as Error).message);
        throw err;
      }
    }
    setMyBookings((list) => list.map((x) => (x.reference === b.reference ? { ...x, status: "cancelled" } : x)));
    if (search) runSearch(search);
  }

  const sorted = useMemo(() => [...rooms].sort(SORTS[sort].compare), [rooms, sort]);
  const nights = search ? nightsBetween(search.from, search.to) : 0;
  const activeCount = myBookings.filter((b) => b.status === "confirmed").length;

  return (
    <>
      <header className="topbar">
        <div className="container topbar-inner">
          <a className="brand" href="/" aria-label="Harbor Stay home">
            <span className="brand-mark">H</span>
            Harbor Stay
          </a>
          <nav className="tabs" aria-label="Main">
            <button className={`tab ${tab === "search" ? "active" : ""}`} aria-current={tab === "search" ? "page" : undefined}
              onClick={() => setTab("search")}>Find a room</button>
            <button className={`tab ${tab === "manage" ? "active" : ""}`} aria-current={tab === "manage" ? "page" : undefined}
              onClick={() => setTab("manage")}>
              My bookings {activeCount > 0 && <span className="badge">{activeCount}</span>}
            </button>
            <button className={`tab ${tab === "dashboard" ? "active" : ""}`} aria-current={tab === "dashboard" ? "page" : undefined}
              onClick={() => setTab("dashboard")}>Dashboard</button>
          </nav>
          <ThemeToggle />
        </div>
      </header>

      {tab === "search" ? (
        <main>
          <section className="hero">
            <div className="container">
              <p className="eyebrow"><SparkleIcon size={16} /> Real-time availability</p>
              <h1>Find your perfect stay</h1>
              <p className="hero-sub">
                Ten rooms, from cosy singles to panoramic suites. Pick your dates and book in seconds.
              </p>
              <SearchBar initial={initialSearch} loading={loading} onSearch={runSearch} />
            </div>
          </section>

          <section className="container results" aria-live="polite">
            {search && (
              <div className="results-head">
                <div>
                  <h2>{loading ? "Searching…" : `${plural(rooms.length, "room")} available`}</h2>
                  <p className="muted">
                    {formatRange(search.from, search.to)} · {plural(nights, "night")} · {plural(search.guests, "guest")}
                  </p>
                </div>
                <label className="sort">
                  <span className="muted small">Sort by</span>
                  <select value={sort} onChange={(e) => setSort(e.target.value as Sort)} aria-label="Sort rooms">
                    {Object.entries(SORTS).map(([k, v]) => <option key={k} value={k}>{v.label}</option>)}
                  </select>
                </label>
              </div>
            )}

            {loadError && (
              <div className="empty error-box" role="alert">
                <p>{loadError}</p>
                {search && <button className="btn btn-ghost" onClick={() => runSearch(search)}>Try again</button>}
              </div>
            )}

            <div className="room-grid">
              {loading && rooms.length === 0
                ? Array.from({ length: 6 }, (_, i) => <RoomCardSkeleton key={i} />)
                : sorted.map((r) => <RoomCard key={r.id} room={r} nights={nights} onSelect={setSelected} />)}
            </div>

            {!loading && search && !loadError && rooms.length === 0 && (
              <div className="empty">
                <p><strong>No rooms match.</strong> Try different dates, fewer guests or any room type.</p>
              </div>
            )}
          </section>

          <section className="container features">
            <div className="feature">
              <ShieldIcon />
              <div>
                <h3>Never double-booked</h3>
                <p className="muted">Each room and night can only be sold once, even when many guests book at the same moment.</p>
              </div>
            </div>
            <div className="feature">
              <TicketIcon />
              <div>
                <h3>Free cancellation</h3>
                <p className="muted">Cancel any time with your booking reference. The room is released instantly.</p>
              </div>
            </div>
            <div className="feature">
              <SparkleIcon />
              <div>
                <h3>Live availability</h3>
                <p className="muted">See each room's calendar before you book, straight from the database.</p>
              </div>
            </div>
          </section>
        </main>
      ) : tab === "dashboard" ? (
        <main className="container page">
          <Dashboard />
        </main>
      ) : (
        <main className="container page">
          <ManageBooking myBookings={myBookings} onCancel={cancel}
            onFound={(b) => setMyBookings((list) =>
              list.some((x) => x.reference === b.reference) ? upsertBooking(list, b) : list)} />
        </main>
      )}

      <footer className="footer">
        <div className="container">
          Harbor Stay · a demo project built with Go, PostgreSQL and React
        </div>
      </footer>

      {selected && search && (
        <BookingDialog room={selected} from={search.from} to={search.to} nights={nights} guests={search.guests}
          onClose={() => setSelected(null)} onBooked={onBooked} onConflict={onConflict} />
      )}
    </>
  );
}
