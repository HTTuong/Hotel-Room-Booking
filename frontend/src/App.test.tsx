// End-to-end tests of the page against the in-memory fake API.
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import { ToastProvider } from "./components/Toasts";
import { installFakeApi, type FakeApi } from "./test/fakeApi";

let fake: FakeApi;

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-12-01T09:00:00Z")); // default search: Dec 8 → Dec 10, 2 guests
  fake = installFakeApi();
});
afterEach(() => vi.useRealTimers());

function renderApp() {
  return render(<ToastProvider><App /></ToastProvider>);
}

async function bookRoom(number: string, name = "An Nguyen", email = "an@example.com") {
  await userEvent.click(await screen.findByRole("button", { name: `Book room ${number}` }));
  const dialog = await screen.findByRole("dialog");
  await userEvent.type(within(dialog).getByLabelText("Full name"), name);
  await userEvent.type(within(dialog).getByLabelText("Email"), email);
  await userEvent.click(within(dialog).getByRole("button", { name: /confirm booking/i }));
  return dialog;
}

describe("App", () => {
  it("loads available rooms for the default search", async () => {
    renderApp();
    expect(await screen.findByText("2 rooms available")).toBeInTheDocument(); // 2 guests: rooms 103, 301
    expect(screen.getByText(/Dec 8 – Dec 10 · 2 nights · 2 guests/)).toBeInTheDocument();
    expect(fake.calls[0].path).toBe("/rooms/available?from=2026-12-08&to=2026-12-10&guests=2");
  });

  it("sorts rooms by price", async () => {
    renderApp();
    await screen.findByText("2 rooms available");
    const order = () => screen.getAllByRole("article").map((a) => a.getAttribute("aria-label"));

    expect(order()).toEqual(["Room 103", "Room 301"]);
    await userEvent.selectOptions(screen.getByLabelText("Sort rooms"), "price-desc");
    expect(order()).toEqual(["Room 301", "Room 103"]);
  });

  it("filters by room type", async () => {
    renderApp();
    await screen.findByText("2 rooms available");
    await userEvent.selectOptions(screen.getByLabelText("Room type"), "suite");
    await userEvent.click(screen.getByRole("button", { name: /^search$/i }));

    expect(await screen.findByText("1 room available")).toBeInTheDocument();
    expect(fake.calls.at(-1)!.path).toContain("type=suite");
  });

  it("books a room and shows the reference", async () => {
    renderApp();
    const dialog = await bookRoom("103");

    expect(await within(dialog).findByText("You're booked!")).toBeInTheDocument();
    expect(within(dialog).getByTestId("booking-reference")).toHaveTextContent(fake.bookings[0].reference);
    expect(fake.bookings[0]).toMatchObject({
      room_id: 2, guest_name: "An Nguyen", guests: 2, check_in: "2026-12-08", check_out: "2026-12-10", total_cents: 18000,
    });
    // The list refreshes: room 103 is no longer available for these dates.
    await waitFor(() => expect(screen.queryByRole("button", { name: "Book room 103" })).not.toBeInTheDocument());
  });

  it("explains a lost race (409) and refreshes the list", async () => {
    renderApp();
    fake.loseNextRace();
    await bookRoom("103");

    expect(await screen.findByRole("alert")).toHaveTextContent("Room 103 was just taken");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(fake.calls.filter((c) => c.path.startsWith("/rooms/available"))).toHaveLength(2);
  });

  it("shows server validation errors inside the dialog", async () => {
    renderApp();
    const dialog = await bookRoom("103", "An Nguyen", "an@example.invalid");

    expect(await within(dialog).findByRole("alert")).toHaveTextContent("guest_email is not a valid email address");
    expect(within(dialog).getByLabelText("Full name")).toHaveValue("An Nguyen"); // input kept
    expect(fake.bookings).toHaveLength(0);
  });

  it("lists my bookings and cancels one", async () => {
    renderApp();
    const dialog = await bookRoom("103");
    await within(dialog).findByText("You're booked!");
    await userEvent.click(within(dialog).getByRole("button", { name: "Done" }));

    await userEvent.click(screen.getByRole("button", { name: /my bookings/i }));
    const ticket = screen.getByRole("article", { name: `Booking ${fake.bookings[0].reference}` });
    expect(within(ticket).getByText("confirmed")).toBeInTheDocument();

    await userEvent.click(within(ticket).getByRole("button", { name: "Cancel booking" }));
    await userEvent.click(within(ticket).getByRole("button", { name: "Yes, cancel" }));

    expect(await within(ticket).findByText("cancelled")).toBeInTheDocument();
    expect(fake.bookings[0].status).toBe("cancelled");
    expect(screen.getByRole("status")).toHaveTextContent("Booking cancelled");
  });

  it("finds a booking by reference, case-insensitively", async () => {
    renderApp();
    const dialog = await bookRoom("301");
    await within(dialog).findByText("You're booked!");
    await userEvent.click(within(dialog).getByRole("button", { name: "Done" }));
    localStorage.clear();

    await userEvent.click(screen.getByRole("button", { name: /my bookings/i }));
    await userEvent.type(screen.getByLabelText("Booking reference"), fake.bookings[0].reference.toLowerCase());
    await userEvent.click(screen.getByRole("button", { name: "Find" }));

    expect(await screen.findAllByText(fake.bookings[0].reference)).not.toHaveLength(0);
    expect(screen.getAllByText(/Dec 8 – Dec 10/).length).toBeGreaterThan(0);
  });

  it("shows a clear message for an unknown reference", async () => {
    renderApp();
    await userEvent.click(screen.getByRole("button", { name: /my bookings/i }));
    expect(screen.getByText(/No bookings yet/)).toBeInTheDocument();

    await userEvent.type(screen.getByLabelText("Booking reference"), "ZZZZZZZZ");
    await userEvent.click(screen.getByRole("button", { name: "Find" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("booking not found");
  });

  it("shows an error with a retry button when the API is down", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => { throw new TypeError("Failed to fetch"); }));
    renderApp();
    expect(await screen.findByRole("alert")).toHaveTextContent("Cannot reach the server");
  });
});
