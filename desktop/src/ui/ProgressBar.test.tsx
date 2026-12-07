import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { ProgressBar } from "./ProgressBar";

/** The fill is the track's only child element; it draws the share done with a scale transform. */
const fillOf = (bar: HTMLElement): HTMLElement => bar.querySelector("span") as HTMLElement;

describe("ProgressBar", () => {
  it("exposes its steps as a named progressbar", () => {
    render(<ProgressBar label="fix-login progress" value={1} max={4} />);
    const bar = screen.getByRole("progressbar", { name: "fix-login progress" });
    expect(bar).toHaveAttribute("aria-valuenow", "1");
    expect(bar).toHaveAttribute("aria-valuemin", "0");
    expect(bar).toHaveAttribute("aria-valuemax", "4");
  });

  it("shows the count of steps beside the bar by default", () => {
    render(<ProgressBar label="fix-login progress" value={3} max={12} />);
    expect(screen.getByText("3 of 12 steps")).toBeVisible();
  });

  it("shows the caption it is given instead of the count", () => {
    render(<ProgressBar label="fix-login progress" value={3} max={12} caption="three steps in" />);
    expect(screen.getByText("three steps in")).toBeVisible();
    expect(screen.queryByText("3 of 12 steps")).not.toBeInTheDocument();
  });

  it("shows no caption element when the caption is null", () => {
    const { container } = render(<ProgressBar label="Bulk progress" value={3} max={12} caption={null} />);
    expect(screen.getByRole("progressbar", { name: "Bulk progress" })).toBeInTheDocument();
    expect(screen.queryByText(/of 12/)).not.toBeInTheDocument();
    expect(container.firstElementChild?.children).toHaveLength(1);
  });

  it("says the count and the percentage in aria-valuetext", () => {
    render(<ProgressBar label="fix-login progress" value={3} max={12} />);
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuetext", "3 of 12 steps, 25%");
  });

  it("uses the valueText it is given for aria-valuetext", () => {
    render(<ProgressBar label="fix-login progress" value={3} max={12} valueText="quarter way" />);
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuetext", "quarter way");
  });

  it("says failed in aria-valuetext for the danger tone", () => {
    render(<ProgressBar label="review progress" value={0} max={1} tone="danger" />);
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuetext", "0 of 1 steps, 0%, failed");
  });

  it("marks the danger tone on the track", () => {
    render(<ProgressBar label="review progress" value={0} max={1} tone="danger" />);
    expect(screen.getByRole("progressbar")).toHaveAttribute("data-tone", "danger");
  });

  it("uses the accent tone by default", () => {
    render(<ProgressBar label="build progress" value={1} max={2} />);
    expect(screen.getByRole("progressbar")).toHaveAttribute("data-tone", "accent");
  });

  it("scales the fill to the share of steps done", () => {
    render(<ProgressBar label="fix-login progress" value={3} max={12} />);
    expect(fillOf(screen.getByRole("progressbar")).style.transform).toBe("scaleX(0.25)");
  });

  it("clamps a value above max to the full bar", () => {
    render(<ProgressBar label="over progress" value={7} max={4} />);
    const bar = screen.getByRole("progressbar", { name: "over progress" });
    expect(bar).toHaveAttribute("aria-valuenow", "4");
    expect(bar).toHaveAttribute("aria-valuemax", "4");
    expect(screen.getByText("4 of 4 steps")).toBeVisible();
  });

  it("clamps a negative value to an empty bar", () => {
    render(<ProgressBar label="negative progress" value={-2} max={4} />);
    expect(screen.getByRole("progressbar", { name: "negative progress" })).toHaveAttribute("aria-valuenow", "0");
  });

  it("treats a NaN value as an empty bar", () => {
    render(<ProgressBar label="nan progress" value={Number.NaN} max={4} />);
    expect(screen.getByRole("progressbar", { name: "nan progress" })).toHaveAttribute("aria-valuenow", "0");
  });

  it("draws nothing for a NaN max", () => {
    render(<ProgressBar label="nan max progress" value={1} max={Number.NaN} />);
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
  });

  it("draws nothing for an infinite or negative max", () => {
    const { rerender } = render(<ProgressBar label="bad max progress" value={1} max={Number.POSITIVE_INFINITY} />);
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
    rerender(<ProgressBar label="bad max progress" value={0} max={-1} />);
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
  });

  it("draws nothing when max is 0", () => {
    render(<ProgressBar label="empty progress" value={0} max={0} />);
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
  });
});
