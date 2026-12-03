import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { testStore } from "../test/fixtures";
import { renderWithStore } from "../test/render";
import { ShortcutsPanel } from "./ShortcutsPanel";
import { isTypingTarget, matchesMod, shortcutTable, useShortcut, type ShortcutRow } from "./shortcuts";

const setPlatform = (platform: string): void => {
  Object.defineProperty(window.navigator, "platform", { value: platform, configurable: true });
};

afterEach(() => {
  setPlatform("");
});

const modifiers = (state: Partial<Pick<KeyboardEvent, "metaKey" | "ctrlKey" | "altKey" | "shiftKey">>) => ({
  metaKey: false,
  ctrlKey: false,
  altKey: false,
  shiftKey: false,
  ...state,
});

describe("matchesMod", () => {
  it("takes Ctrl on Linux", () => {
    setPlatform("Linux x86_64");
    expect(matchesMod(modifiers({ ctrlKey: true }))).toBe(true);
  });

  it("does not take ⌘ on Linux", () => {
    setPlatform("Linux x86_64");
    expect(matchesMod(modifiers({ metaKey: true }))).toBe(false);
  });

  it("takes ⌘ on macOS", () => {
    setPlatform("MacIntel");
    expect(matchesMod(modifiers({ metaKey: true }))).toBe(true);
  });

  it("does not take Ctrl on macOS", () => {
    setPlatform("MacIntel");
    expect(matchesMod(modifiers({ ctrlKey: true }))).toBe(false);
  });

  it("rejects Mod with Alt or Shift", () => {
    setPlatform("Linux x86_64");
    expect(matchesMod(modifiers({ ctrlKey: true, altKey: true }))).toBe(false);
    expect(matchesMod(modifiers({ ctrlKey: true, shiftKey: true }))).toBe(false);
  });

  it("rejects no modifier at all", () => {
    setPlatform("Linux x86_64");
    expect(matchesMod(modifiers({}))).toBe(false);
  });
});

describe("isTypingTarget", () => {
  it("is true for a text input, a textarea and a select", () => {
    renderWithStore(
      <>
        <input aria-label="Name" />
        <textarea aria-label="Notes" />
        <select aria-label="Model">
          <option>a</option>
        </select>
      </>,
      testStore(),
    );
    expect(isTypingTarget(screen.getByRole("textbox", { name: "Name" }))).toBe(true);
    expect(isTypingTarget(screen.getByRole("textbox", { name: "Notes" }))).toBe(true);
    expect(isTypingTarget(screen.getByRole("combobox", { name: "Model" }))).toBe(true);
  });

  it("is true inside the terminal and inside an open menu", () => {
    renderWithStore(
      <>
        <div className="xterm">
          <span>cursor</span>
        </div>
        <div role="menu">
          <span>item</span>
        </div>
      </>,
      testStore(),
    );
    expect(isTypingTarget(screen.getByText("cursor"))).toBe(true);
    expect(isTypingTarget(screen.getByText("item"))).toBe(true);
  });

  it("is false for the page body and for no target", () => {
    expect(isTypingTarget(document.body)).toBe(false);
    expect(isTypingTarget(null)).toBe(false);
  });
});

const Probe = ({
  shortcut,
  handler,
  options,
}: {
  readonly shortcut: string;
  readonly handler: () => void;
  readonly options?: { readonly mod?: boolean; readonly allowInTerminal?: boolean; readonly enabled?: boolean };
}) => {
  useShortcut(shortcut, handler, options);
  return (
    <>
      <input aria-label="Field" />
      <div className="xterm">
        <span>terminal</span>
      </div>
    </>
  );
};

describe("useShortcut", () => {
  it("fires a single key outside typing targets", () => {
    const handler = vi.fn();
    renderWithStore(<Probe shortcut="x" handler={handler} />, testStore());
    fireEvent.keyDown(document.body, { key: "x" });
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it("ignores a single key while typing in an input", () => {
    const handler = vi.fn();
    renderWithStore(<Probe shortcut="x" handler={handler} />, testStore());
    fireEvent.keyDown(screen.getByRole("textbox", { name: "Field" }), { key: "x" });
    expect(handler).not.toHaveBeenCalled();
  });

  it("ignores a single key with Ctrl, Alt or Meta held", () => {
    const handler = vi.fn();
    renderWithStore(<Probe shortcut="x" handler={handler} />, testStore());
    fireEvent.keyDown(document.body, { key: "x", ctrlKey: true });
    fireEvent.keyDown(document.body, { key: "x", altKey: true });
    fireEvent.keyDown(document.body, { key: "x", metaKey: true });
    expect(handler).not.toHaveBeenCalled();
  });

  it("fires a Mod key inside an input", () => {
    setPlatform("Linux x86_64");
    const handler = vi.fn();
    renderWithStore(<Probe shortcut="Mod+k" handler={handler} />, testStore());
    fireEvent.keyDown(screen.getByRole("textbox", { name: "Field" }), { key: "k", ctrlKey: true });
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it("ignores a Mod key inside the terminal unless allowInTerminal", () => {
    setPlatform("Linux x86_64");
    const handler = vi.fn();
    renderWithStore(<Probe shortcut="Mod+k" handler={handler} />, testStore());
    fireEvent.keyDown(screen.getByText("terminal"), { key: "k", ctrlKey: true });
    expect(handler).not.toHaveBeenCalled();
  });

  it("fires a Mod key inside the terminal with allowInTerminal", () => {
    setPlatform("Linux x86_64");
    const handler = vi.fn();
    renderWithStore(<Probe shortcut="Mod+k" handler={handler} options={{ allowInTerminal: true }} />, testStore());
    fireEvent.keyDown(screen.getByText("terminal"), { key: "k", ctrlKey: true });
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it("does nothing while disabled", () => {
    const handler = vi.fn();
    renderWithStore(<Probe shortcut="x" handler={handler} options={{ enabled: false }} />, testStore());
    fireEvent.keyDown(document.body, { key: "x" });
    expect(handler).not.toHaveBeenCalled();
  });
});

describe("ShortcutsPanel", () => {
  it("opens with ? outside typing targets", () => {
    renderWithStore(<ShortcutsPanel />, testStore());
    fireEvent.keyDown(document.body, { key: "?", shiftKey: true });
    expect(screen.getByRole("dialog", { name: "Keyboard shortcuts" })).toBeInTheDocument();
    fireEvent.keyDown(document.body, { key: "Escape" });
  });

  it("does not open with ? while typing in an input", () => {
    renderWithStore(
      <>
        <ShortcutsPanel />
        <input aria-label="Search" />
      </>,
      testStore(),
    );
    fireEvent.keyDown(screen.getByRole("textbox", { name: "Search" }), { key: "?", shiftKey: true });
    expect(screen.queryByRole("dialog", { name: "Keyboard shortcuts" })).not.toBeInTheDocument();
  });

  it("lists every row of the shortcut table", () => {
    renderWithStore(<ShortcutsPanel />, testStore());
    fireEvent.keyDown(document.body, { key: "?", shiftKey: true });
    const rows = screen.getAllByRole("row");
    expect(rows).toHaveLength(shortcutTable.length);
    fireEvent.keyDown(document.body, { key: "Escape" });
  });

  it("shows every row's action in its group", () => {
    renderWithStore(<ShortcutsPanel />, testStore());
    fireEvent.keyDown(document.body, { key: "?", shiftKey: true });
    shortcutTable.forEach((row: ShortcutRow) => {
      expect(screen.getByText(row.action)).toBeInTheDocument();
    });
    fireEvent.keyDown(document.body, { key: "Escape" });
  });

  it("closes with Escape", async () => {
    renderWithStore(<ShortcutsPanel />, testStore());
    fireEvent.keyDown(document.body, { key: "?", shiftKey: true });
    fireEvent.keyDown(document.body, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Keyboard shortcuts" })).toBeNull());
  });
});
