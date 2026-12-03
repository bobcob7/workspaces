import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { MenuButton, OverflowMenu, type MenuItemSpec } from "./OverflowMenu";

describe("OverflowMenu", () => {
  it("names its trigger More actions by default and opens the menu with Enter", async () => {
    const user = userEvent.setup();
    render(<OverflowMenu items={[{ label: "Rename…", onSelect: vi.fn() }]} />);
    const trigger = screen.getByRole("button", { name: "More actions" });
    expect(trigger).toHaveAttribute("aria-haspopup", "menu");
    expect(trigger).toHaveAttribute("aria-expanded", "false");

    await user.tab();
    await user.keyboard("{Enter}");
    expect(await screen.findByRole("menuitem", { name: "Rename…" })).toBeInTheDocument();
    expect(trigger).toHaveAttribute("aria-expanded", "true");
  });

  it("moves between items with the arrow keys", async () => {
    const user = userEvent.setup();
    render(
      <OverflowMenu
        items={[
          { label: "Copy path", onSelect: vi.fn() },
          { label: "Hide", onSelect: vi.fn() },
        ]}
      />,
    );
    await user.click(screen.getByRole("button", { name: "More actions" }));
    expect(await screen.findByRole("menuitem", { name: "Copy path" })).toHaveFocus();

    await user.keyboard("{ArrowDown}");
    expect(screen.getByRole("menuitem", { name: "Hide" })).toHaveFocus();
  });

  it("closes on Escape and returns focus to the trigger", async () => {
    const user = userEvent.setup();
    render(<OverflowMenu items={[{ label: "Hide", onSelect: vi.fn() }]} />);
    const trigger = screen.getByRole("button", { name: "More actions" });
    await user.click(trigger);
    await screen.findByRole("menuitem", { name: "Hide" });

    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("menuitem", { name: "Hide" })).not.toBeInTheDocument());
    expect(trigger).toHaveFocus();
  });

  it("shows a disabled item's reason and does not call onSelect for it", async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    render(
      <OverflowMenu
        items={[{ label: "Remove…", onSelect, danger: true, disabledReason: "mini is offline" }]}
      />,
    );
    await user.click(screen.getByRole("button", { name: "More actions" }));
    const item = await screen.findByRole("menuitem", { name: "Remove…" });
    expect(item).toHaveAttribute("aria-disabled", "true");
    expect(item).toHaveAccessibleDescription("mini is offline");

    fireEvent.click(item);
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("colours a danger item with the danger style and leaves other items plain", async () => {
    const user = userEvent.setup();
    render(
      <OverflowMenu
        items={[
          { label: "Hide", onSelect: vi.fn() },
          { label: "Remove…", onSelect: vi.fn(), danger: true },
        ]}
      />,
    );
    await user.click(screen.getByRole("button", { name: "More actions" }));
    expect(await screen.findByRole("menuitem", { name: "Remove…" })).toHaveClass("danger");
    expect(screen.getByRole("menuitem", { name: "Hide" })).not.toHaveClass("danger");
  });

  it("runs the chosen item once and closes the menu", async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    render(<OverflowMenu items={[{ label: "Rename…", onSelect }]} />);
    await user.click(screen.getByRole("button", { name: "More actions" }));
    await user.click(await screen.findByRole("menuitem", { name: "Rename…" }));
    expect(onSelect).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());
    expect(screen.getByRole("button", { name: "More actions" })).toHaveFocus();
  });

  it("closes the menu before calling onSelect", async () => {
    const user = userEvent.setup();
    const expandedWhenSelected: (string | null)[] = [];
    const onSelect = vi.fn(() => {
      expandedWhenSelected.push(screen.getByRole("button", { name: "More actions" }).getAttribute("aria-expanded"));
    });
    render(<OverflowMenu items={[{ label: "Rename…", onSelect }]} />);
    await user.click(screen.getByRole("button", { name: "More actions" }));
    await user.click(await screen.findByRole("menuitem", { name: "Rename…" }));
    expect(onSelect).toHaveBeenCalledTimes(1);
    expect(expandedWhenSelected).toEqual(["false"]);
  });

  it("marks a checked item as a menu checkbox", async () => {
    const user = userEvent.setup();
    render(<OverflowMenu items={[{ label: "Show hidden", onSelect: vi.fn(), checked: true }]} />);
    await user.click(screen.getByRole("button", { name: "More actions" }));
    expect(await screen.findByRole("menuitemcheckbox", { name: "Show hidden" })).toHaveAttribute(
      "aria-checked",
      "true",
    );
  });

  it("renders no trigger when the items list is empty", () => {
    render(<OverflowMenu items={[]} />);
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("renders no trigger when the list holds only dividers", () => {
    const items: readonly MenuItemSpec[] = [{ divider: true }];
    render(<OverflowMenu items={items} />);
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});

describe("MenuButton", () => {
  it("shows its label and a chevron and opens the menu when clicked", async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    render(
      <MenuButton label="Open" items={[{ label: "Open in Editor", onSelect }, { label: "Open folder", onSelect }]} />,
    );
    const trigger = screen.getByRole("button", { name: "Open" });
    expect(trigger.querySelector("svg")).not.toBeNull();
    expect(trigger).toHaveAttribute("aria-haspopup", "menu");

    await user.click(trigger);
    await user.click(await screen.findByRole("menuitem", { name: "Open folder" }));
    expect(onSelect).toHaveBeenCalledTimes(1);
  });

  it("renders no button when the items list is empty", () => {
    render(<MenuButton label="Open" items={[]} />);
    expect(screen.queryByRole("button", { name: "Open" })).not.toBeInTheDocument();
  });
});
