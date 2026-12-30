import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

/** `import.meta.url` is kept in a variable: Vite rewrites `new URL(…, import.meta.url)` written inline. */
const here = import.meta.url;
const css = readFileSync(new URL("./ConversationView.module.css", here), "utf8");
const rule = (selector: string): string => css.match(new RegExp(`${selector.replace(".", "\\.")}\\s*\\{([^}]*)\\}`))?.[1] ?? "";

describe("approval input (jsdom has no layout, so the CSS is read)", () => {
  it("scrolls a long input in a box of its own, so Deny stays near", () => {
    const box = rule(".approvalInput");
    expect(box).toMatch(/max-height:\s*40vh/);
    expect(box).toMatch(/overflow-y:\s*auto/);
    expect(box).toMatch(/white-space:\s*pre-wrap/);
    expect(box).toMatch(/overflow-wrap:\s*anywhere/);
    // The column is a flex column: without this the box would be squashed, not scrolled.
    expect(box).toMatch(/flex:\s*none/);
  });
});
