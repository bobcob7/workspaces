import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { CloseIcon, iconsByName } from "./icons";

describe("icons", () => {
  it.each(Object.entries(iconsByName))("%s renders a decorative svg at the given size", (_name, Icon) => {
    const { container, unmount } = render(<Icon size={20} />);
    const svg = container.querySelector("svg");
    expect(svg).not.toBeNull();
    expect(svg).toHaveAttribute("aria-hidden", "true");
    expect(svg).toHaveAttribute("width", "20");
    expect(svg).toHaveAttribute("height", "20");
    expect(svg).toHaveAttribute("viewBox", "0 0 24 24");
    expect(svg).toHaveAttribute("stroke", "currentColor");
    expect(svg).not.toHaveAttribute("role");
    unmount();
  });

  it("defaults to 16px", () => {
    const { container } = render(<CloseIcon />);
    expect(container.querySelector("svg")).toHaveAttribute("width", "16");
  });

  it.each(Object.entries(iconsByName))("%s with a title is an img named by the title", (name, Icon) => {
    const { container, unmount } = render(<Icon title={`${name} label`} />);
    const svg = container.querySelector("svg");
    expect(svg).not.toHaveAttribute("aria-hidden");
    expect(screen.getByRole("img", { name: `${name} label` })).toBe(svg);
    unmount();
  });
});
