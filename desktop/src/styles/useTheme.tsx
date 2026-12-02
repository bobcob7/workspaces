import { CssBaseline, ThemeProvider } from "@mui/material";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useState,
  type JSX,
  type ReactNode,
} from "react";
import { buildMuiTheme, cssTokenReader } from "./muiTheme";
import { useReducedMotion } from "./useReducedMotion";

export type ThemePreference = "system" | "light" | "dark";
export type Scheme = "default" | "contrast" | "graphite";

export const THEME_KEY = "ws.theme";
export const SCHEME_KEY = "ws.scheme";

const PREFERENCES: readonly ThemePreference[] = ["system", "light", "dark"];
const SCHEMES: readonly Scheme[] = ["default", "contrast", "graphite"];
const DARK_QUERY = "(prefers-color-scheme: dark)";

const readStored = <T extends string>(key: string, allowed: readonly T[], fallback: T): T => {
  try {
    const value = localStorage.getItem(key);
    return allowed.find((candidate) => candidate === value) ?? fallback;
  } catch {
    return fallback;
  }
};

const writeStored = (key: string, value: string): void => {
  try {
    localStorage.setItem(key, value);
  } catch {
    // Storage is unavailable: the choice still applies for this session.
  }
};

/** Invalid, missing or unreadable storage means "system". */
export const readThemePreference = (): ThemePreference => readStored(THEME_KEY, PREFERENCES, "system");

/** Invalid, missing or unreadable storage means "default". */
export const readScheme = (): Scheme => readStored(SCHEME_KEY, SCHEMES, "default");

export const resolveTheme = (preference: ThemePreference, systemDark: boolean): "light" | "dark" => {
  if (preference === "system") {
    return systemDark ? "dark" : "light";
  }
  return preference;
};

const systemDarkQuery = (): MediaQueryList | undefined => window.matchMedia?.(DARK_QUERY);

/**
 * Sets the resolved theme and scheme on <html>, and the theme-color meta that matches the resolved theme
 * to the surface colour. The meta is left alone when the token cannot be read (jsdom).
 */
export const applyTheme = (resolved: "light" | "dark", scheme: Scheme): void => {
  const root = document.documentElement;
  root.dataset.theme = resolved;
  root.dataset.scheme = scheme;
  root.style.colorScheme = resolved;
  const surface = cssTokenReader("--color-surface");
  const meta = document.querySelector<HTMLMetaElement>(
    `meta[name="theme-color"][media="(prefers-color-scheme: ${resolved})"]`,
  );
  if (meta !== null && surface !== "") {
    meta.content = surface;
  }
};

export interface ThemeControls {
  readonly preference: ThemePreference;
  readonly scheme: Scheme;
  readonly resolved: "light" | "dark";
  readonly setPreference: (preference: ThemePreference) => void;
  readonly setScheme: (scheme: Scheme) => void;
}

const ThemeControlsContext = createContext<ThemeControls | null>(null);

export const AppThemeProvider = ({ children }: { readonly children: ReactNode }): JSX.Element => {
  const [preference, setPreferenceState] = useState<ThemePreference>(readThemePreference);
  const [scheme, setSchemeState] = useState<Scheme>(readScheme);
  const [systemDark, setSystemDark] = useState<boolean>(() => systemDarkQuery()?.matches ?? true);
  // Bumped after applyTheme ran, so the MUI theme is rebuilt from the tokens of the theme now on <html>.
  const [appliedVersion, setAppliedVersion] = useState(0);
  const reducedMotion = useReducedMotion();
  const resolved = resolveTheme(preference, systemDark);

  useEffect(() => {
    const query = systemDarkQuery();
    if (preference !== "system" || query === undefined) {
      return undefined;
    }
    const onChange = (event: MediaQueryListEvent): void => setSystemDark(event.matches);
    setSystemDark(query.matches);
    query.addEventListener("change", onChange);
    return () => query.removeEventListener("change", onChange);
  }, [preference]);

  useLayoutEffect(() => {
    applyTheme(resolved, scheme);
    setAppliedVersion((version) => version + 1);
  }, [resolved, scheme]);

  // appliedVersion is read by no one below: it only forces the rebuild after applyTheme.
  const theme = useMemo(
    () => buildMuiTheme(cssTokenReader, { reducedMotion }),
    [resolved, scheme, reducedMotion, appliedVersion],
  );

  const setPreference = useCallback((next: ThemePreference): void => {
    setPreferenceState(next);
    writeStored(THEME_KEY, next);
  }, []);

  const setScheme = useCallback((next: Scheme): void => {
    setSchemeState(next);
    writeStored(SCHEME_KEY, next);
  }, []);

  const controls = useMemo<ThemeControls>(
    () => ({ preference, scheme, resolved, setPreference, setScheme }),
    [preference, scheme, resolved, setPreference, setScheme],
  );

  return (
    <ThemeControlsContext.Provider value={controls}>
      <ThemeProvider theme={theme}>
        <CssBaseline />
        {children}
      </ThemeProvider>
    </ThemeControlsContext.Provider>
  );
};

export const useThemeControls = (): ThemeControls => {
  const controls = useContext(ThemeControlsContext);
  if (controls === null) {
    throw new Error("useThemeControls must be used inside AppThemeProvider");
  }
  return controls;
};
