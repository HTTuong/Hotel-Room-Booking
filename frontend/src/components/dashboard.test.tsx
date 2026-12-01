import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ADMIN_TOKEN, installFakeApi, type FakeApi } from "../test/fakeApi";
import { DailyOccupancyChart, RoomOccupancyChart } from "./Charts";
import { Dashboard } from "./Dashboard";
import { ThemeToggle } from "./ThemeToggle";

let fake: FakeApi;
beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-12-01T09:00:00Z"));
  fake = installFakeApi();
  sessionStorage.clear();
});
afterEach(() => vi.useRealTimers());

async function signIn(token: string) {
  await userEvent.type(screen.getByLabelText("Admin token"), token);
  await userEvent.click(screen.getByRole("button", { name: "Open dashboard" }));
}

describe("Dashboard", () => {
  it("asks for a token and rejects a wrong one", async () => {
    render(<Dashboard />);
    await signIn("wrong");
    expect(await screen.findByRole("alert")).toHaveTextContent("A valid admin token is required.");
    expect(screen.getByLabelText("Admin token")).toBeInTheDocument();
    expect(sessionStorage.getItem("hotel-booking:admin-token")).toBeNull();
  });

  it("shows KPIs, charts and arrivals with the right token", async () => {
    render(<Dashboard />);
    await signIn(ADMIN_TOKEN);

    const kpis = await screen.findByRole("region", { name: "Key figures" });
    expect(within(kpis).getByText("25%")).toBeInTheDocument();
    expect(within(kpis).getByText("$270")).toBeInTheDocument();
    expect(within(kpis).getByText("1 cancelled")).toBeInTheDocument();
    expect(screen.getAllByTestId("daily-column")).toHaveLength(30);
    expect(screen.getByText("Mai Le")).toBeInTheDocument();

    const call = fake.calls.at(-1)!;
    expect(call.path).toBe("/admin/stats?from=2026-12-01&to=2026-12-31");
    expect(sessionStorage.getItem("hotel-booking:admin-token")).toBe(ADMIN_TOKEN);
  });

  it("switches the time range", async () => {
    render(<Dashboard />);
    await signIn(ADMIN_TOKEN);
    await screen.findByRole("region", { name: "Key figures" });

    await userEvent.click(screen.getByRole("button", { name: "Next 7 days" }));
    expect(await screen.findByText(/Dec 1 – Dec 8/)).toBeInTheDocument();
    expect(screen.getAllByTestId("daily-column")).toHaveLength(7);
    expect(screen.getByRole("button", { name: "Next 7 days" })).toHaveAttribute("aria-pressed", "true");
  });

  it("remembers the token for the session and signs out", async () => {
    sessionStorage.setItem("hotel-booking:admin-token", ADMIN_TOKEN);
    render(<Dashboard />);
    await screen.findByRole("region", { name: "Key figures" });

    await userEvent.click(screen.getByRole("button", { name: "Sign out" }));
    expect(screen.getByLabelText("Admin token")).toBeInTheDocument();
    expect(sessionStorage.getItem("hotel-booking:admin-token")).toBeNull();
  });
});

describe("Charts", () => {
  it("shows a tooltip for the hovered night", () => {
    const data = [
      { date: "2026-12-10", rooms_booked: 2 },
      { date: "2026-12-11", rooms_booked: 5 },
    ];
    render(<DailyOccupancyChart data={data} rooms={10} />);
    const [, second] = screen.getAllByTestId("daily-column");
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();

    fireEvent.mouseEnter(second);
    expect(screen.getByRole("tooltip")).toHaveTextContent("Fri, Dec 11, 2026");
    expect(screen.getByRole("tooltip")).toHaveTextContent("5 of 10 rooms · 50%");
    expect(second.querySelector(".column")).toHaveStyle({ height: "50%" });
  });

  it("has a table view of the same data", async () => {
    render(<DailyOccupancyChart data={[{ date: "2026-12-10", rooms_booked: 2 }]} rooms={10} />);
    await userEvent.click(screen.getByText("View as table"));
    expect(screen.getByRole("cell", { name: "2 / 10" })).toBeInTheDocument();
  });

  it("sorts rooms by occupancy, highest first", () => {
    render(<RoomOccupancyChart nights={10} data={[
      { room_id: 1, number: "101", type: "single", nights_booked: 2, occupancy: 0.2, revenue_cents: 0 },
      { room_id: 2, number: "102", type: "double", nights_booked: 9, occupancy: 0.9, revenue_cents: 0 },
    ]} />);
    const rows = screen.getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("102");
    expect(rows[0]).toHaveTextContent("90%");
    expect(rows[1]).toHaveTextContent("101");
  });
});

describe("ThemeToggle", () => {
  it("switches theme and remembers it", async () => {
    localStorage.setItem("hotel-booking:theme", "light");
    render(<ThemeToggle />);
    expect(document.documentElement.dataset.theme).toBe("light");

    await userEvent.click(screen.getByRole("button", { name: "Switch to dark mode" }));
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(localStorage.getItem("hotel-booking:theme")).toBe("dark");
    expect(screen.getByRole("button", { name: "Switch to light mode" })).toBeInTheDocument();
  });
});
