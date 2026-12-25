import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { PHONE_QUERY } from "./styles/breakpoints";
import { cachedRepo, entry, fakeApi, testStore } from "./test/fixtures";
import { renderWithStore } from "./test/render";

vi.mock("@tauri-apps/api/core", () => ({
  invoke: vi.fn(async () => []),
  Channel: class {},
}));

/** Makes every media query match only the phone query. Returns the function that puts matchMedia back. */
const stubPhone = (): (() => void) => {
  const original = window.matchMedia;
  window.matchMedia = ((query: string) => ({
    matches: query === PHONE_QUERY,
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  })) as typeof window.matchMedia;
  return () => {
    window.matchMedia = original;
  };
};

describe("App", () => {
  let restore: () => void = () => undefined;

  beforeEach(() => {
    window.localStorage.clear();
  });

  afterEach(() => {
    restore();
    restore = () => undefined;
  });

  it("follows the tray menu's agent choices", () => {
    const api = fakeApi();
    renderWithStore(<App />, testStore({ api }));
    expect(api.onTraySelect).toHaveBeenCalledTimes(1);
  });

  it("starts polling the environments on mount", () => {
    const api = fakeApi();
    renderWithStore(<App />, testStore({ api }));
    expect(api.environmentsList).toHaveBeenCalledTimes(1);
  });

  it("shows the Inbox's list and pane when Inbox is chosen", async () => {
    renderWithStore(<App />, testStore());
    await userEvent.click(screen.getByRole("button", { name: "Inbox" }));
    expect(await screen.findByRole("heading", { name: "Nothing in the inbox" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Nothing selected" })).toBeInTheDocument();
  });

  it("opens on Agents with its actions", () => {
    renderWithStore(<App />, testStore());
    expect(screen.getByRole("button", { name: "Restore stopped agents" })).toBeInTheDocument();
  });

  it("shows the Repos section's actions and list when Repos is chosen", async () => {
    const api = fakeApi({ cacheList: vi.fn(async () => ({ repos: [cachedRepo()], warnings: [] })) });
    renderWithStore(<App />, testStore({ api }));
    await userEvent.click(screen.getByRole("button", { name: "Repos" }));
    expect(await screen.findByText("buff-bear")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Fetch all" })).toBeInTheDocument();
  });

  it("keeps the selected repo when switching sections and back", async () => {
    const api = fakeApi({ cacheList: vi.fn(async () => ({ repos: [cachedRepo()], warnings: [] })) });
    const store = testStore({ api });
    renderWithStore(<App />, store);
    await userEvent.click(screen.getByRole("button", { name: "Repos" }));
    await userEvent.click(await screen.findByRole("option", { name: /buff-bear/ }));
    await userEvent.click(screen.getByRole("button", { name: "Agents" }));
    await userEvent.click(screen.getByRole("button", { name: "Repos" }));
    expect(await screen.findByRole("heading", { level: 1 })).toHaveTextContent("github.com/bobcob7/buff-bear");
  });

  it("shows the Reviews section's actions and pull requests when Reviews is chosen", async () => {
    renderWithStore(<App />, testStore());
    await userEvent.click(screen.getByRole("button", { name: /^Reviews/ }));
    expect(await screen.findByText("#42 Add rate limiting to login")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "More actions" }));
    expect(screen.getByRole("menuitem", { name: "Watched repos…" })).toBeInTheDocument();
  });

  it("shows the stats bar under the Agents section", () => {
    renderWithStore(<App />, testStore());
    expect(screen.getByRole("contentinfo", { name: "Stats" })).toBeInTheDocument();
  });

  it("shows today's stats when the Stats rail button is chosen", async () => {
    renderWithStore(<App />, testStore());
    await userEvent.click(screen.getByRole("button", { name: "Stats" }));
    expect(await screen.findByRole("heading", { name: "Today" })).toBeInTheDocument();
  });

  it("shows one pane at a time on a narrow screen", async () => {
    restore = stubPhone();
    const api = fakeApi({ listEntries: vi.fn(async () => ({ entries: [entry()], warnings: [] })) });
    const { container } = renderWithStore(<App />, testStore({ api }));
    const body = (): Element | null => container.querySelector("[data-narrow-pane]");
    expect(body()).toHaveAttribute("data-narrow-pane", "list");
    await userEvent.click(await screen.findByRole("treeitem", { name: /fix-login/ }));
    expect(body()).toHaveAttribute("data-narrow-pane", "detail");
    await userEvent.click(screen.getByRole("button", { name: "Back" }));
    expect(body()).toHaveAttribute("data-narrow-pane", "list");
  });

  it("starts a skip link as the first tab stop that moves focus to the main pane", async () => {
    renderWithStore(<App />, testStore());
    const skip = screen.getByRole("link", { name: "Skip to content" });
    await userEvent.tab();
    expect(skip).toHaveFocus();
    await userEvent.click(skip);
    expect(screen.getByRole("main")).toHaveFocus();
  });

  it("resizes the list with the keyboard and keeps the size under one shared key", async () => {
    renderWithStore(<App />, testStore());
    const splitter = screen.getByRole("separator", { name: "Resize list" });
    const before = Number(splitter.getAttribute("aria-valuenow"));
    splitter.focus();
    await userEvent.keyboard("{ArrowRight}");
    expect(splitter).toHaveAttribute("aria-valuenow", String(before + 16));
    await waitFor(() => expect(window.localStorage.getItem("ws.layout.listWidth")).toBe(String(before + 16)));
  });

  it("keeps one list width across sections", async () => {
    renderWithStore(<App />, testStore());
    const splitter = screen.getByRole("separator", { name: "Resize list" });
    const defaultWidth = Number(splitter.getAttribute("aria-valuenow"));
    splitter.focus();
    await userEvent.keyboard("{ArrowRight}");
    await waitFor(() => expect(window.localStorage.getItem("ws.layout.listWidth")).not.toBeNull());
    await userEvent.click(screen.getByRole("button", { name: "Repos" }));
    expect(screen.getByRole("separator", { name: "Resize list" })).toHaveAttribute("aria-valuenow", String(defaultWidth + 16));
  });

  it("shows the attention count as 'N need input'", async () => {
    const api = fakeApi({
      listEntries: vi.fn(async () => ({ entries: [entry({ status: "needsInput" })], warnings: [] })),
    });
    renderWithStore(<App />, testStore({ api }));
    expect((await screen.findByText("need input")).parentElement).toHaveTextContent("1 need input");
    expect(screen.queryByText(/waiting for you/)).not.toBeInTheDocument();
  });

  it("shows each warning in its own banner", async () => {
    const api = fakeApi({
      listEntries: vi.fn(async () => ({ entries: [], warnings: ["first warning", "second warning"] })),
    });
    renderWithStore(<App />, testStore({ api }));
    const first = await screen.findByText("first warning");
    const second = screen.getByText("second warning");
    const firstBanner = first.closest('[role="status"]');
    expect(firstBanner).not.toBeNull();
    expect(second.closest('[role="status"]')).not.toBe(firstBanner);
  });

  it("has no list splitter on a phone", () => {
    restore = stubPhone();
    renderWithStore(<App />, testStore());
    expect(screen.queryByRole("separator", { name: "Resize list" })).not.toBeInTheDocument();
  });

  it("shows the shell's Back on a phone detail pane, and none on desktop", async () => {
    const api = fakeApi({ listEntries: vi.fn(async () => ({ entries: [entry()], warnings: [] })) });
    const { unmount } = renderWithStore(<App />, testStore({ api }));
    await userEvent.click(await screen.findByRole("treeitem", { name: /fix-login/ }));
    expect(screen.queryByRole("button", { name: "Back" })).not.toBeInTheDocument();
    unmount();
    restore = stubPhone();
    renderWithStore(<App />, testStore({ api }));
    await userEvent.click(await screen.findByRole("treeitem", { name: /fix-login/ }));
    expect(screen.getByRole("button", { name: "Back" })).toBeInTheDocument();
  });
});
