import { createTheme, type Theme } from "@mui/material";

// The tokens.css query that grows the control heights on a phone or a touch screen.
const PHONE_OR_TOUCH = "@media (max-width: 720px), (pointer: coarse)";

/** Reads one CSS custom property by name, e.g. `--color-accent-solid`. */
export type TokenReader = (name: string) => string;

export const cssTokenReader: TokenReader = (name) =>
  getComputedStyle(document.documentElement).getPropertyValue(name).trim();

export interface MuiThemeOptions {
  /** Palette mode. Wins over the `data-theme` attribute; the default is `"dark"`. */
  readonly mode?: "light" | "dark";
  /** Zero transitions and turn off button ripples (`prefers-reduced-motion`). */
  readonly reducedMotion?: boolean;
}

const standardAlertBackground: Readonly<Record<string, string>> = {
  error: "var(--color-danger-subtle)",
  warning: "var(--color-warning-subtle)",
  info: "var(--color-info-subtle)",
  success: "var(--color-success-subtle)",
};

const documentMode = (): "light" | "dark" | undefined => {
  const theme = document.documentElement.dataset.theme;
  return theme === "light" || theme === "dark" ? theme : undefined;
};

/**
 * Builds the MUI theme from the design tokens, so MUI and CSS Modules never disagree.
 * Palette values are real colours (the reader resolves them), so a `var()` string is only used where MUI emits CSS.
 */
export const buildMuiTheme = (read: TokenReader, options: MuiThemeOptions = {}): Theme => {
  const reducedMotion = options.reducedMotion ?? false;
  const mode = options.mode ?? (read === cssTokenReader ? documentMode() : undefined) ?? "dark";
  const duration = (ms: number): number => (reducedMotion ? 0 : ms);

  return createTheme({
    palette: {
      mode,
      primary: { main: read("--color-accent-solid"), contrastText: read("--color-text-on-accent") },
      error: { main: read("--color-danger-solid") },
      warning: { main: read("--color-warning") },
      success: { main: read("--color-success") },
      info: { main: read("--color-info") },
      background: { default: read("--color-bg"), paper: read("--color-surface-raised") },
      text: {
        primary: read("--color-text"),
        secondary: read("--color-text-muted"),
        disabled: read("--color-text-disabled"),
      },
      divider: read("--color-border"),
      action: { hover: read("--color-surface-hover"), selected: read("--color-surface-selected") },
    },
    shape: { borderRadius: 6 },
    zIndex: {
      appBar: Number(read("--z-app-bar")),
      drawer: Number(read("--z-drawer")),
      modal: Number(read("--z-modal")),
      snackbar: Number(read("--z-toast")),
      tooltip: Number(read("--z-tooltip")),
    },
    typography: {
      fontFamily: read("--font-sans"),
      fontSize: 13,
      button: { textTransform: "none", fontWeight: 600 },
    },
    transitions: {
      duration: {
        shortest: duration(100),
        shorter: duration(150),
        short: duration(200),
        standard: duration(300),
      },
    },
    components: {
      MuiButtonBase: {
        defaultProps: { disableRipple: reducedMotion },
        styleOverrides: {
          root: {
            "&.Mui-focusVisible": {
              outline: "var(--focus-ring-width) solid var(--color-focus-ring)",
              outlineOffset: "var(--focus-ring-offset)",
            },
          },
        },
      },
      MuiButton: {
        styleOverrides: {
          // Phone and touch: buttons reach the 44px target (T38; they were 40px).
          // error.main is the solid fill (3:1 as text on a card): a button that is only text uses the text token (T38, F6).
          root: ({ ownerState }) => ({
            minHeight: "var(--control-height-sm)",
            [PHONE_OR_TOUCH]: { minHeight: "var(--hit-target-min)" },
            ...(ownerState.color === "error" && ownerState.variant !== "contained" ? { color: "var(--color-danger)" } : {}),
          }),
          sizeMedium: { minHeight: "var(--control-height-md)", [PHONE_OR_TOUCH]: { minHeight: "var(--hit-target-min)" } },
        },
      },
      MuiOutlinedInput: {
        // A text field is at least a 44px target on a phone or a touch screen (T38, F3).
        styleOverrides: {
          root: { [PHONE_OR_TOUCH]: { minHeight: "var(--control-height-md)" } },
        },
      },
      MuiDialog: {
        styleOverrides: {
          paper: { borderRadius: "var(--radius-xl)", boxShadow: "var(--shadow-3)" },
        },
      },
      MuiBackdrop: {
        styleOverrides: {
          root: ({ ownerState }) => (ownerState.invisible ? {} : { backgroundColor: "var(--color-overlay)" }),
        },
      },
      MuiTooltip: {
        defaultProps: { enterDelay: 400 },
        styleOverrides: {
          tooltip: {
            background: "var(--color-surface-raised)",
            color: "var(--color-text)",
            fontSize: "var(--font-size-sm)",
            borderRadius: "var(--radius-lg)",
            boxShadow: "var(--shadow-2)",
            border: "1px solid var(--color-border)",
          },
        },
      },
      MuiMenu: {
        styleOverrides: {
          paper: { borderRadius: "var(--radius-lg)", boxShadow: "var(--shadow-2)" },
        },
      },
      MuiAlert: {
        styleOverrides: {
          standard: ({ ownerState }) => {
            const background = standardAlertBackground[String(ownerState.colorSeverity)];
            return background === undefined ? {} : { background, color: "var(--color-text)" };
          },
        },
      },
    },
  });
};
