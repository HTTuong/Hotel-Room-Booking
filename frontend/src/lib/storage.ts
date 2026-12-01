import type { Booking } from "../api";

// Bookings made in this browser, so guests can find them again without
// typing their reference. The server stays the source of truth.
const KEY = "hotel-booking:my-bookings";

export function loadBookings(): Booking[] {
  try {
    const parsed = JSON.parse(localStorage.getItem(KEY) ?? "[]");
    return Array.isArray(parsed) ? parsed.filter((b) => typeof b?.reference === "string") : [];
  } catch {
    return [];
  }
}

export function saveBookings(bookings: Booking[]): void {
  localStorage.setItem(KEY, JSON.stringify(bookings));
}

/** Insert or replace a booking by reference, newest first. */
export function upsertBooking(list: Booking[], b: Booking): Booking[] {
  return [b, ...list.filter((x) => x.reference !== b.reference)];
}
