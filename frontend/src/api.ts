// Small typed client for the Go API. All paths go through /api,
// which Vite (dev) or nginx (Docker) forwards to the backend.

export type RoomType = "single" | "double" | "twin" | "family" | "suite";

export const ROOM_TYPES: RoomType[] = ["single", "double", "twin", "family", "suite"];

export interface Room {
  id: number;
  number: string;
  type: RoomType;
  capacity: number;
  price_per_night_cents: number;
  description: string;
  amenities: string[];
}

export interface Booking {
  reference: string;
  room_id: number;
  room_number: string;
  room_type: RoomType;
  guest_name: string;
  guest_email: string;
  guests: number;
  check_in: string;
  check_out: string;
  nights: number;
  total_cents: number;
  status: "confirmed" | "cancelled";
  created_at: string;
}

export interface NewBooking {
  room_id: number;
  guest_name: string;
  guest_email: string;
  guests: number;
  check_in: string;
  check_out: string;
}

export interface DateRange {
  check_in: string;
  check_out: string;
}

export interface RoomCalendar {
  room_id: number;
  from: string;
  to: string;
  booked: DateRange[];
}

export interface RoomSearch {
  from: string;
  to: string;
  guests: number;
  type: RoomType | "";
}

export interface RoomStats {
  room_id: number;
  number: string;
  type: RoomType;
  nights_booked: number;
  occupancy: number;
  revenue_cents: number;
}

export interface Stats {
  from: string;
  to: string;
  rooms: number;
  room_nights_total: number;
  room_nights_booked: number;
  occupancy: number;
  revenue_cents: number;
  confirmed_bookings: number;
  cancelled_bookings: number;
  average_stay_nights: number;
  per_room: RoomStats[];
  daily: { date: string; rooms_booked: number }[];
  upcoming: Booking[];
}

export class ApiError extends Error {
  status: number;
  code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`/api${path}`, {
      ...init,
      headers: { "Content-Type": "application/json", ...init?.headers },
    });
  } catch {
    throw new ApiError(0, "network_error", "Cannot reach the server. Check your connection and try again.");
  }
  if (res.status === 204) return undefined as T;

  const body = await res.json().catch(() => null);
  if (!res.ok) {
    throw new ApiError(
      res.status,
      body?.error?.code ?? "unknown",
      body?.error?.message ?? `Request failed (${res.status})`,
    );
  }
  return body as T;
}

export function searchQuery(s: RoomSearch): string {
  const p = new URLSearchParams({ from: s.from, to: s.to, guests: String(s.guests) });
  if (s.type) p.set("type", s.type);
  return p.toString();
}

export const api = {
  availableRooms: (s: RoomSearch) => request<Room[]>(`/rooms/available?${searchQuery(s)}`),

  roomCalendar: (roomId: number, from: string, to: string) =>
    request<RoomCalendar>(`/rooms/${roomId}/calendar?${new URLSearchParams({ from, to })}`),

  createBooking: (b: NewBooking) =>
    request<Booking>("/bookings", { method: "POST", body: JSON.stringify(b) }),

  getBooking: (ref: string) => request<Booking>(`/bookings/${encodeURIComponent(ref.trim())}`),

  adminStats: (token: string, from: string, to: string) =>
    request<Stats>(`/admin/stats?${new URLSearchParams({ from, to })}`, {
      headers: { Authorization: `Bearer ${token}` },
    }),

  cancelBooking: (ref: string) =>
    request<void>(`/bookings/${encodeURIComponent(ref.trim())}`, { method: "DELETE" }),
};
