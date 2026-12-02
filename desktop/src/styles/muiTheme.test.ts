import { describe, expect, it } from "vitest";
import { buildMuiTheme, type TokenReader } from "./muiTheme";

// MUI derives light and dark shades from every palette colour, so each one must be a real colour.
const tokens: Readonly<Record<string, string>> = {
  "--color-accent-solid": "#1f6feb",
  "--color-text-on-accent": "#ffffff",
  "--color-danger-solid": "#da3633",
  "--color-warning": "#d29922",
  "--color-success": "#2ea043",
  "--color-info": "#58a6ff",
  "--color-bg": "#0d1117",
  "--color-surface-raised": "#161b22",
  "--color-text": "#e6edf3",
  "--color-text-muted": "#8b949e",
  "--color-text-disabled": "#6e7681",
  "--color-border": "#30363d",
  "--color-surface-hover": "#21262d",
  "--color-surface-selected": "#1c2d41",
  "--z-app-bar": "1100",
  "--z-drawer": "1200",
  "--z-modal": "1300",
  "--z-toast": "1400",
  "--z-tooltip": "1500",
  "--font-sans": "system-ui, sans-serif",
};

const read: TokenReader = (name) => tokens[name] ?? "";

describe("buildMuiTheme", () => {
  it("takes the primary colour from the accent token", () => {
    expect(buildMuiTheme(read).palette.primary.main).toBe("#1f6feb");
  });

  it("takes the default background and text colours from the surface and text tokens", () => {
    const theme = buildMuiTheme(read);
    expect(theme.palette.background.default).toBe("#0d1117");
    expect(theme.palette.text.primary).toBe("#e6edf3");
  });

  it("maps the toast z-index token to the snackbar layer", () => {
    expect(buildMuiTheme(read).zIndex.snackbar).toBe(1400);
  });

  it("maps the tooltip and drawer z-index tokens to their MUI layers", () => {
    const theme = buildMuiTheme(read);
    expect(theme.zIndex.tooltip).toBe(1500);
    expect(theme.zIndex.drawer).toBe(1200);
  });

  it("keeps the transition durations when reduced motion is off", () => {
    expect(buildMuiTheme(read).transitions.duration.short).toBe(200);
  });

  it("zeroes the transition durations when reduced motion is on", () => {
    const theme = buildMuiTheme(read, { reducedMotion: true });
    expect(theme.transitions.duration.short).toBe(0);
    expect(theme.transitions.duration.standard).toBe(0);
  });

  it("turns button ripples off only when reduced motion is on", () => {
    expect(buildMuiTheme(read).components?.MuiButtonBase?.defaultProps?.disableRipple).toBe(false);
    expect(
      buildMuiTheme(read, { reducedMotion: true }).components?.MuiButtonBase?.defaultProps?.disableRipple,
    ).toBe(true);
  });

  it("honours an explicit palette mode", () => {
    expect(buildMuiTheme(read, { mode: "light" }).palette.mode).toBe("light");
  });

  it("defaults the palette mode to dark when no mode is given", () => {
    expect(buildMuiTheme(read).palette.mode).toBe("dark");
  });

  it("grows buttons and text fields to a touch target on a phone or a touch screen", () => {
    const components = buildMuiTheme(read).components;
    const phone = "@media (max-width: 720px), (pointer: coarse)";
    const buttonRoot = components?.MuiButton?.styleOverrides?.root as (arg: unknown) => Record<string, Record<string, string>>;
    const field = components?.MuiOutlinedInput?.styleOverrides?.root as Record<string, Record<string, string>>;
    expect(buttonRoot({ ownerState: {} })[phone]?.minHeight).toBe("var(--hit-target-min)");
    expect(field[phone]?.minHeight).toBe("var(--control-height-md)");
  });

  it("draws text and outlined error buttons in the danger text colour, not the solid fill", () => {
    const root = buildMuiTheme(read).components?.MuiButton?.styleOverrides?.root as (arg: unknown) => Record<string, unknown>;
    expect(root({ ownerState: { color: "error", variant: "text" } }).color).toBe("var(--color-danger)");
    expect(root({ ownerState: { color: "error", variant: "outlined" } }).color).toBe("var(--color-danger)");
    expect(root({ ownerState: { color: "error", variant: "contained" } }).color).toBeUndefined();
    expect(root({ ownerState: { color: "primary", variant: "text" } }).color).toBeUndefined();
  });
});
