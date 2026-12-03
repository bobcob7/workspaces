import { readFileSync } from "node:fs";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState, type JSX } from "react";
import { describe, expect, it, vi } from "vitest";
import { SelectionHeader, type SelectionHeaderProps } from "./SelectionHeader";

const props = (overrides: Partial<SelectionHeaderProps> = {}): SelectionHeaderProps => ({
  active: false,
  count: 0,
  allSelected: false,
  onStart: vi.fn(),
  onSelectAll: vi.fn(),
  onClear: vi.fn(),
  onDone: vi.fn(),
  ...overrides,
});

describe("SelectionHeader", () => {
  it("off: shows Select with the name Select agents", async () => {
    const onStart = vi.fn();
    render(<SelectionHeader {...props({ onStart })} />);
    const select = screen.getByRole("button", { name: "Select agents" });
    expect(select).toHaveTextContent(/^Select$/);
    await userEvent.click(select);
    expect(onStart).toHaveBeenCalledOnce();
  });

  it("on: shows the count as a status, Select all, Clear and Done", async () => {
    const onSelectAll = vi.fn();
    const onClear = vi.fn();
    const onDone = vi.fn();
    render(<SelectionHeader {...props({ active: true, count: 2, onSelectAll, onClear, onDone })} />);
    expect(screen.getByRole("status")).toHaveTextContent("2 selected");
    expect(screen.queryByRole("button", { name: "Select agents" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Select all" }));
    await userEvent.click(screen.getByRole("button", { name: "Clear" }));
    await userEvent.click(screen.getByRole("button", { name: "Done" }));
    expect(onSelectAll).toHaveBeenCalledOnce();
    expect(onClear).toHaveBeenCalledOnce();
    expect(onDone).toHaveBeenCalledOnce();
  });

  it("hides Select all when all are selected and Clear when none are", () => {
    const { unmount } = render(<SelectionHeader {...props({ active: true, count: 3, allSelected: true })} />);
    expect(screen.queryByRole("button", { name: "Select all" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Clear" })).toBeInTheDocument();
    unmount();
    render(<SelectionHeader {...props({ active: true, count: 0 })} />);
    expect(screen.getByRole("button", { name: "Select all" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Clear" })).not.toBeInTheDocument();
  });

  it("on: focus moves to the first control after Select; off again: back to Select agents", async () => {
    const Harness = (): JSX.Element => {
      const [active, setActive] = useState(false);
      return <SelectionHeader {...props({ active, onStart: () => setActive(true), onDone: () => setActive(false) })} />;
    };
    render(<Harness />);
    await userEvent.click(screen.getByRole("button", { name: "Select agents" }));
    expect(screen.getByRole("button", { name: "Select all" })).toHaveFocus();
    await userEvent.click(screen.getByRole("button", { name: "Done" }));
    expect(screen.getByRole("button", { name: "Select agents" })).toHaveFocus();
  });

  it("leaving the mode keeps focus on a control outside the Agents nav", () => {
    const view = (active: boolean): JSX.Element => (
      <>
        <SelectionHeader {...props({ active })} />
        <button type="button">Elsewhere</button>
      </>
    );
    const { rerender } = render(view(true));
    screen.getByRole("button", { name: "Elsewhere" }).focus();
    rerender(view(false));
    expect(screen.getByRole("button", { name: "Elsewhere" })).toHaveFocus();
    expect(screen.getByRole("button", { name: "Select agents" })).not.toHaveFocus();
  });

  it("leaving the mode moves focus back to Select agents when focus was inside the Agents nav", () => {
    const view = (active: boolean): JSX.Element => (
      <>
        <nav>
          <button type="button">Nav item</button>
        </nav>
        <SelectionHeader {...props({ active })} />
      </>
    );
    const { rerender } = render(view(true));
    screen.getByRole("button", { name: "Nav item" }).focus();
    rerender(view(false));
    expect(screen.getByRole("button", { name: "Select agents" })).toHaveFocus();
  });

  it("the active selection bar gets the wrap class; the inactive one does not", () => {
    const { unmount } = render(<SelectionHeader {...props({ active: true, count: 1 })} />);
    expect(screen.getByRole("status").parentElement?.className).toMatch(/selectionBarOn/);
    unmount();
    render(<SelectionHeader {...props({ active: false })} />);
    expect(screen.getByRole("button", { name: "Select agents" }).parentElement?.className).not.toMatch(/selectionBarOn/);
  });

  it("the selection bar wraps onto its own line in the heading", () => {
    const rule = (css: string, selector: string): string => css.match(new RegExp(`${selector.replace(".", "\\.")}\\s*\\{([^}]*)\\}`))?.[1] ?? "";
    const here = import.meta.url;
    const css = readFileSync(new URL("./Sidebar.module.css", here), "utf8");
    expect(rule(css, ".selectionBarOn")).toMatch(/flex-wrap:\s*wrap/);
    expect(rule(css, ".selectionBarOn")).toMatch(/flex:\s*1\s+0\s+100%/);
  });

  it("the heading itself wraps, so the selection bar can take its own line", () => {
    const rule = (css: string, selector: string): string => css.match(new RegExp(`${selector.replace(".", "\\.")}\\s*\\{([^}]*)\\}`))?.[1] ?? "";
    const here = import.meta.url;
    const css = readFileSync(new URL("./Sidebar.module.css", here), "utf8");
    expect(rule(css, ".heading")).toMatch(/flex-wrap:\s*wrap/);
  });
});
