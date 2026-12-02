import { useTheme } from "@mui/material";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { type JSX } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { installTokenStyles } from "../test/theme";
import {
  AppThemeProvider,
  readScheme,
  readThemePreference,
  resolveTheme,
  SCHEME_KEY,
  THEME_KEY,
  useThemeControls,
} from "./useTheme";

const DARK_QUERY = "(prefers-color-scheme: dark)";

const Probe = (): JSX.Element => {
  const controls = useThemeControls();
  const muiTheme = useTheme();
  return (
    <div>
      <p>{`resolved ${controls.resolved} palette ${muiTheme.palette.mode}`}</p>
      <button type="button" onClick={() => controls.setPreference("light")}>
        Light
      </button>
      <button type="button" onClick={() => controls.setPreference("system")}>
        System
      </button>
      <button type="button" onClick={() => controls.setScheme("graphite")}>
        Graphite
      </button>
    </div>
  );
};

interface FakeSystemTheme {
  readonly setSystemDark: (dark: boolean) => void;
}

/** A matchMedia stub whose dark-scheme query can be changed by the test, like the OS switching theme. */
const stubSystemDark = (initialDark: boolean): FakeSystemTheme => {
  let dark = initialDark;
  const listeners = new Set<(event: MediaQueryListEvent) => void>();
  window.matchMedia = ((query: string) => ({
    get matches(): boolean {
      return query === DARK_QUERY ? dark : false;
    },
    media: query,
    onchange: null,
    addEventListener: (_type: string, listener: (event: MediaQueryListEvent) => void) => listeners.add(listener),
    removeEventListener: (_type: string, listener: (event: MediaQueryListEvent) => void) => listeners.delete(listener),
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  })) as typeof window.matchMedia;
  return {
    setSystemDark: (next) => {
      dark = next;
      act(() => {
        for (const listener of listeners) {
          listener({ matches: next, media: DARK_QUERY } as MediaQueryListEvent);
        }
      });
    },
  };
};

const renderProvider = (): void => {
  render(
    <AppThemeProvider>
      <Probe />
    </AppThemeProvider>,
  );
};

describe("AppThemeProvider", () => {
  const originalMatchMedia = window.matchMedia;
  let removeTokenStyles: () => void;

  beforeEach(() => {
    localStorage.clear();
    delete document.documentElement.dataset.theme;
    delete document.documentElement.dataset.scheme;
    document.documentElement.style.colorScheme = "";
    removeTokenStyles = installTokenStyles();
    stubSystemDark(true);
  });

  afterEach(() => {
    removeTokenStyles();
    window.matchMedia = originalMatchMedia;
    vi.restoreAllMocks();
  });

  it("sets data-theme and stores ws.theme when the user picks Light", async () => {
    renderProvider();
    await userEvent.click(screen.getByRole("button", { name: "Light" }));
    expect(document.documentElement.dataset.theme).toBe("light");
    expect(localStorage.getItem(THEME_KEY)).toBe("light");
  });

  it("sets data-scheme and stores ws.scheme when the user picks Graphite", async () => {
    renderProvider();
    await userEvent.click(screen.getByRole("button", { name: "Graphite" }));
    expect(document.documentElement.dataset.scheme).toBe("graphite");
    expect(localStorage.getItem(SCHEME_KEY)).toBe("graphite");
  });

  it("rebuilds the MUI palette from the theme that is now applied", async () => {
    renderProvider();
    expect(screen.getByText("resolved dark palette dark")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Light" }));
    expect(screen.getByText("resolved light palette light")).toBeInTheDocument();
  });

  it("follows a change of the system colour scheme while the preference is System", () => {
    const system = stubSystemDark(true);
    renderProvider();
    expect(document.documentElement.dataset.theme).toBe("dark");
    system.setSystemDark(false);
    expect(document.documentElement.dataset.theme).toBe("light");
    expect(screen.getByText("resolved light palette light")).toBeInTheDocument();
  });

  it("applies the stored preference and scheme on mount", () => {
    localStorage.setItem(THEME_KEY, "light");
    localStorage.setItem(SCHEME_KEY, "contrast");
    renderProvider();
    expect(document.documentElement.dataset.theme).toBe("light");
    expect(document.documentElement.dataset.scheme).toBe("contrast");
  });

  it("still applies the theme when storage throws on write", async () => {
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("quota exceeded");
    });
    renderProvider();
    await userEvent.click(screen.getByRole("button", { name: "Light" }));
    expect(document.documentElement.dataset.theme).toBe("light");
  });

  it("paints the theme-color meta for the resolved theme with the surface token", async () => {
    const lightMeta = document.createElement("meta");
    lightMeta.setAttribute("name", "theme-color");
    lightMeta.setAttribute("media", "(prefers-color-scheme: light)");
    lightMeta.setAttribute("content", "#000000");
    document.head.append(lightMeta);
    try {
      renderProvider();
      await userEvent.click(screen.getByRole("button", { name: "Light" }));
      expect(lightMeta.content).toBe("#ffffff");
    } finally {
      lightMeta.remove();
    }
  });
});

describe("theme preference and scheme readers", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("reads system when ws.theme is missing or invalid", () => {
    expect(readThemePreference()).toBe("system");
    localStorage.setItem(THEME_KEY, "purple");
    expect(readThemePreference()).toBe("system");
  });

  it("reads default when ws.scheme is missing or invalid", () => {
    expect(readScheme()).toBe("default");
    localStorage.setItem(SCHEME_KEY, "neon");
    expect(readScheme()).toBe("default");
  });

  it("resolves System from the operating system and explicit choices as they are", () => {
    expect(resolveTheme("system", true)).toBe("dark");
    expect(resolveTheme("system", false)).toBe("light");
    expect(resolveTheme("light", true)).toBe("light");
    expect(resolveTheme("dark", false)).toBe("dark");
  });
});
