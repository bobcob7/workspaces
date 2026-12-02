import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

/**
 * Repo files are read from disk: the app copy of the tokens must match the canonical one byte for byte.
 * `import.meta.url` is kept in a variable: Vite rewrites `new URL(…, import.meta.url)` written inline in a test to an http /@fs URL.
 */
const testFile = import.meta.url;
const repoFile = (relative: string): URL => new URL(relative, testFile);

describe("design tokens", () => {
  it("the app's tokens.css is byte-identical to docs/ui/tokens.css", () => {
    expect(readFileSync(repoFile("./tokens.css"), "utf8")).toBe(
      readFileSync(repoFile("../../../docs/ui/tokens.css"), "utf8"),
    );
  });

  it("every token pair passes the contrast check", () => {
    const contrastPath = repoFile("../../../docs/ui/contrast.mjs").pathname;
    const tokensPath = repoFile("./tokens.css").pathname;
    // The checker exits 1 when any pair is below its minimum, so execFileSync throws in that case.
    const output = execFileSync("node", [contrastPath, tokensPath], { encoding: "utf8" });
    expect(output).toMatch(/, 0 below minimum/);
  });
});
