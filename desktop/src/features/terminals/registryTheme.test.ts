import { afterEach, describe, expect, it, vi } from "vitest";
import { fakeApi } from "../../test/fixtures";
import type { TokenReader } from "../../styles/muiTheme";
import { TerminalRegistry } from "./registry";

const xterm = vi.hoisted(() => ({ terminals: [] as Array<{ options: Record<string, unknown> }> }));

// A stand-in xterm: the theme is read back from its options.
vi.mock("@xterm/xterm", () => {
  class Terminal {
    cols = 80;
    rows = 24;
    options: Record<string, unknown>;
    buffer = { active: { length: 0, getLine: () => undefined } };
    constructor(options: Record<string, unknown>) {
      this.options = { ...options };
      xterm.terminals.push(this);
    }
    loadAddon(): void {}
    attachCustomKeyEventHandler(): void {}
    onData(): { dispose: () => void } {
      return { dispose: () => undefined };
    }
    onResize(): { dispose: () => void } {
      return { dispose: () => undefined };
    }
    onSelectionChange(): { dispose: () => void } {
      return { dispose: () => undefined };
    }
    open(): void {}
    focus(): void {}
    write(): void {}
    paste(): void {}
    hasSelection(): boolean {
      return false;
    }
    getSelection(): string {
      return "";
    }
    dispose(): void {}
  }
  return { Terminal };
});
vi.mock("@xterm/addon-fit", () => ({
  FitAddon: class {
    fit(): void {}
  },
}));
vi.mock("@xterm/addon-web-links", () => ({ WebLinksAddon: class {} }));

const dark: Record<string, string> = {
  "--color-terminal-bg": "#12141a",
  "--color-terminal-fg": "#d8dbe2",
  "--color-terminal-cursor": "#d8dbe2",
  "--color-terminal-selection": "#3a4152",
  "--font-mono": "\"SF Mono\", monospace",
};
const light: Record<string, string> = {
  "--color-terminal-bg": "#f6f8fa",
  "--color-terminal-fg": "#1f2328",
  "--color-terminal-cursor": "#1f2328",
  "--color-terminal-selection": "#c8d7ea",
  "--font-mono": "\"SF Mono\", monospace",
};
const spec = { kind: "shell" as const, name: "sh", specs: [] };
const lightTheme = {
  background: "#f6f8fa",
  foreground: "#1f2328",
  cursor: "#1f2328",
  selectionBackground: "#c8d7ea",
};

afterEach(() => {
  document.documentElement.removeAttribute("data-theme");
  document.documentElement.removeAttribute("data-scheme");
  xterm.terminals.length = 0;
});

describe("TerminalRegistry theme", () => {
  it("takes the terminal colours and font from the tokens when a terminal is created", async () => {
    const registry = new TerminalRegistry(fakeApi(), (name: string) => dark[name] ?? "");
    await registry.open("t", spec, () => undefined);
    expect(xterm.terminals[0]?.options.theme).toEqual({
      background: "#12141a",
      foreground: "#d8dbe2",
      cursor: "#d8dbe2",
      selectionBackground: "#3a4152",
    });
    expect(xterm.terminals[0]?.options.fontFamily).toBe("\"SF Mono\", monospace");
  });

  it("re-applies the theme when data-theme changes", async () => {
    let current = dark;
    const read: TokenReader = (name) => current[name] ?? "";
    const registry = new TerminalRegistry(fakeApi(), read);
    await registry.open("t", spec, () => undefined);
    current = light;
    document.documentElement.dataset.theme = "light";
    await vi.waitFor(() => expect(xterm.terminals[0]?.options.theme).toEqual(lightTheme));
  });

  it("re-applies the theme when data-scheme changes", async () => {
    let current = dark;
    const registry = new TerminalRegistry(fakeApi(), (name: string) => current[name] ?? "");
    await registry.open("t", spec, () => undefined);
    current = light;
    document.documentElement.dataset.scheme = "contrast";
    await vi.waitFor(() => expect(xterm.terminals[0]?.options.theme).toEqual(lightTheme));
  });

  it("stops re-applying the theme once its terminal is closed", async () => {
    let current = dark;
    const registry = new TerminalRegistry(fakeApi(), (name: string) => current[name] ?? "");
    await registry.open("t", spec, () => undefined);
    await registry.close("t");
    const before = xterm.terminals[0]?.options.theme;
    current = light;
    document.documentElement.dataset.theme = "light";
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(xterm.terminals[0]?.options.theme).toBe(before);
  });
});
