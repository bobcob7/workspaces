import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

/**
 * The token guard (T35): the app's stylesheets take every colour, z-index, duration and alias from tokens.css.
 * A literal or a legacy alias fails with the file and line; so does a var() fallback, which would hide a missing token.
 * Each exception is listed by file and exact line text, with the reason it stays.
 */

// The stylesheets are read as text from disk: Vitest's `?raw` import of a CSS module returns its class map, not its text.
// `import.meta.url` is kept in a variable: Vite rewrites `new URL(…, import.meta.url)` written inline in a test.
const testFile = import.meta.url;
const srcRoot = fileURLToPath(new URL("../", testFile));

const isGuarded = (name: string): boolean => name.endsWith(".module.css") || name === "index.css";

const guardedSheets = (dir: string): string[] =>
  readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) return guardedSheets(path);
    return isGuarded(entry.name) ? [path] : [];
  });

/** Sheet path relative to src (e.g. `features/agents/EntryPane.module.css`) → its text. */
const sheetsFromDisk = (): Record<string, string> =>
  Object.fromEntries(
    guardedSheets(srcRoot).map((path) => [relative(srcRoot, path), readFileSync(path, "utf8")]),
  );

const RULES: readonly { readonly name: string; readonly pattern: RegExp }[] = [
  { name: "hex colour", pattern: /#[0-9a-fA-F]{3,8}\b/ },
  { name: "rgb()/rgba()", pattern: /rgba?\(/ },
  { name: "hsl()/hsla()", pattern: /hsla?\(/ },
  { name: "z-index number", pattern: /z-index:\s*-?\d/ },
  { name: "duration in ms", pattern: /\d+ms\b/ },
  {
    name: "legacy alias",
    pattern: /var\(--(bg|panel|panel-raised|border|text|text-muted|accent|selected|danger)\)/,
  },
  { name: "var() fallback", pattern: /var\(--[a-z0-9-]+\s*,/ },
];

/** File (relative to src) → exact line text (trimmed) that may stay, each with a reason. Empty: nothing is exempt. */
const ALLOWLIST: Record<string, readonly string[]> = {};

describe("stylesheets use tokens only", () => {
  const sheets = sheetsFromDisk();

  it("covers the global index.css and App.module.css as well as every module", () => {
    expect(Object.keys(sheets)).toEqual(expect.arrayContaining(["index.css", "App.module.css"]));
  });

  it("has no literal colour, z-index, duration, legacy alias or var() fallback", () => {
    const failures: string[] = [];
    for (const [file, source] of Object.entries(sheets)) {
      source.split("\n").forEach((line, index) => {
        if (ALLOWLIST[file]?.includes(line.trim())) return;
        for (const rule of RULES) {
          if (rule.pattern.test(line)) {
            failures.push(`${file}:${index + 1} (${rule.name}): ${line.trim()}`);
          }
        }
      });
    }
    expect(failures).toEqual([]);
  });
});
