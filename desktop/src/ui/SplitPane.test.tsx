import { act, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { SplitPane, type SplitPaneProps } from "./SplitPane";

const KEY = "ws.layout.test";

const renderSplit = (over: Partial<SplitPaneProps> = {}) =>
  render(
    <SplitPane
      id="test"
      orientation="vertical"
      defaultSize={300}
      min={220}
      max={520}
      label="Resize list"
      primary={<p>List</p>}
      secondary={<p>Detail</p>}
      primaryId="list-pane"
      {...over}
    />,
  );

const separator = (): HTMLElement => screen.getByRole("separator", { name: "Resize list" });

/** The value a sized pane reports, read from the separator's aria-valuenow. */
const valueNow = (): string | null => separator().getAttribute("aria-valuenow");

/** Stubs the container's measured size: every element reports this width (vertical) or height (horizontal). */
const measure = (px: number): void => {
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({
    width: px,
    height: px,
    top: 0,
    left: 0,
    right: px,
    bottom: px,
    x: 0,
    y: 0,
    toJSON: () => ({}),
  } as DOMRect);
};

describe("SplitPane", () => {
  beforeEach(() => localStorage.clear());
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("renders a focusable vertical separator with its aria values and control", () => {
    renderSplit();
    const sep = separator();
    expect(sep).toHaveAttribute("tabindex", "0");
    expect(sep).toHaveAttribute("aria-orientation", "vertical");
    expect(sep).toHaveAttribute("aria-valuenow", "300");
    expect(sep).toHaveAttribute("aria-valuemin", "220");
    expect(sep).toHaveAttribute("aria-valuemax", "520");
    expect(sep).toHaveAttribute("aria-controls", "list-pane");
  });

  it("reports a horizontal split as a horizontal separator that grows with ArrowDown", () => {
    renderSplit({ orientation: "horizontal", label: "Resize details" });
    const sep = screen.getByRole("separator", { name: "Resize details" });
    expect(sep).toHaveAttribute("aria-orientation", "horizontal");
    fireEvent.keyDown(sep, { key: "ArrowDown" });
    expect(sep).toHaveAttribute("aria-valuenow", "316");
  });

  it("moves 16px per arrow key and 64px with Shift", () => {
    renderSplit();
    fireEvent.keyDown(separator(), { key: "ArrowRight" });
    expect(valueNow()).toBe("316");
    fireEvent.keyDown(separator(), { key: "ArrowRight", shiftKey: true });
    expect(valueNow()).toBe("380");
    fireEvent.keyDown(separator(), { key: "ArrowLeft" });
    expect(valueNow()).toBe("364");
  });

  it("jumps to min with Home and to max with End", () => {
    renderSplit();
    fireEvent.keyDown(separator(), { key: "Home" });
    expect(valueNow()).toBe("220");
    fireEvent.keyDown(separator(), { key: "End" });
    expect(valueNow()).toBe("520");
  });

  it("clamps at min and max", () => {
    renderSplit();
    fireEvent.keyDown(separator(), { key: "Home" });
    fireEvent.keyDown(separator(), { key: "ArrowLeft", shiftKey: true });
    expect(valueNow()).toBe("220");
    fireEvent.keyDown(separator(), { key: "End" });
    fireEvent.keyDown(separator(), { key: "ArrowRight", shiftKey: true });
    expect(valueNow()).toBe("520");
  });

  it("collapses the primary pane with Enter and restores the previous size with Enter again", () => {
    renderSplit({ collapsible: true });
    fireEvent.keyDown(separator(), { key: "ArrowRight" });
    fireEvent.keyDown(separator(), { key: "Enter" });
    expect(screen.getByText("List")).not.toBeVisible();
    expect(valueNow()).toBe("0");
    fireEvent.keyDown(separator(), { key: "Enter" });
    expect(screen.getByText("List")).toBeVisible();
    expect(valueNow()).toBe("316");
  });

  it("does not collapse with Enter unless the pane is collapsible", () => {
    renderSplit();
    fireEvent.keyDown(separator(), { key: "Enter" });
    expect(screen.getByText("List")).toBeVisible();
    expect(valueNow()).toBe("300");
  });

  it("reports collapse changes to a controlled pane", () => {
    const onCollapsedChange = vi.fn();
    renderSplit({ collapsible: true, collapsed: false, onCollapsedChange });
    fireEvent.keyDown(separator(), { key: "Enter" });
    expect(onCollapsedChange).toHaveBeenCalledWith(true);
  });

  it("resets to the default size on double-click", () => {
    renderSplit();
    fireEvent.keyDown(separator(), { key: "ArrowRight", shiftKey: true });
    expect(valueNow()).toBe("364");
    fireEvent.doubleClick(separator());
    expect(valueNow()).toBe("300");
    expect(localStorage.getItem(KEY)).toBe("300");
  });

  it("drags by the pointer's horizontal distance", () => {
    renderSplit();
    fireEvent.pointerDown(separator(), { clientX: 300, pointerId: 1 });
    fireEvent.pointerMove(separator(), { clientX: 340, pointerId: 1 });
    fireEvent.pointerUp(separator(), { clientX: 340, pointerId: 1 });
    expect(valueNow()).toBe("340");
    expect(localStorage.getItem(KEY)).toBe("340");
  });

  it("persists the size 300ms after the last key and reads it back on remount", () => {
    vi.useFakeTimers();
    const first = renderSplit();
    fireEvent.keyDown(separator(), { key: "ArrowRight" });
    fireEvent.keyDown(separator(), { key: "ArrowRight" });
    expect(localStorage.getItem(KEY)).toBeNull();
    act(() => {
      vi.advanceTimersByTime(299);
    });
    expect(localStorage.getItem(KEY)).toBeNull();
    act(() => {
      vi.advanceTimersByTime(1);
    });
    expect(localStorage.getItem(KEY)).toBe("332");
    first.unmount();
    renderSplit();
    expect(valueNow()).toBe("332");
  });

  it("ignores a stored value that is not a usable size and uses the default", () => {
    for (const raw of ["banana", "-5", "0"]) {
      localStorage.setItem(KEY, raw);
      const { unmount } = renderSplit();
      expect(valueNow()).toBe("300");
      unmount();
    }
  });

  it("omits the separator and stacks the panes when disabled", () => {
    renderSplit({ disabled: true });
    expect(screen.queryByRole("separator")).toBeNull();
    expect(screen.getByText("List")).toBeVisible();
    expect(screen.getByText("Detail")).toBeVisible();
  });

  it("grows the primary pane with ArrowLeft when it is at the end", () => {
    renderSplit({ primarySide: "end" });
    fireEvent.keyDown(separator(), { key: "ArrowLeft" });
    expect(valueNow()).toBe("316");
    fireEvent.keyDown(separator(), { key: "ArrowRight" });
    expect(valueNow()).toBe("300");
  });

  it("applies a percentage default as a CSS size and omits aria-valuenow until the container is measured", () => {
    renderSplit({ defaultSize: "40%", min: "30%", max: "70%" });
    const sep = separator();
    expect(sep).not.toHaveAttribute("aria-valuenow");
    expect(sep).toHaveAttribute("aria-valuemin", "0");
    expect(sep).not.toHaveAttribute("aria-valuemax");
    expect(screen.getByText("List").parentElement).toHaveStyle({ flexBasis: "40%" });
  });

  it("resolves percentages against the measured container", () => {
    measure(1000);
    renderSplit({ defaultSize: "40%", min: "30%", max: "70%" });
    const sep = separator();
    expect(sep).toHaveAttribute("aria-valuenow", "400");
    expect(sep).toHaveAttribute("aria-valuemin", "300");
    expect(sep).toHaveAttribute("aria-valuemax", "700");
  });

  it("keeps the detail pane at its minimum width and clamps again when the window resizes", () => {
    measure(800);
    renderSplit({ secondaryMin: 360 });
    fireEvent.keyDown(separator(), { key: "End" });
    expect(valueNow()).toBe("440");
    measure(600);
    fireEvent(window, new Event("resize"));
    expect(valueNow()).toBe("240");
    expect(separator()).toHaveAttribute("aria-valuemax", "240");
  });
});
