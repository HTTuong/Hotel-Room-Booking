// Date helpers. All dates are "YYYY-MM-DD" strings handled in UTC, the same
// way the API treats them, so there are no timezone surprises.

import type { DateRange } from "../api";

const DAY_MS = 86_400_000;

export function toISODate(d: Date): string {
  return d.toISOString().slice(0, 10);
}

export function todayISO(): string {
  return toISODate(new Date());
}

export function parseISO(iso: string): Date {
  return new Date(iso + "T00:00:00Z");
}

export function addDays(iso: string, days: number): string {
  const d = parseISO(iso);
  d.setUTCDate(d.getUTCDate() + days);
  return toISODate(d);
}

export function nightsBetween(from: string, to: string): number {
  return Math.round((parseISO(to).getTime() - parseISO(from).getTime()) / DAY_MS);
}

/** Every date in the half-open range [from, to). */
export function eachDay(from: string, to: string): string[] {
  const days: string[] = [];
  for (let d = from; d < to; d = addDays(d, 1)) days.push(d);
  return days;
}

/** Monday on or before the given date. */
export function startOfWeek(iso: string): string {
  const dow = (parseISO(iso).getUTCDay() + 6) % 7; // Monday = 0
  return addDays(iso, -dow);
}

/** Whether the night of `day` falls inside any of the ranges ([check_in, check_out)). */
export function isBooked(day: string, ranges: DateRange[]): boolean {
  return ranges.some((r) => r.check_in <= day && day < r.check_out);
}

/** Whether two half-open ranges share at least one night. */
export function overlaps(a: DateRange, b: DateRange): boolean {
  return a.check_in < b.check_out && b.check_in < a.check_out;
}

const fmtShort = new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric", timeZone: "UTC" });
const fmtLong = new Intl.DateTimeFormat("en-US", {
  weekday: "short", month: "short", day: "numeric", year: "numeric", timeZone: "UTC",
});

/** "Dec 10" */
export function formatShort(iso: string): string {
  return fmtShort.format(parseISO(iso));
}

/** "Thu, Dec 10, 2026" */
export function formatLong(iso: string): string {
  return fmtLong.format(parseISO(iso));
}

/** "Dec 10 – Dec 12" */
export function formatRange(from: string, to: string): string {
  return `${formatShort(from)} – ${formatShort(to)}`;
}
