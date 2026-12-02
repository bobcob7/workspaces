import { screen, waitFor, renderHook } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { Provider } from "react-redux";
import { describe, expect, it, vi } from "vitest";
import type { Stats } from "../../api";
import { entry, fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchEntries } from "../agents/agentsSlice";
import { StatsBar, useStatusValues } from "./StatsBar";
import { fetchStats } from "./statsSlice";

const workspaceEntries = () => [
  entry({ key: "a", status: "working" }),
  entry({ key: "b", status: "needsInput" }),
  entry({ key: "c", status: "done" }),
  entry({ key: "d", kind: "shell", workspaceId: null }),
];

const neverResolves = () => vi.fn(() => new Promise<Stats>(() => undefined));

describe("StatsBar", () => {
  it("counts the active agents out of all agents", () => {
    const store = testStore({ api: fakeApi({ statsGet: neverResolves() }) });
    store.dispatch(fetchEntries.fulfilled({ entries: workspaceEntries(), warnings: [] }, "req"));
    renderWithStore(<StatsBar />, store);
    expect(screen.getByText("2 / 3 agents")).toBeInTheDocument();
  });

  it("shows dashes for the numbers before the first stats arrive", () => {
    renderWithStore(<StatsBar />, testStore({ api: fakeApi({ statsGet: neverResolves() }) }));
    expect(screen.getByText("— tokens")).toBeInTheDocument();
    expect(screen.getByText("cache —")).toBeInTheDocument();
    expect(screen.getByText("CPU —")).toBeInTheDocument();
  });

  it("shows tokens, cache hit, host load and cost from today's stats", async () => {
    renderWithStore(<StatsBar />, testStore());
    expect(await screen.findByText("3.4M tokens")).toBeInTheDocument();
    expect(screen.getByText("cache 88%")).toBeInTheDocument();
    expect(screen.getByText("$17.70 (est.)")).toBeInTheDocument();
    expect(screen.getByText("CPU 13%")).toBeInTheDocument();
    expect(screen.getByText("RAM 63%")).toBeInTheDocument();
    expect(screen.getByText("disk 40%")).toBeInTheDocument();
  });

  it("marks the cost as an estimate in visible text, not a tooltip", async () => {
    renderWithStore(<StatsBar />, testStore());
    const cost = await screen.findByText("$17.70 (est.)");
    expect(cost).not.toHaveAttribute("title");
  });

  it("marks the cost and host load as wide items that hide on a phone", async () => {
    renderWithStore(<StatsBar />, testStore());
    await screen.findByText("$17.70 (est.)");
    for (const text of ["$17.70 (est.)", "CPU 13%", "RAM 63%", "disk 40%"]) {
      expect(screen.getByText(text)).toHaveAttribute("data-wide");
    }
  });

  it("keeps the agent, token and cache items on a phone", async () => {
    const store = testStore();
    store.dispatch(fetchEntries.fulfilled({ entries: workspaceEntries(), warnings: [] }, "req"));
    renderWithStore(<StatsBar />, store);
    await screen.findByText("3.4M tokens");
    expect(screen.getByText("2 / 3 agents")).not.toHaveAttribute("data-wide");
    expect(screen.getByText("3.4M tokens")).not.toHaveAttribute("data-wide");
    expect(screen.getByText("cache 88%")).not.toHaveAttribute("data-wide");
  });

  it("opens the Stats section from Open stats", async () => {
    const store = testStore();
    renderWithStore(<StatsBar />, store);
    await userEvent.click(screen.getByRole("button", { name: "Open stats" }));
    expect(store.getState().ui.section).toBe("stats");
  });

  it("returns the status values in bar order, with the cost marked as an estimate", async () => {
    const store = testStore();
    store.dispatch(fetchEntries.fulfilled({ entries: workspaceEntries(), warnings: [] }, "req"));
    await store.dispatch(fetchStats({ window: "today", sinceMs: null }));
    const wrapper = ({ children }: { readonly children: ReactNode }) => <Provider store={store}>{children}</Provider>;
    const { result } = renderHook(() => useStatusValues(), { wrapper });
    await waitFor(() => expect(result.current[1]?.value).toBe("3.4M tokens"));
    expect(result.current.map((item) => [item.label, item.value])).toEqual([
      ["Workspaces", "2 / 3 agents"],
      ["Tokens", "3.4M tokens"],
      ["Cache", "cache 88%"],
      ["Cost", "$17.70 (est.)"],
      ["CPU", "CPU 13%"],
      ["RAM", "RAM 63%"],
      ["Disk", "disk 40%"],
    ]);
  });
});
