import { readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { ThemeProvider } from "@mui/material";
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Toast } from "../notice";
import { testTheme } from "../test/theme";
import { ToastHost, type ToastHostProps } from "./ToastHost";

const toast = (over: Partial<Toast> = {}): Toast => ({ id: 1, count: 1, severity: "info", message: "Saved", ...over });

const props = (over: Partial<ToastHostProps> = {}): ToastHostProps => ({
  toasts: [],
  onRemove: vi.fn(),
  onUndo: vi.fn(),
  onOpenLink: vi.fn(),
  onOpenAgent: vi.fn(),
  ...over,
});

// No store, no Provider and no api: ToastHost is a primitive that takes everything as props.
const renderHost = (over: Partial<ToastHostProps> = {}): ToastHostProps => {
  const p = props(over);
  render(
    <ThemeProvider theme={testTheme}>
      <ToastHost {...p} />
    </ThemeProvider>,
  );
  return p;
};

const stack = (): HTMLElement => screen.getByRole("region", { name: "Notifications" });

describe("ToastHost", () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("renders without a store and shows each toast's message", () => {
    renderHost({ toasts: [toast({ message: "Saved" })] });
    expect(within(stack()).getByText("Saved")).toBeInTheDocument();
  });

  it("asks to remove a toast after its 4 s timer and the exit animation", async () => {
    const p = renderHost({ toasts: [toast({ id: 7 })] });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(4200);
    });
    expect(p.onRemove).toHaveBeenCalledWith(7);
  });

  it("Undo calls onUndo with the toast's action and then removes the toast", async () => {
    const undo = { kind: "unhide" as const, target: "fix-login" };
    const p = renderHost({ toasts: [toast({ id: 3, message: "Hid fix-login", undo })] });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    await user.click(screen.getByRole("button", { name: "Undo" }));
    expect(p.onUndo).toHaveBeenCalledWith(undo);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(200);
    });
    expect(p.onRemove).toHaveBeenCalledWith(3);
  });

  it("a command action calls onUndo, a link action onOpenLink and an agent action onOpenAgent", async () => {
    const command = { kind: "fetchAll" as const, target: "all" };
    const p = renderHost({
      toasts: [
        toast({ id: 1, message: "a", action: { label: "Retry", command } }),
        toast({ id: 2, message: "b", action: { label: "View", href: "https://example.test/pr/1" } }),
        toast({ id: 3, message: "c", action: { label: "Open agent", agent: "fix-login" } }),
      ],
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    await user.click(screen.getByRole("button", { name: "Retry" }));
    await user.click(screen.getByRole("button", { name: "View" }));
    await user.click(screen.getByRole("button", { name: "Open agent" }));
    expect(p.onUndo).toHaveBeenCalledWith(command);
    expect(p.onOpenLink).toHaveBeenCalledWith("https://example.test/pr/1");
    expect(p.onOpenAgent).toHaveBeenCalledWith("fix-login");
  });
});

describe("ToastHost on a phone", () => {
  it("raises the stack by the bulk bar's height, on the phone rule only", () => {
    // Not inlined into new URL(): Vite rewrites that pattern as an asset URL.
    const testFile = import.meta.url;
    const css = readFileSync(join(fileURLToPath(new URL("./", testFile)), "ToastHost.module.css"), "utf8");
    const phone = css.slice(css.indexOf("@media (max-width: 720px)"));
    expect(phone).toMatch(/var\(--bulk-bar-height, 0px\)/);
    expect(css.slice(0, css.indexOf("@media (max-width: 720px)"))).not.toMatch(/--bulk-bar-height/);
  });
});
