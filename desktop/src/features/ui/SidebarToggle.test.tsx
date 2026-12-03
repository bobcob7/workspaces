import { fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { isSidebarShortcut, SidebarToggle } from "./SidebarToggle";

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
  localStorage.clear();
  setPlatform("Linux x86_64");
});

afterEach(() => {
  setPlatform("");
});

describe("SidebarToggle", () => {
  it("is expanded by default", () => {
    renderWithStore(<SidebarToggle />, testStore());
    expect(screen.getByRole("button", { name: "Collapse list" })).toHaveAttribute("aria-expanded", "true");
  });

  it("collapses the list when clicked", async () => {
    const store = testStore();
    renderWithStore(<SidebarToggle />, store);
    await userEvent.click(screen.getByRole("button", { name: "Collapse list" }));
    expect(store.getState().ui.sidebarCollapsed).toBe(true);
  });

  it("flips aria-expanded and the label when collapsed", async () => {
    renderWithStore(<SidebarToggle />, testStore());
    await userEvent.click(screen.getByRole("button", { name: "Collapse list" }));
    const button = screen.getByRole("button", { name: "Expand list" });
    expect(button).toHaveAttribute("aria-expanded", "false");
  });

  it("expands the list again when clicked while collapsed", async () => {
    const store = testStore();
    renderWithStore(<SidebarToggle />, store);
    await userEvent.click(screen.getByRole("button", { name: "Collapse list" }));
    await userEvent.click(screen.getByRole("button", { name: "Expand list" }));
    expect(store.getState().ui.sidebarCollapsed).toBe(false);
  });

  it("saves the collapsed state to localStorage", async () => {
    renderWithStore(<SidebarToggle />, testStore());
    await userEvent.click(screen.getByRole("button", { name: "Collapse list" }));
    expect(window.localStorage.getItem("ws.sidebarCollapsed")).toBe("true");
  });

  it("shows the Mod+B key in its tooltip", async () => {
    renderWithStore(<SidebarToggle />, testStore());
    await userEvent.hover(screen.getByRole("button", { name: "Collapse list" }));
    const tip = await screen.findByRole("tooltip");
    expect(tip).toHaveTextContent("Collapse list");
    expect(tip).toHaveTextContent("Ctrl");
    expect(tip).toHaveTextContent("B");
  });

  it("toggles with Ctrl+B outside text inputs on Linux", () => {
    const store = testStore();
    renderWithStore(<SidebarToggle />, store);
    fireEvent.keyDown(document.body, key("b", { ctrlKey: true }));
    expect(store.getState().ui.sidebarCollapsed).toBe(true);
  });

  it("ignores Ctrl+B while typing in a text input", () => {
    const store = testStore();
    renderWithStore(
      <>
        <SidebarToggle />
        <input aria-label="Search" />
      </>,
      store,
    );
    fireEvent.keyDown(screen.getByRole("textbox", { name: "Search" }), key("b", { ctrlKey: true }));
    expect(store.getState().ui.sidebarCollapsed).toBe(false);
  });

  it("ignores Ctrl+B inside the terminal", () => {
    const store = testStore();
    renderWithStore(
      <>
        <SidebarToggle />
        <div className="xterm">
          <span>terminal</span>
        </div>
      </>,
      store,
    );
    fireEvent.keyDown(screen.getByText("terminal"), key("b", { ctrlKey: true }));
    expect(store.getState().ui.sidebarCollapsed).toBe(false);
  });
});

describe("isSidebarShortcut", () => {
  it("matches Ctrl+B on Linux", () => {
    expect(isSidebarShortcut(key("b", { ctrlKey: true }))).toBe(true);
  });

  it("matches ⌘+B on macOS and not Ctrl+B", () => {
    setPlatform("MacIntel");
    expect(isSidebarShortcut(key("b", { metaKey: true }))).toBe(true);
    expect(isSidebarShortcut(key("b", { ctrlKey: true }))).toBe(false);
  });

  it("matches uppercase B", () => {
    expect(isSidebarShortcut(key("B", { ctrlKey: true }))).toBe(true);
  });

  it("ignores B with Shift or Alt", () => {
    expect(isSidebarShortcut(key("b", { ctrlKey: true, shiftKey: true }))).toBe(false);
    expect(isSidebarShortcut(key("b", { ctrlKey: true, altKey: true }))).toBe(false);
  });

  it("ignores other keys", () => {
    expect(isSidebarShortcut(key("c", { ctrlKey: true }))).toBe(false);
  });

  it("ignores B without a modifier", () => {
    expect(isSidebarShortcut(key("b"))).toBe(false);
  });
});
