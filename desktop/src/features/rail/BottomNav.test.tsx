import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { entry, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchEntries } from "../agents/agentsSlice";
import { BottomNav } from "./BottomNav";

// window.matchMedia is undefined in jsdom. A phone stub makes useMediaQuery(PHONE_QUERY) true.
const originalMatchMedia = window.matchMedia;
const stubPhone = (phone: boolean): void => {
  window.matchMedia = ((query: string) => ({
    matches: phone,
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  })) as typeof window.matchMedia;
};

beforeEach(() => {
  stubPhone(true);
});

afterEach(() => {
  window.matchMedia = originalMatchMedia;
  document.documentElement.removeAttribute("data-has-bottom-nav");
});

describe("BottomNav", () => {
  it("renders nothing above the phone breakpoint", () => {
    stubPhone(false);
    renderWithStore(<BottomNav />, testStore());
    expect(screen.queryByRole("navigation", { name: "Sections" })).not.toBeInTheDocument();
  });

  it("has five slots: Inbox, Agents, Reviews, Loops and More", () => {
    renderWithStore(<BottomNav />, testStore());
    const bar = screen.getByRole("navigation", { name: "Sections" });
    const labels = within(bar)
      .getAllByRole("button")
      .map((b) => b.textContent);
    expect(labels).toEqual(["Inbox", "Agents", "Reviews", "Loops", "More"]);
  });

  it("marks the current section", () => {
    renderWithStore(<BottomNav />, testStore());
    expect(screen.getByRole("button", { name: "Agents" })).toHaveAttribute("aria-current", "page");
    expect(screen.getByRole("button", { name: "More" })).not.toHaveAttribute("aria-current");
  });

  it("badges Agents with how many need input", () => {
    const store = testStore();
    const entries = [entry({ key: "a", status: "needsInput" }), entry({ key: "b", status: "working" })];
    store.dispatch(fetchEntries.fulfilled({ entries, warnings: [] }, "req"));
    renderWithStore(<BottomNav />, store);
    expect(screen.getByRole("img", { name: "1 need input" })).toBeInTheDocument();
  });

  it("sets data-has-bottom-nav on the document on a phone", () => {
    renderWithStore(<BottomNav />, testStore());
    expect(document.documentElement).toHaveAttribute("data-has-bottom-nav");
  });

  it("opens the More sheet with the status values and the five other sections", async () => {
    const user = userEvent.setup();
    renderWithStore(<BottomNav />, testStore());
    await user.click(screen.getByRole("button", { name: "More" }));
    const sheet = screen.getByRole("dialog", { name: "More" });
    expect(within(sheet).getByRole("list", { name: "Status" })).toHaveTextContent("agents");
    for (const label of ["Repos", "Artifacts", "Wiki", "Stats", "Settings"]) {
      expect(within(sheet).getByRole("button", { name: label })).toBeInTheDocument();
    }
  });

  it("choosing Stats closes the sheet and marks More current", async () => {
    const user = userEvent.setup();
    const store = testStore();
    renderWithStore(<BottomNav />, store);
    await user.click(screen.getByRole("button", { name: "More" }));
    await user.click(within(screen.getByRole("dialog", { name: "More" })).getByRole("button", { name: "Stats" }));
    expect(store.getState().ui.section).toBe("stats");
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "More" })).not.toBeInTheDocument());
    expect(screen.getByRole("button", { name: "More" })).toHaveAttribute("aria-current", "page");
    expect(screen.getByRole("button", { name: "Agents" })).not.toHaveAttribute("aria-current");
  });

  it("chooses a bottom slot directly without opening More", async () => {
    const user = userEvent.setup();
    const store = testStore();
    renderWithStore(<BottomNav />, store);
    await user.click(screen.getByRole("button", { name: "Loops" }));
    expect(store.getState().ui.section).toBe("loops");
    expect(screen.queryByRole("dialog", { name: "More" })).not.toBeInTheDocument();
  });
});
