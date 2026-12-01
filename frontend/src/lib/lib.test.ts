import { describe, expect, it } from "vitest";
import type { Booking } from "../api";
import {
  addDays, eachDay, formatLong, formatRange, isBooked, nightsBetween, overlaps, startOfWeek,
} from "./dates";
import { capitalize, money, plural } from "./format";
import { loadBookings, saveBookings, upsertBooking } from "./storage";

describe("dates", () => {
  it.each([
    ["2026-12-30", 3, "2027-01-02"],
    ["2027-02-28", 1, "2027-03-01"],
    ["2028-02-28", 1, "2028-02-29"], // leap year
    ["2026-12-10", -10, "2026-11-30"],
  ])("addDays(%s, %i) = %s", (from, n, want) => {
    expect(addDays(from, n)).toBe(want);
  });

  it("counts nights across months", () => {
    expect(nightsBetween("2026-12-30", "2027-01-02")).toBe(3);
    expect(nightsBetween("2026-12-10", "2026-12-10")).toBe(0);
  });

  it("lists every night of a half-open range", () => {
    expect(eachDay("2026-12-30", "2027-01-02")).toEqual(["2026-12-30", "2026-12-31", "2027-01-01"]);
    expect(eachDay("2026-12-10", "2026-12-10")).toEqual([]);
  });

  it("finds the Monday of a week", () => {
    expect(startOfWeek("2026-12-10")).toBe("2026-12-07"); // Thursday → Monday
    expect(startOfWeek("2026-12-07")).toBe("2026-12-07"); // Monday stays
    expect(startOfWeek("2026-12-13")).toBe("2026-12-07"); // Sunday → previous Monday
  });

  it("treats check-out day as free (half-open ranges)", () => {
    const booked = [{ check_in: "2026-12-10", check_out: "2026-12-12" }];
    expect(isBooked("2026-12-10", booked)).toBe(true);
    expect(isBooked("2026-12-11", booked)).toBe(true);
    expect(isBooked("2026-12-12", booked)).toBe(false);
    expect(isBooked("2026-12-09", booked)).toBe(false);
  });

  it.each([
    ["2026-12-11", "2026-12-13", true],
    ["2026-12-08", "2026-12-11", true],
    ["2026-12-12", "2026-12-14", false],
    ["2026-12-08", "2026-12-10", false],
  ])("overlaps [10,12) with [%s, %s) = %s", (check_in, check_out, want) => {
    expect(overlaps({ check_in: "2026-12-10", check_out: "2026-12-12" }, { check_in, check_out })).toBe(want);
  });

  it("formats dates in UTC", () => {
    expect(formatLong("2026-12-10")).toBe("Thu, Dec 10, 2026");
    expect(formatRange("2026-12-30", "2027-01-02")).toBe("Dec 30 – Jan 2");
  });
});

describe("format", () => {
  it("formats money from cents", () => {
    expect(money(13000)).toBe("$130");
    expect(money(6550)).toBe("$65.50");
    expect(money(2_500_000)).toBe("$25,000");
  });

  it("pluralises", () => {
    expect(plural(1, "night")).toBe("1 night");
    expect(plural(3, "night")).toBe("3 nights");
    expect(capitalize("suite")).toBe("Suite");
  });
});

describe("storage", () => {
  const b = (reference: string, status: Booking["status"] = "confirmed") => ({ reference, status }) as Booking;

  it("round-trips bookings through localStorage", () => {
    saveBookings([b("AAAAAAAA"), b("BBBBBBBB")]);
    expect(loadBookings().map((x) => x.reference)).toEqual(["AAAAAAAA", "BBBBBBBB"]);
  });

  it("survives corrupted storage", () => {
    localStorage.setItem("hotel-booking:my-bookings", "{not json");
    expect(loadBookings()).toEqual([]);
    localStorage.setItem("hotel-booking:my-bookings", JSON.stringify([{ id: 1 }, null, b("CCCCCCCC")]));
    expect(loadBookings().map((x) => x.reference)).toEqual(["CCCCCCCC"]);
  });

  it("upserts newest first without duplicates", () => {
    const list = upsertBooking([b("AAAAAAAA"), b("BBBBBBBB")], b("BBBBBBBB", "cancelled"));
    expect(list.map((x) => `${x.reference}:${x.status}`)).toEqual(["BBBBBBBB:cancelled", "AAAAAAAA:confirmed"]);
  });
});
