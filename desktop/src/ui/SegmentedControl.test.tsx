import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { SegmentedControl, type SegmentedOption } from "./SegmentedControl";

type Theme = "system" | "light" | "dark";

const options: readonly SegmentedOption<Theme>[] = [
  { value: "system", label: "System" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
];

const renderControl = (value: Theme, onChange: (value: Theme) => void = vi.fn(), extra: readonly SegmentedOption<Theme>[] = options) =>
  render(<SegmentedControl<Theme> label="Theme" value={value} options={extra} onChange={onChange} />);

describe("SegmentedControl", () => {
  it("marks the selected option with aria-pressed and no other", () => {
    renderControl("light");
    expect(screen.getByRole("button", { name: "Light" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "System" })).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByRole("button", { name: "Dark" })).toHaveAttribute("aria-pressed", "false");
  });

  it("names the group with its label", () => {
    renderControl("system");
    expect(screen.getByRole("group", { name: "Theme" })).toBeInTheDocument();
  });

  it("calls onChange with the option that was clicked", async () => {
    const onChange = vi.fn();
    renderControl("system", onChange);
    await userEvent.click(screen.getByRole("button", { name: "Dark" }));
    expect(onChange).toHaveBeenCalledExactlyOnceWith("dark");
  });

  it("does not emit null when the selected option is clicked again", async () => {
    const onChange = vi.fn();
    renderControl("light", onChange);
    await userEvent.click(screen.getByRole("button", { name: "Light" }));
    expect(onChange).not.toHaveBeenCalled();
  });

  it("moves focus to the next and previous option with the arrow keys, wrapping at the ends", async () => {
    renderControl("system");
    const system = screen.getByRole("button", { name: "System" });
    const light = screen.getByRole("button", { name: "Light" });
    const dark = screen.getByRole("button", { name: "Dark" });
    system.focus();
    await userEvent.keyboard("{ArrowRight}");
    expect(light).toHaveFocus();
    await userEvent.keyboard("{ArrowRight}");
    expect(dark).toHaveFocus();
    await userEvent.keyboard("{ArrowRight}");
    expect(system).toHaveFocus();
    await userEvent.keyboard("{ArrowLeft}");
    expect(dark).toHaveFocus();
  });

  it("does not select an option when only focus moves", async () => {
    const onChange = vi.fn();
    renderControl("system", onChange);
    screen.getByRole("button", { name: "System" }).focus();
    await userEvent.keyboard("{ArrowDown}");
    expect(screen.getByRole("button", { name: "Light" })).toHaveFocus();
    expect(onChange).not.toHaveBeenCalled();
  });

  it("disables an option with a reason and describes it with that reason", () => {
    renderControl("system", vi.fn(), [
      { value: "system", label: "System" },
      { value: "light", label: "Light", disabledReason: "Needs a restart" },
    ]);
    const light = screen.getByRole("button", { name: "Light" });
    expect(light).toBeDisabled();
    expect(light).toHaveAccessibleDescription("Needs a restart");
  });
});
