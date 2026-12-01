import { describe, expect, it, vi } from "vitest";
import { api, ApiError, searchQuery } from "./api";

function mockFetch(status: number, body?: unknown) {
  const fn = vi.fn(async () => new Response(body === undefined ? null : JSON.stringify(body), { status }));
  vi.stubGlobal("fetch", fn);
  return fn;
}

describe("api client", () => {
  it("builds the search query and leaves out an empty type", () => {
    expect(searchQuery({ from: "2026-12-10", to: "2026-12-12", guests: 2, type: "" }))
      .toBe("from=2026-12-10&to=2026-12-12&guests=2");
    expect(searchQuery({ from: "2026-12-10", to: "2026-12-12", guests: 1, type: "suite" }))
      .toBe("from=2026-12-10&to=2026-12-12&guests=1&type=suite");
  });

  it("calls the API through the /api prefix", async () => {
    const fetch = mockFetch(200, []);
    await api.availableRooms({ from: "2026-12-10", to: "2026-12-12", guests: 2, type: "" });
    expect(fetch).toHaveBeenCalledWith("/api/rooms/available?from=2026-12-10&to=2026-12-12&guests=2", expect.anything());
  });

  it("turns an error response into an ApiError with status and code", async () => {
    mockFetch(409, { error: { code: "room_unavailable", message: "This room was just booked." } });
    const err = await api.createBooking({
      room_id: 1, guest_name: "An", guest_email: "an@example.com", guests: 1, check_in: "2026-12-10", check_out: "2026-12-12",
    }).catch((e) => e);

    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 409, code: "room_unavailable", message: "This room was just booked." });
  });

  it("handles a non-JSON error body", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response("<html>Bad gateway</html>", { status: 502 })));
    await expect(api.getBooking("AAAAAAAA")).rejects.toMatchObject({ status: 502, message: "Request failed (502)" });
  });

  it("reports network failures clearly", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => { throw new TypeError("Failed to fetch"); }));
    await expect(api.getBooking("AAAAAAAA")).rejects.toMatchObject({ status: 0, code: "network_error" });
  });

  it("returns nothing for 204 No Content", async () => {
    const fetch = mockFetch(204);
    await expect(api.cancelBooking(" AAAAAAAA ")).resolves.toBeUndefined();
    expect(fetch).toHaveBeenCalledWith("/api/bookings/AAAAAAAA", expect.objectContaining({ method: "DELETE" }));
  });
});
