import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Booking } from "../api";
import { installFakeApi, ROOMS } from "../test/fakeApi";
import { AvailabilityCalendar } from "./AvailabilityCalendar";
import { BookingTicket } from "./BookingTicket";
import { RoomCard } from "./RoomCard";
import { SearchBar } from "./SearchBar";

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-12-01T09:00:00Z"));
});
afterEach(() => vi.useRealTimers());

describe("SearchBar", () => {
  const initial = { from: "2026-12-10", to: "2026-12-12", guests: 2, type: "" as const };

  it("submits the chosen dates, guests and type", async () => {
    const onSearch = vi.fn();
    render(<SearchBar initial={initial} loading={false} onSearch={onSearch} />);

    await userEvent.click(screen.getByRole("button", { name: "More guests" }));
    await userEvent.selectOptions(screen.getByLabelText("Room type"), "suite");
    await userEvent.click(screen.getByRole("button", { name: /search/i }));

    expect(onSearch).toHaveBeenCalledWith({ from: "2026-12-10", to: "2026-12-12", guests: 3, type: "suite" });
  });

  it("keeps guests between 1 and 10", async () => {
    render(<SearchBar initial={{ ...initial, guests: 1 }} loading={false} onSearch={vi.fn()} />);
    expect(screen.getByRole("button", { name: "Fewer guests" })).toBeDisabled();
    for (let i = 0; i < 12; i++) await userEvent.click(screen.getByRole("button", { name: "More guests" }));
    expect(screen.getByTestId("guest-count")).toHaveTextContent("10 guests");
    expect(screen.getByRole("button", { name: "More guests" })).toBeDisabled();
  });

  it("blocks a stay longer than 30 nights", () => {
    const onSearch = vi.fn();
    render(<SearchBar initial={{ ...initial, to: "2027-01-20" }} loading={false} onSearch={onSearch} />);
    expect(screen.getByRole("alert")).toHaveTextContent("at most 30 nights");
    expect(screen.getByRole("button", { name: /search/i })).toBeDisabled();
  });

  it("moves check-out when check-in jumps past it", async () => {
    render(<SearchBar initial={initial} loading={false} onSearch={vi.fn()} />);
    const checkIn = screen.getByLabelText("Check-in");
    await userEvent.clear(checkIn);
    await userEvent.type(checkIn, "2026-12-20");
    expect(screen.getByLabelText("Check-out")).toHaveValue("2026-12-21");
  });
});

describe("RoomCard", () => {
  it("shows the total for the stay and up to 4 amenities", async () => {
    const onSelect = vi.fn();
    render(<RoomCard room={ROOMS[2]} nights={3} onSelect={onSelect} />);

    expect(screen.getByText("$660")).toBeInTheDocument(); // 3 × $220
    expect(screen.getByText("$220 × 3 nights")).toBeInTheDocument();
    expect(screen.getByText("+1")).toBeInTheDocument(); // 5 amenities, 4 shown

    await userEvent.click(screen.getByRole("button", { name: "Book room 301" }));
    expect(onSelect).toHaveBeenCalledWith(ROOMS[2]);
  });
});

describe("AvailabilityCalendar", () => {
  it("marks booked nights and the guest's stay", async () => {
    const fake = installFakeApi();
    fake.bookings.push({ room_id: 2, status: "confirmed", check_in: "2026-12-14", check_out: "2026-12-16" } as Booking);

    const { container } = render(<AvailabilityCalendar roomId={2} from="2026-12-10" to="2026-12-12" />);
    const day = (d: string) => container.querySelector(`[data-date="${d}"]`)!;

    await waitFor(() => expect(day("2026-12-14")).toHaveClass("is-booked"));
    expect(day("2026-12-15")).toHaveClass("is-booked");
    expect(day("2026-12-16")).not.toHaveClass("is-booked"); // check-out day is free
    expect(day("2026-12-10")).toHaveClass("is-selected", "is-start");
    expect(day("2026-12-11")).toHaveClass("is-selected", "is-end");
    expect(day("2026-12-12")).not.toHaveClass("is-selected");
    expect(fake.calls[0].path).toBe("/rooms/2/calendar?from=2026-11-30&to=2027-01-04");
  });
});

describe("BookingTicket", () => {
  const booking = {
    reference: "K7MPQ2XA", room_number: "103", room_type: "double", status: "confirmed",
    check_in: "2026-12-10", check_out: "2026-12-12", nights: 2, guests: 2, total_cents: 18000,
    guest_name: "An", guest_email: "an@example.com",
  } as Booking;

  it("asks for confirmation before cancelling", async () => {
    const onCancel = vi.fn(async () => {});
    render(<BookingTicket booking={booking} onCancel={onCancel} />);

    await userEvent.click(screen.getByRole("button", { name: "Cancel booking" }));
    expect(onCancel).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Keep it" }));
    expect(onCancel).not.toHaveBeenCalled();

    await userEvent.click(screen.getByRole("button", { name: "Cancel booking" }));
    await userEvent.click(screen.getByRole("button", { name: "Yes, cancel" }));
    expect(onCancel).toHaveBeenCalledWith(booking);
  });

  it("has no cancel button once cancelled", () => {
    render(<BookingTicket booking={{ ...booking, status: "cancelled" }} onCancel={vi.fn()} />);
    expect(screen.queryByRole("button", { name: "Cancel booking" })).not.toBeInTheDocument();
    expect(screen.getByText("cancelled")).toBeInTheDocument();
  });
});
