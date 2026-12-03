import { render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { Kbd } from "./Kbd";

const setPlatform = (value: string) => {
  Object.defineProperty(window.navigator, "platform", { value, configurable: true });
};

describe("Kbd", () => {
  const originalPlatform = window.navigator.platform;

  beforeEach(() => setPlatform("Win32"));
  afterEach(() => setPlatform(originalPlatform));

  it("renders each part of the shortcut as a key", () => {
    const { container } = render(<Kbd keys="Shift+Enter" />);
    const keys = container.querySelectorAll("kbd");
    expect([...keys].map((key) => key.textContent)).toEqual(["Shift", "Enter"]);
  });

  it("shows Mod as Ctrl off macOS", () => {
    render(<Kbd keys="Mod+B" />);
    expect(screen.getByText("Ctrl")).toBeInTheDocument();
    expect(screen.queryByText("⌘")).not.toBeInTheDocument();
  });

  it("shows Mod as ⌘ on macOS", () => {
    setPlatform("MacIntel");
    render(<Kbd keys="Mod+B" />);
    expect(screen.getByText("⌘")).toBeInTheDocument();
    expect(screen.queryByText("Ctrl")).not.toBeInTheDocument();
  });
});
