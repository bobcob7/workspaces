import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Stats } from "../../api";
import { fakeApi, statsSnapshot, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { StatsList } from "./StatsList";
import { StatsPane } from "./StatsPane";
import { statsPollInterval } from "./useStatsPolling";

const dayMs = 86_400_000;
const neverResolves = () => vi.fn(() => new Promise<Stats>(() => undefined));
/** The "Updated" line only data draws; the card titles also show as skeletons while loading. */
const loaded = (): Promise<HTMLElement> => screen.findByText(/^Updated /);

/** Runs one poll interval, as the Stats section's timer does. */
const pollOnce = async (): Promise<void> => {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(statsPollInterval);
  });
};

describe("StatsPane", () => {
  it("shows the System and Usage cards", async () => {
    renderWithStore(<StatsPane />, testStore());
    await loaded();
    expect(await screen.findByRole("heading", { name: "System" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Usage" })).toBeInTheDocument();
  });

  it("sets the CPU, memory and disk meters from the snapshot", async () => {
    renderWithStore(<StatsPane />, testStore());
    expect(await screen.findByRole("meter", { name: "CPU" })).toHaveAttribute("aria-valuenow", "13");
    expect(screen.getByRole("meter", { name: "Memory" })).toHaveAttribute("aria-valuenow", "63");
    expect(screen.getByRole("meter", { name: "Disk" })).toHaveAttribute("aria-valuenow", "40");
  });

  it("shows the usage totals and agent time", async () => {
    renderWithStore(<StatsPane />, testStore());
    expect(await screen.findByText("2 h 23 min")).toBeInTheDocument();
    expect(screen.getByText("$17.70")).toBeInTheDocument();
    expect(screen.getByText("Estimated at API rates.")).toBeInTheDocument();
  });

  it("asks for the last 7 days when Last 7 days is chosen", async () => {
    const api = fakeApi();
    renderWithStore(
      <>
        <StatsList />
        <StatsPane />
      </>,
      testStore({ api }),
    );
    await screen.findByRole("heading", { name: "System" });
    const before = Date.now();
    await userEvent.click(screen.getByRole("option", { name: "Last 7 days" }));
    await waitFor(() => expect(api.statsGet).toHaveBeenCalledTimes(2));
    const sinceMs = vi.mocked(api.statsGet).mock.calls[1]?.[0];
    expect(sinceMs).toBeGreaterThanOrEqual(before - 7 * dayMs);
    expect(sinceMs).toBeLessThanOrEqual(Date.now() - 7 * dayMs);
  });

  it("shows the error when there is no data", async () => {
    const api = fakeApi({ statsGet: vi.fn(() => Promise.reject(new Error("stats failed"))) });
    renderWithStore(<StatsPane />, testStore({ api }));
    expect(await screen.findByRole("alert")).toHaveTextContent("stats failed");
    expect(screen.getByText("Couldn't load stats")).toBeInTheDocument();
  });

  it("retries the window from the error's Retry button", async () => {
    const statsGet = vi.fn(() => Promise.reject(new Error("stats failed")));
    renderWithStore(<StatsPane />, testStore({ api: fakeApi({ statsGet }) }));
    await screen.findByRole("alert");
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(statsGet).toHaveBeenCalledTimes(2));
  });

  it("shows a skeleton in each card on the first load, not a Loading line", async () => {
    renderWithStore(<StatsPane />, testStore({ api: fakeApi({ statsGet: neverResolves() }) }));
    const loading = await screen.findAllByRole("status", { name: /^Loading / });
    expect(loading.map((element) => element.getAttribute("aria-label"))).toEqual([
      "Loading System",
      "Loading Usage",
      "Loading Usage by model",
      "Loading Tokens by kind",
      "Loading Lines by language",
      "Loading Productivity by model and language",
    ]);
    expect(screen.queryByText("Loading…")).not.toBeInTheDocument();
  });

  it("says no usage yet and keeps the cards when the window has no requests", async () => {
    const snapshot = statsSnapshot();
    const api = fakeApi({
      statsGet: vi.fn(async () => statsSnapshot({ usage: { ...snapshot.usage, totals: { ...snapshot.usage.totals, requests: 0 } } })),
    });
    renderWithStore(<StatsPane />, testStore({ api }));
    expect(await screen.findByRole("heading", { name: "No usage yet" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "System" })).toBeInTheDocument();
  });

  it("keeps the data and warns after three failed polls, then retries on Retry now", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let calls = 0;
      const statsGet = vi.fn(async (): Promise<Stats> => {
        calls += 1;
        if (calls === 1) {
          return statsSnapshot();
        }
        throw new Error("offline");
      });
      renderWithStore(<StatsPane />, testStore({ api: fakeApi({ statsGet }) }));
      await loaded();

      await pollOnce();
      await pollOnce();
      expect(statsGet).toHaveBeenCalledTimes(3);
      expect(screen.queryByText(/Couldn't refresh since/)).not.toBeInTheDocument();
      expect(screen.getByRole("heading", { name: "System" })).toBeInTheDocument();

      await pollOnce();
      const banner = await screen.findByRole("status");
      expect(banner).toHaveTextContent(/Couldn't refresh since \d\d:\d\d\. Retrying\./);
      expect(screen.getByRole("heading", { name: "System" })).toBeInTheDocument();

      const callsBeforeRetry = statsGet.mock.calls.length;
      await userEvent.click(within(banner).getByRole("button", { name: "Retry now" }), {
        advanceTimers: vi.advanceTimersByTime,
      });
      expect(statsGet.mock.calls.length).toBe(callsBeforeRetry + 1);
    } finally {
      vi.useRealTimers();
    }
  });

  it("does not say no usage yet when the window has requests", async () => {
    renderWithStore(<StatsPane />, testStore());
    await loaded();
    expect(screen.queryByRole("heading", { name: "No usage yet" })).not.toBeInTheDocument();
  });
});
