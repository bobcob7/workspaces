import { readFileSync } from "node:fs";
import type { Theme } from "@mui/material";
import { buildMuiTheme } from "../styles/muiTheme";

/** `import.meta.url` is kept in a variable: Vite rewrites `new URL(…, import.meta.url)` written inline. */
const here = import.meta.url;
const tokensFile = new URL("../styles/tokens.css", here);
const tokensCss = readFileSync(tokensFile, "utf8");

/**
 * The declarations of the top-level `:root` blocks (the dark values and the alias block).
 * Media-query overrides are indented, so the leading-column match skips them.
 */
const rootDeclarations = (css: string): Map<string, string> => {
  const declarations = new Map<string, string>();
  for (const block of css.matchAll(/^:root[^{]*\{([^}]*)\}/gm)) {
    for (const declaration of (block[1] ?? "").matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)) {
      declarations.set(declaration[1] ?? "", (declaration[2] ?? "").trim());
    }
  }
  return declarations;
};

const rootTokens = rootDeclarations(tokensCss);

/** The dark theme built from the real token values; jsdom has no stylesheet cascade, so tests read the file. */
export const testTheme: Theme = buildMuiTheme((name) => rootTokens.get(name) ?? "", { mode: "dark" });

/**
 * Puts the real tokens.css into the document so `getComputedStyle` resolves them (jsdom reads no stylesheet otherwise).
 * Call it in `beforeEach`; the returned function removes the element.
 */
export const installTokenStyles = (): (() => void) => {
  const style = document.createElement("style");
  style.textContent = tokensCss;
  document.head.append(style);
  return () => style.remove();
};
