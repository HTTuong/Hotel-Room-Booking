// Small typed client for the Go API. All paths go through /api,
// which Vite (dev) or nginx (Docker) forwards to the backend.

export interface Room {
  id: number;
  number: string;
  type: string;
  capacity: number;
  price_per_night_cents: number;
}

export interface Booking {
  id: number;
  room_id: number;
  guest_name: string;
  guest_email: string;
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
  check_in: string;
  check_out: string;
}

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
  ) {
    super(message);
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api${path}`, {
    ...init,
    headers: { "Content-Type": "application/json", ...init?.headers },
  });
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

export const api = {
  availableRooms: (from: string, to: string) =>
    request<Room[]>(`/rooms/available?from=${from}&to=${to}`),

  createBooking: (b: NewBooking) =>
    request<Booking>("/bookings", { method: "POST", body: JSON.stringify(b) }),

  cancelBooking: (id: number) =>
    request<void>(`/bookings/${id}`, { method: "DELETE" }),
};
