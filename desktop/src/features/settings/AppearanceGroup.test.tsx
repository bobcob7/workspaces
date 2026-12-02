import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { renderWithStore } from "../../test/render";
import { testStore } from "../../test/fixtures";
import { installTokenStyles } from "../../test/theme";
import { AppThemeProvider, SCHEME_KEY, THEME_KEY } from "../../styles/useTheme";
import { AppearanceGroup } from "./AppearanceGroup";

const renderGroup = () =>
  renderWithStore(
    <AppThemeProvider>
      <AppearanceGroup />
    </AppThemeProvider>,
    testStore(),
  );

describe("AppearanceGroup", () => {
  let removeTokenStyles: () => void = () => undefined;
  beforeEach(() => {
    removeTokenStyles = installTokenStyles();
    localStorage.clear();
    delete document.documentElement.dataset.theme;
    delete document.documentElement.dataset.scheme;
  });
  afterEach(() => removeTokenStyles());

  it("applies and stores the light theme when Light is chosen", async () => {
    renderGroup();
    await userEvent.click(screen.getByRole("button", { name: "Light" }));
    expect(document.documentElement.dataset.theme).toBe("light");
    expect(localStorage.getItem(THEME_KEY)).toBe("light");
  });

  it("applies and stores the high contrast scheme when High contrast is chosen", async () => {
    renderGroup();
    await userEvent.click(screen.getByRole("radio", { name: /^High contrast/ }));
    expect(document.documentElement.dataset.scheme).toBe("contrast");
    expect(localStorage.getItem(SCHEME_KEY)).toBe("contrast");
  });

  it("shows the stored theme and scheme when it mounts", () => {
    localStorage.setItem(THEME_KEY, "dark");
    localStorage.setItem(SCHEME_KEY, "graphite");
    renderGroup();
    expect(screen.getByRole("button", { name: "Dark" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("radio", { name: /^Graphite/ })).toBeChecked();
  });

  it("shows each scheme's one-line description under its name", () => {
    renderGroup();
    expect(screen.getByText("Blue accent.")).toBeInTheDocument();
    expect(screen.getByText("Stronger text and borders for low vision and bright rooms.")).toBeInTheDocument();
  });

  it("has no Save button", () => {
    renderGroup();
    expect(screen.queryByRole("button", { name: /save/i })).not.toBeInTheDocument();
  });
});
