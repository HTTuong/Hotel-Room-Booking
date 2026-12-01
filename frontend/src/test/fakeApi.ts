// An in-memory stand-in for the Go API, installed as `fetch`. It follows the
// same rules as the real backend (half-open stays, 409 on overlap, 404 on
// unknown references) so the UI can be tested end to end without a server.
import { vi } from "vitest";
import type { Booking, Room } from "../api";
import { addDays, nightsBetween, overlaps } from "../lib/dates";

export const ADMIN_TOKEN = "t0ken";

export const ROOMS: Room[] = [
  { id: 1, number: "101", type: "single", capacity: 1, price_per_night_cents: 6500, description: "Quiet single.", amenities: ["Wi-Fi"] },
  { id: 2, number: "103", type: "double", capacity: 2, price_per_night_cents: 9000, description: "Cosy double.", amenities: ["Wi-Fi", "Queen bed"] },
  { id: 3, number: "301", type: "suite", capacity: 3, price_per_night_cents: 22000, description: "Top-floor suite.", amenities: ["Wi-Fi", "King bed", "City view", "Bathtub", "Mini bar"] },
];

export interface FakeApi {
  bookings: Booking[];
  calls: { method: string; path: string; body?: unknown }[];
  /** Make the next POST /bookings fail with 409, as if someone else won the race. */
  loseNextRace: () => void;
  fetch: ReturnType<typeof vi.fn>;
}

const json = (status: number, body?: unknown) =>
  new Response(body === undefined ? null : JSON.stringify(body), {
    status, headers: { "Content-Type": "application/json" },
  });
const error = (status: number, code: string, message: string) => json(status, { error: { code, message } });

export function installFakeApi(): FakeApi {
  let refCounter = 0;
  let loseRace = false;
  const api: FakeApi = {
    bookings: [],
    calls: [],
    loseNextRace: () => { loseRace = true; },
    fetch: vi.fn(),
  };

  const busy = (roomId: number, range: { check_in: string; check_out: string }) =>
    api.bookings.some((b) => b.room_id === roomId && b.status === "confirmed" && overlaps(b, range));

  api.fetch.mockImplementation(async (input: string, init?: RequestInit) => {
    const url = new URL(input, "http://localhost");
    const path = url.pathname.replace(/^\/api/, "");
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(String(init.body)) : undefined;
    api.calls.push({ method, path: path + url.search, body });
    const q = url.searchParams;

    if (method === "GET" && path === "/rooms/available") {
      const range = { check_in: q.get("from")!, check_out: q.get("to")! };
      const guests = Number(q.get("guests") ?? 1);
      const type = q.get("type") ?? "";
      return json(200, ROOMS.filter((r) =>
        r.capacity >= guests && (!type || r.type === type) && !busy(r.id, range)));
    }

    const cal = path.match(/^\/rooms\/(\d+)\/calendar$/);
    if (method === "GET" && cal) {
      const id = Number(cal[1]);
      const window = { check_in: q.get("from")!, check_out: q.get("to")! };
      const booked = api.bookings
        .filter((b) => b.room_id === id && b.status === "confirmed" && overlaps(b, window))
        .map(({ check_in, check_out }) => ({ check_in, check_out }));
      return json(200, { room_id: id, from: window.check_in, to: window.check_out, booked });
    }

    if (method === "POST" && path === "/bookings") {
      const room = ROOMS.find((r) => r.id === body.room_id);
      if (!room) return error(404, "room_not_found", "room not found");
      if (String(body.guest_email).endsWith(".invalid")) { // lets tests trigger server-side validation
        return error(400, "invalid_input", "invalid input: guest_email is not a valid email address");
      }
      if (loseRace || busy(room.id, body)) {
        loseRace = false;
        return error(409, "room_unavailable", "This room was just booked by someone else for these dates.");
      }
      const nights = nightsBetween(body.check_in, body.check_out);
      const b: Booking = {
        reference: `REF${String(++refCounter).padStart(5, "A")}`.slice(0, 8),
        room_id: room.id, room_number: room.number, room_type: room.type,
        guest_name: body.guest_name, guest_email: body.guest_email, guests: body.guests,
        check_in: body.check_in, check_out: body.check_out, nights,
        total_cents: nights * room.price_per_night_cents, status: "confirmed",
        created_at: new Date().toISOString(),
      };
      api.bookings.push(b);
      return json(201, b);
    }

    if (method === "GET" && path === "/admin/stats") {
      const auth = new Headers(init?.headers).get("Authorization");
      if (auth !== `Bearer ${ADMIN_TOKEN}`) return error(401, "unauthorized", "A valid admin token is required.");
      const from = q.get("from")!, to = q.get("to")!;
      return json(200, {
        from, to, rooms: 2, room_nights_total: 2 * nightsBetween(from, to), room_nights_booked: 3, occupancy: 0.25,
        revenue_cents: 27000, confirmed_bookings: 2, cancelled_bookings: 1, average_stay_nights: 1.5,
        per_room: [
          { room_id: 1, number: "101", type: "single", nights_booked: 1, occupancy: 1 / 6, revenue_cents: 6500 },
          { room_id: 2, number: "103", type: "double", nights_booked: 2, occupancy: 2 / 6, revenue_cents: 18000 },
        ],
        daily: Array.from({ length: nightsBetween(from, to) }, (_, i) => ({ date: addDays(from, i), rooms_booked: i % 3 })),
        upcoming: [{
          reference: "UPCMNG22", room_id: 2, room_number: "103", room_type: "double", guest_name: "Mai Le",
          guest_email: "mai@example.com", guests: 2, check_in: addDays(from, 2), check_out: addDays(from, 4),
          nights: 2, total_cents: 18000, status: "confirmed", created_at: "",
        }],
      });
    }

    const ref = path.match(/^\/bookings\/([A-Z0-9]+)$/i)?.[1]?.toUpperCase();
    if (ref) {
      const b = api.bookings.find((x) => x.reference === ref);
      if (method === "GET") return b ? json(200, b) : error(404, "booking_not_found", `booking ${ref}: booking not found`);
      if (method === "DELETE") {
        if (!b || b.status !== "confirmed") return error(404, "booking_not_found", "booking not found");
        b.status = "cancelled";
        return json(204);
      }
    }
    return error(404, "not_found", `no route for ${method} ${path}`);
  });

  vi.stubGlobal("fetch", api.fetch);
  return api;
}
