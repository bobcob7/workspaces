import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

/** `import.meta.url` is kept in a variable: Vite rewrites `new URL(…, import.meta.url)` written inline. */
const here = import.meta.url;
const css = readFileSync(new URL("./ReviewsList.module.css", here), "utf8");
const rule = (selector: string): string => css.match(new RegExp(`${selector.replace(".", "\\.")}\\s*\\{([^}]*)\\}`))?.[1] ?? "";

describe("ReviewsList row detail (jsdom has no layout, so the CSS is read)", () => {
  it("wraps onto further lines instead of cutting the summary", () => {
    const detail = rule(".rowDetail");
    expect(detail).toMatch(/flex-wrap:\s*wrap/);
    expect(detail).toMatch(/white-space:\s*normal/);
  });
});
