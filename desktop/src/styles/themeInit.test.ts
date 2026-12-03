import { readFileSync } from "node:fs";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

/** `import.meta.url` is kept in a variable: Vite rewrites `new URL(…, import.meta.url)` written inline. */
const here = import.meta.url;
const source = readFileSync(new URL("../../public/theme-init.js", here), "utf8");

const stubSystemDark = (dark: boolean): void => {
  window.matchMedia = ((query: string) => ({
    matches: query === "(prefers-color-scheme: dark)" ? dark : false,
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  })) as unknown as typeof window.matchMedia;
};

/** Runs the classic script the way the browser runs it before the first paint. */
const runThemeInit = (): void => {
  new Function(source)();
};

describe("public/theme-init.js", () => {
  const originalMatchMedia = window.matchMedia;

  beforeEach(() => {
    localStorage.clear();
    delete document.documentElement.dataset.theme;
    delete document.documentElement.dataset.scheme;
    document.documentElement.style.colorScheme = "";
  });

  afterEach(() => {
    window.matchMedia = originalMatchMedia;
    vi.restoreAllMocks();
  });

  it("applies dark and the default scheme when nothing is stored and the system is dark", () => {
    stubSystemDark(true);
    runThemeInit();
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(document.documentElement.dataset.scheme).toBe("default");
  });

  it("applies light when nothing is stored and the system is light", () => {
    stubSystemDark(false);
    runThemeInit();
    expect(document.documentElement.dataset.theme).toBe("light");
  });

  it("applies the stored light theme even when the system is dark", () => {
    stubSystemDark(true);
    localStorage.setItem("ws.theme", "light");
    runThemeInit();
    expect(document.documentElement.dataset.theme).toBe("light");
  });

  it("applies the stored high-contrast scheme", () => {
    stubSystemDark(true);
    localStorage.setItem("ws.scheme", "contrast");
    runThemeInit();
    expect(document.documentElement.dataset.scheme).toBe("contrast");
  });

  it("falls back to system and default for values that are not allowed", () => {
    stubSystemDark(false);
    localStorage.setItem("ws.theme", "purple");
    localStorage.setItem("ws.scheme", "neon");
    runThemeInit();
    expect(document.documentElement.dataset.theme).toBe("light");
    expect(document.documentElement.dataset.scheme).toBe("default");
  });

  it("falls back to system and default when storage throws on read", () => {
    stubSystemDark(true);
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("storage disabled");
    });
    runThemeInit();
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(document.documentElement.dataset.scheme).toBe("default");
  });

  it("sets the inline colour-scheme to match the resolved theme", () => {
    stubSystemDark(false);
    localStorage.setItem("ws.theme", "dark");
    runThemeInit();
    expect(document.documentElement.style.colorScheme).toBe("dark");
  });
});
