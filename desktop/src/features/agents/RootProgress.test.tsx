import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Entry } from "../../api";
import { entry, fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchEntries } from "./agentsSlice";
import { RootProgress } from "./RootProgress";

const rollup = { total: 12, done: 3, fraction: 0.25, retained: 0 };
const root = entry({ key: "root", workspaceId: "root", name: "fix-login", rollup });
const child = (overrides: Partial<Entry>): Entry => entry({ key: "t1", workspaceId: "t1", name: "t1-impl", parentId: "root", ...overrides });

const loadedWith = (entries: readonly Entry[]): ReturnType<typeof testStore> => {
  const store = testStore();
  store.dispatch(fetchEntries.fulfilled({ entries, warnings: [] }, "req"));
  return store;
};

describe("RootProgress", () => {
  it("shows one overall bar with the steps of the workspace and its children", () => {
    renderWithStore(<RootProgress entry={root} />, loadedWith([root]));
    const bar = screen.getByRole("progressbar", { name: "fix-login progress" });
    expect(bar).toHaveAttribute("aria-valuenow", "3");
    expect(bar).toHaveAttribute("aria-valuemax", "12");
    expect(screen.getByText("3 of 12 steps")).toBeVisible();
  });

  it("shows the note of the most recently updated descendant", () => {
    const newer = child({ key: "t1", progress: { name: "token bucket", total: 3, done: 1, note: "tests", updatedAt: "2026-11-22T21:00:00Z" } });
    const older = child({ key: "t2", workspaceId: "t2", name: "t2-impl", progress: { name: "login", total: 2, done: 0, note: "lint", updatedAt: "2026-11-22T19:00:00Z" } });
    renderWithStore(<RootProgress entry={root} />, loadedWith([root, newer, older]));
    expect(screen.getByText("tests")).toBeVisible();
    expect(screen.queryByText("lint")).not.toBeInTheDocument();
  });

  it("draws a failed workspace's bar in the danger tone", () => {
    const failed = { ...root, result: "FAIL" };
    renderWithStore(<RootProgress entry={failed} />, loadedWith([failed]));
    expect(screen.getByRole("progressbar", { name: "fix-login progress" })).toHaveAttribute("data-tone", "danger");
  });

  it("renders nothing for a workspace that started others", () => {
    const nested = entry({ key: "t1", workspaceId: "t1", name: "t1-impl", parentId: "root", rollup });
    const { container } = renderWithStore(<RootProgress entry={nested} />, loadedWith([nested]));
    expect(container).toBeEmptyDOMElement();
  });

  it("renders nothing for a workspace started on another environment", () => {
    const remote = entry({ key: "ip-win", workspaceId: "ip-win", name: "ip-win", environment: "win-rig", scopeParent: { environment: "local", workspaceId: "plan-scope" }, rollup });
    const { container } = renderWithStore(<RootProgress entry={remote} />, loadedWith([remote]));
    expect(container).toBeEmptyDOMElement();
  });

  it("renders nothing without a rollup", () => {
    const { container } = renderWithStore(<RootProgress entry={entry({ key: "solo", workspaceId: "solo", name: "solo" })} />, loadedWith([]));
    expect(container).toBeEmptyDOMElement();
  });

  it("shows no removed-agents line when no removed steps are kept", () => {
    renderWithStore(<RootProgress entry={root} />, loadedWith([root]));
    expect(screen.queryByText(/from removed agents/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Forget" })).not.toBeInTheDocument();
  });

  it("offers an enabled Forget for a local workspace with removed steps", () => {
    const withRemoved = entry({ key: "root", workspaceId: "root", name: "fix-login", rollup: { total: 16, done: 7, fraction: 7 / 16, retained: 4 } });
    renderWithStore(<RootProgress entry={withRemoved} />, loadedWith([withRemoved]));
    expect(screen.getByText("Includes 4 steps from removed agents")).toBeVisible();
    expect(screen.getByRole("button", { name: "Forget" })).toBeEnabled();
  });

  it("says step in the singular for one removed step", () => {
    const one = entry({ key: "root", workspaceId: "root", name: "fix-login", rollup: { total: 4, done: 1, fraction: 0.25, retained: 1 } });
    renderWithStore(<RootProgress entry={one} />, loadedWith([one]));
    expect(screen.getByText("Includes 1 step from removed agents")).toBeVisible();
  });

  it("disables Forget with the reason for a workspace on another machine", () => {
    const remote = entry({ key: "root", workspaceId: "root", name: "fix-login", environment: "linux-server", rollup: { total: 16, done: 7, fraction: 7 / 16, retained: 4 } });
    renderWithStore(<RootProgress entry={remote} />, loadedWith([remote]));
    expect(screen.getByRole("button", { name: "Forget" })).toBeDisabled();
    expect(screen.getByText("Only for agents on this machine")).toBeVisible();
  });

  it("forgets the removed steps of the workspace when Forget is clicked", async () => {
    const withRemoved = entry({ key: "root", workspaceId: "root", name: "fix-login", rollup: { total: 16, done: 7, fraction: 7 / 16, retained: 4 } });
    const api = fakeApi({ resetProgress: vi.fn(async (id: string) => ({ id, reset: { own: false, forgotten: 1 } })) });
    const store = testStore({ api });
    store.dispatch(fetchEntries.fulfilled({ entries: [withRemoved], warnings: [] }, "req"));
    renderWithStore(<RootProgress entry={withRemoved} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Forget" }));
    expect(api.resetProgress).toHaveBeenCalledWith("root", "local");
  });

  it("renders nothing, Forget row included, for a rollup with no steps", () => {
    const empty = entry({ key: "root", workspaceId: "root", name: "fix-login", rollup: { total: 0, done: 0, fraction: 0, retained: 0 } });
    const { container } = renderWithStore(<RootProgress entry={empty} />, loadedWith([empty]));
    expect(container).toBeEmptyDOMElement();
  });
});
