import { fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { entry, feedItem, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchEntries } from "../agents/agentsSlice";
import { fetchFeed } from "../inbox/inboxSlice";
import { fetchReviews } from "../reviews/reviewsSlice";
import { pullRequest, reviewsView } from "../../test/fixtures";
import { Rail, shortcutSection } from "./Rail";

const setPlatform = (platform: string): void => {
  Object.defineProperty(window.navigator, "platform", { value: platform, configurable: true });
};

const key = (k: string, mods: Partial<KeyboardEvent> = {}) => ({
  key: k,
  metaKey: false,
  altKey: false,
  shiftKey: false,
  ctrlKey: false,
  ...mods,
});

beforeEach(() => {
  setPlatform("Linux x86_64");
});

afterEach(() => {
  setPlatform("");
});

describe("Rail", () => {
  it("shows every section, Stats before Settings", () => {
    renderWithStore(<Rail />, testStore());
    const labels = screen.getAllByRole("button").map((b) => b.textContent);
    expect(labels).toEqual(["Inbox", "Agents", "Repos", "Reviews", "Loops", "Artifacts", "Wiki", "Stats", "Settings"]);
  });

  it("marks the current section", () => {
    renderWithStore(<Rail />, testStore());
    expect(screen.getByRole("button", { name: "Agents" })).toHaveAttribute("aria-current", "page");
  });

  it("chooses a section when clicked", async () => {
    const store = testStore();
    renderWithStore(<Rail />, store);
    await userEvent.click(screen.getByRole("button", { name: "Repos" }));
    expect(store.getState().ui.section).toBe("repos");
  });

  it("badges Agents with how many need input", () => {
    const store = testStore();
    const entries = [entry({ key: "a", status: "needsInput" }), entry({ key: "b", status: "working" })];
    store.dispatch(fetchEntries.fulfilled({ entries, warnings: [] }, "req"));
    renderWithStore(<Rail />, store);
    expect(screen.getByRole("button", { name: "Agents, 1 need input" })).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "1 need input" })).toBeInTheDocument();
  });

  it("badges Inbox with the open items that aren't quiet", () => {
    const store = testStore();
    const items = [feedItem({ id: "a" }), feedItem({ id: "b", quiet: true }), feedItem({ id: "c", open: false })];
    store.dispatch(fetchFeed.fulfilled({ status: "ready", items }, "req"));
    renderWithStore(<Rail />, store);
    expect(screen.getByRole("button", { name: "Inbox, 1 open item" })).toBeInTheDocument();
  });

  it("badges Reviews with the pull requests to review", () => {
    const store = testStore();
    store.dispatch(fetchReviews.fulfilled(reviewsView({ prs: [pullRequest(), pullRequest({ key: "b" })] }), "req"));
    renderWithStore(<Rail />, store);
    expect(screen.getByRole("button", { name: "Reviews, 2 to review" })).toBeInTheDocument();
  });

  it("chooses Reviews on Ctrl+3 on Linux", () => {
    const store = testStore();
    renderWithStore(<Rail />, store);
    fireEvent.keyDown(window, key("3", { ctrlKey: true }));
    expect(store.getState().ui.section).toBe("reviews");
  });

  it("chooses Reviews on ⌘3 on macOS", () => {
    setPlatform("MacIntel");
    const store = testStore();
    renderWithStore(<Rail />, store);
    fireEvent.keyDown(window, key("3", { metaKey: true }));
    expect(store.getState().ui.section).toBe("reviews");
  });

  it("does nothing on Ctrl+3 on macOS", () => {
    setPlatform("MacIntel");
    const store = testStore();
    renderWithStore(<Rail />, store);
    fireEvent.keyDown(window, key("3", { ctrlKey: true }));
    expect(store.getState().ui.section).toBe("agents");
  });

  it("chooses Loops on Ctrl+4", () => {
    const store = testStore();
    renderWithStore(<Rail />, store);
    fireEvent.keyDown(window, key("4", { ctrlKey: true }));
    expect(store.getState().ui.section).toBe("loops");
  });

  it("chooses Stats on Ctrl+7 and Settings on Ctrl+8", () => {
    const store = testStore();
    renderWithStore(<Rail />, store);
    fireEvent.keyDown(window, key("7", { ctrlKey: true }));
    expect(store.getState().ui.section).toBe("stats");
    fireEvent.keyDown(window, key("8", { ctrlKey: true }));
    expect(store.getState().ui.section).toBe("settings");
  });

  it("shows the section's Mod key in its tooltip", async () => {
    renderWithStore(<Rail />, testStore());
    await userEvent.hover(screen.getByRole("button", { name: "Reviews" }));
    const tip = await screen.findByRole("tooltip");
    expect(tip).toHaveTextContent("Reviews");
    expect(tip).toHaveTextContent("Ctrl");
    expect(tip).toHaveTextContent("3");
  });
});

describe("shortcutSection", () => {
  it("maps Ctrl+1 to Agents on Linux", () => {
    expect(shortcutSection(key("1", { ctrlKey: true }))).toBe("agents");
  });

  it("maps Ctrl+3 to Reviews on Linux", () => {
    expect(shortcutSection(key("3", { ctrlKey: true }))).toBe("reviews");
  });

  it("maps ⌘3 to Reviews on macOS", () => {
    setPlatform("MacIntel");
    expect(shortcutSection(key("3", { metaKey: true }))).toBe("reviews");
  });

  it("maps Ctrl+9 to Inbox, first in the rail", () => {
    expect(shortcutSection(key("9", { ctrlKey: true }))).toBe("inbox");
  });

  it("ignores 0", () => {
    expect(shortcutSection(key("0", { ctrlKey: true }))).toBeNull();
  });

  it("ignores the digit without the Mod key", () => {
    expect(shortcutSection(key("2"))).toBeNull();
  });

  it("ignores Mod with another modifier", () => {
    expect(shortcutSection(key("2", { ctrlKey: true, shiftKey: true }))).toBeNull();
  });
});
