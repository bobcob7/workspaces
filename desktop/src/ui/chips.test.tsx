import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { ChipButton } from "./ChipButton";
import { CountBadge } from "./CountBadge";
import { StatusDot } from "./StatusDot";
import { Tag } from "./Tag";

describe("Tag", () => {
  it("renders its text and applies the tone", () => {
    render(<Tag tone="danger">Offline</Tag>);
    const tag = screen.getByText("Offline");
    expect(tag).toHaveClass("danger");
  });

  it("is neutral when no tone is given", () => {
    render(<Tag>auto</Tag>);
    expect(screen.getByText("auto")).toHaveClass("neutral");
  });

  it("hides a decorative icon from assistive technology", () => {
    render(<Tag icon={<span data-testid="icon" />}>hidden</Tag>);
    expect(screen.getByTestId("icon").parentElement).toHaveAttribute("aria-hidden", "true");
  });
});

describe("ChipButton", () => {
  it("calls onClick when pressed", async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();
    render(<ChipButton onClick={onClick}>Scope</ChipButton>);
    await user.click(screen.getByRole("button", { name: "Scope" }));
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  it("sets aria-pressed to true and false for a filter toggle", () => {
    const { rerender } = render(<ChipButton onClick={() => {}} pressed={false}>Working</ChipButton>);
    expect(screen.getByRole("button", { name: "Working" })).toHaveAttribute("aria-pressed", "false");
    rerender(<ChipButton onClick={() => {}} pressed>Working</ChipButton>);
    expect(screen.getByRole("button", { name: "Working" })).toHaveAttribute("aria-pressed", "true");
  });

  it("has no aria-pressed when it is not a toggle", () => {
    render(<ChipButton onClick={() => {}}>Open</ChipButton>);
    expect(screen.getByRole("button", { name: "Open" })).not.toHaveAttribute("aria-pressed");
  });

  it("names the remove button 'Remove {children}' by default", () => {
    render(<ChipButton onClick={() => {}} onRemove={() => {}}>Reviews</ChipButton>);
    expect(screen.getByRole("button", { name: "Remove Reviews" })).toBeInTheDocument();
  });

  it("names the remove button with removeLabel when one is given", () => {
    render(<ChipButton onClick={() => {}} onRemove={() => {}} removeLabel="Remove the wiki filter">Wiki</ChipButton>);
    expect(screen.getByRole("button", { name: "Remove the wiki filter" })).toBeInTheDocument();
  });

  it("calls onRemove, not onClick, when the remove button is pressed", async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();
    const onRemove = vi.fn();
    render(<ChipButton onClick={onClick} onRemove={onRemove}>Reviews</ChipButton>);
    await user.click(screen.getByRole("button", { name: "Remove Reviews" }));
    expect(onRemove).toHaveBeenCalledTimes(1);
    expect(onClick).not.toHaveBeenCalled();
  });

  it("has no remove button without onRemove", () => {
    render(<ChipButton onClick={() => {}}>Reviews</ChipButton>);
    expect(screen.queryByRole("button", { name: /Remove/ })).not.toBeInTheDocument();
  });

  it("shows the check icon, not its icon, when pressed", () => {
    const { container } = render(
      <ChipButton onClick={() => {}} pressed icon={<span data-testid="own-icon" />}>
        Working
      </ChipButton>,
    );
    expect(screen.queryByTestId("own-icon")).not.toBeInTheDocument();
    expect(container.querySelector("svg path")).toHaveAttribute("d", "M20 6 9 17l-5-5");
  });

  it("shows its own icon when it is not pressed", () => {
    render(<ChipButton onClick={() => {}} pressed={false} icon={<span data-testid="own-icon" />}>Working</ChipButton>);
    expect(screen.getByTestId("own-icon")).toBeInTheDocument();
  });

  it("does not call onClick when disabled", async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();
    render(<ChipButton onClick={onClick} disabled>Scope</ChipButton>);
    expect(screen.getByRole("button", { name: "Scope" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Scope" }));
    expect(onClick).not.toHaveBeenCalled();
  });

  it("disables its remove button and ignores its clicks when disabled", async () => {
    const user = userEvent.setup();
    const onRemove = vi.fn();
    render(<ChipButton onClick={() => {}} onRemove={onRemove} disabled>Reviews</ChipButton>);
    const remove = screen.getByRole("button", { name: "Remove Reviews" });
    expect(remove).toHaveAttribute("aria-disabled", "true");
    await user.click(remove);
    expect(onRemove).not.toHaveBeenCalled();
  });
});

describe("CountBadge", () => {
  it("renders nothing at zero", () => {
    const { container } = render(<CountBadge count={0} label="0 need input" />);
    expect(container).toBeEmptyDOMElement();
  });

  it("is named by its label and shows the number", () => {
    render(<CountBadge count={3} label="3 need input" tone="attention" />);
    const badge = screen.getByRole("img", { name: "3 need input" });
    expect(badge).toHaveTextContent("3");
  });
});

describe("StatusDot", () => {
  it("is an image named by its label when the label is hidden", () => {
    render(<StatusDot status="working" label="Working" />);
    expect(screen.getByRole("img", { name: "Working" })).toHaveAttribute("data-status", "working");
  });

  it("shows the label as text and is not an image when the label is shown", () => {
    render(<StatusDot status="offline" label="Offline" showLabel />);
    expect(screen.queryByRole("img")).not.toBeInTheDocument();
    expect(screen.getByText("Offline")).toBeInTheDocument();
  });

  it("exposes a shape-coded status in data-status", () => {
    render(<StatusDot status="stale" label="Stale" />);
    expect(screen.getByRole("img", { name: "Stale" })).toHaveAttribute("data-status", "stale");
  });
});
