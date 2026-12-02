import { createRef } from "react";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { CloseIcon, MoreIcon } from "./icons";
import { IconButton } from "./IconButton";

describe("IconButton", () => {
  it("names the button with its label and renders no title attribute", () => {
    render(<IconButton label="Dismiss" icon={<CloseIcon />} />);
    const button = screen.getByRole("button", { name: "Dismiss" });
    expect(button).toHaveAttribute("type", "button");
    expect(button).not.toHaveAttribute("title");
  });

  it("shows the label in a tooltip on hover", async () => {
    const user = userEvent.setup();
    render(<IconButton label="Dismiss" icon={<CloseIcon />} />);
    await user.hover(screen.getByRole("button", { name: "Dismiss" }));
    expect(await screen.findByRole("tooltip")).toHaveTextContent("Dismiss");
  });

  it("shows the label in a tooltip on keyboard focus", async () => {
    const user = userEvent.setup();
    render(<IconButton label="More actions" icon={<MoreIcon />} />);
    await user.tab();
    expect(await screen.findByRole("tooltip")).toHaveTextContent("More actions");
  });

  it("puts the shortcut in the tooltip as a key", async () => {
    const user = userEvent.setup();
    render(<IconButton label="Toggle sidebar" icon={<CloseIcon />} shortcut="Mod+B" />);
    await user.hover(screen.getByRole("button", { name: "Toggle sidebar" }));
    const tooltip = await screen.findByRole("tooltip");
    expect(within(tooltip).getByText("B")).toBeInTheDocument();
  });

  it("shows the disabled reason in the tooltip", async () => {
    const user = userEvent.setup();
    render(<IconButton label="Restart" icon={<CloseIcon />} disabled disabledReason="The agent is running" />);
    await user.hover(screen.getByRole("button", { name: "Restart" }));
    expect(await screen.findByRole("tooltip")).toHaveTextContent("The agent is running");
  });

  it("sets aria-pressed only when pressed is given", () => {
    const { rerender } = render(<IconButton label="Pin" icon={<CloseIcon />} />);
    expect(screen.getByRole("button", { name: "Pin" })).not.toHaveAttribute("aria-pressed");

    rerender(<IconButton label="Pin" icon={<CloseIcon />} pressed={false} />);
    expect(screen.getByRole("button", { name: "Pin" })).toHaveAttribute("aria-pressed", "false");

    rerender(<IconButton label="Pin" icon={<CloseIcon />} pressed />);
    expect(screen.getByRole("button", { name: "Pin" })).toHaveAttribute("aria-pressed", "true");
  });

  it("calls onClick when enabled", async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();
    render(<IconButton label="Dismiss" icon={<CloseIcon />} onClick={onClick} />);
    await user.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  it("when disabled, sets aria-disabled, stays focusable and ignores clicks", async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();
    render(<IconButton label="Restart" icon={<CloseIcon />} disabled onClick={onClick} />);
    const button = screen.getByRole("button", { name: "Restart" });
    expect(button).toHaveAttribute("aria-disabled", "true");
    expect(button).not.toBeDisabled();
    await user.click(button);
    expect(onClick).not.toHaveBeenCalled();
    button.focus();
    expect(button).toHaveFocus();
  });

  it("forwards the ref to the button", () => {
    const ref = createRef<HTMLButtonElement>();
    render(<IconButton ref={ref} label="Dismiss" icon={<CloseIcon />} />);
    expect(ref.current).toBe(screen.getByRole("button", { name: "Dismiss" }));
  });

  it("passes the menu and expansion attributes through", () => {
    render(
      <IconButton label="More actions" icon={<MoreIcon />} aria-haspopup="menu" aria-expanded aria-controls="menu-1" />,
    );
    const button = screen.getByRole("button", { name: "More actions" });
    expect(button).toHaveAttribute("aria-haspopup", "menu");
    expect(button).toHaveAttribute("aria-expanded", "true");
    expect(button).toHaveAttribute("aria-controls", "menu-1");
  });

  it("applies the size and danger tone classes", () => {
    render(<IconButton label="Delete" icon={<CloseIcon />} size="md" tone="danger" />);
    const button = screen.getByRole("button", { name: "Delete" });
    expect(button).toHaveClass("md");
    expect(button).toHaveClass("danger");
  });
});
