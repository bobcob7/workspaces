import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

// Not inlined into new URL(): Vite rewrites that pattern as an asset URL.
const testFile = import.meta.url;
const here = fileURLToPath(new URL("./", testFile));

/** Where a file in ui/ may import from besides its own folder: design tokens and the dependency-free notice types. */
const allowed = (specifier: string): boolean =>
  !specifier.startsWith(".") || specifier.startsWith("./") || specifier.startsWith("../styles/") || specifier === "../notice";

/** Every module specifier a source file imports or re-exports, across lines. */
const importsOf = (source: string): string[] =>
  [...source.matchAll(/(?:^|\n)\s*(?:import|export)\b[^;]*?\bfrom\s*["']([^"']+)["']|(?:^|\n)\s*import\s*["']([^"']+)["']/g)].map(
    (m) => m[1] ?? m[2] ?? "",
  );

const sources = (): string[] =>
  readdirSync(here, { withFileTypes: true })
    .map((entry) => entry.name)
    .filter((name) => /\.(ts|tsx)$/.test(name) && !/\.test\.(ts|tsx)$/.test(name));

describe("ui/ layering", () => {
  it("reads the imports of a multi-line import, a re-export and a bare import", () => {
    const source = 'import {\n  a,\n} from "../features/ui/uiSlice";\nexport type { T } from "../store";\nimport "../api";\nimport x from "./x";\n';
    expect(importsOf(source)).toEqual(["../features/ui/uiSlice", "../store", "../api", "./x"]);
  });

  it("flags an import of the store, api or features and allows styles, notice and siblings", () => {
    expect(["../features/ui/uiSlice", "../store", "../api", "../thunk", "../undo", "./icons", "../styles/breakpoints", "../notice", "react", "@mui/material"].filter((s) => !allowed(s))).toEqual([
      "../features/ui/uiSlice",
      "../store",
      "../api",
      "../thunk",
      "../undo",
    ]);
  });

  it("no non-test file in ui/ imports from features, the store, the api or anything above ui/", () => {
    const files = sources();
    expect(files.length).toBeGreaterThan(10);
    const offenders = files.flatMap((file) =>
      importsOf(readFileSync(join(here, file), "utf8"))
        .filter((specifier) => !allowed(specifier))
        .map((specifier) => `${file} imports ${specifier}`),
    );
    expect(offenders).toEqual([]);
  });
});
