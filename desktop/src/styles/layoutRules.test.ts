import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

/**
 * jsdom has no layout, so the layout fixes of T38 (tap targets, page scroll, the bottom bar) are checked as rules in
 * the stylesheets. The measured results are in docs/design/ui-ux/impl-check.md (Playwright).
 */
const testFile = import.meta.url;
const srcRoot = fileURLToPath(new URL("../", testFile));
const read = (path: string): string => readFileSync(join(srcRoot, path), "utf8");

/** The declarations of the first rule whose selector list is exactly `selector`, inside the phone-and-touch media block when `phone`. */
const rule = (css: string, selector: string, phone = false): string => {
  const source = phone
    ? (css.match(/@media \(max-width: 720px\), \(pointer: coarse\) \{([\s\S]*?)\n\}\n/g) ?? []).join("\n")
    : css;
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  return new RegExp(`(?:^|\\n)\\s*${escaped}\\s*\\{([^}]*)\\}`).exec(source)?.[1] ?? "";
};

const modules = (dir: string): string[] =>
  readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) return modules(path);
    return entry.name.endsWith(".module.css") ? [path] : [];
  });

describe("layout rules", () => {
  it("draws a chip as tall as a control on a phone or touch screen (no 24px chip)", () => {
    const chip = rule(read("ui/chips.module.css"), ".chip", true);
    expect(chip).toContain("min-height: var(--hit-target-min)");
    expect(chip).toContain("min-width: var(--hit-target-min)");
  });

  it("makes each segment of a SegmentedControl a 44px target on a phone or touch screen", () => {
    const declarations = rule(read("ui/SegmentedControl.module.css"), ".sm .button,\n  .md .button", true);
    expect(declarations).toContain("height: var(--hit-target-min)");
    expect(declarations).toContain("min-width: var(--hit-target-min)");
  });

  it("makes the file:line links of a report and the loop run link 40px targets on a phone", () => {
    expect(rule(read("features/reviews/Report.module.css"), ".anchor", true)).toContain("min-height: var(--hit-target-min)");
    expect(rule(read("features/loops/LoopsPane.module.css"), ".link", true)).toContain("min-height: var(--hit-target-min)");
  });

  it("makes the Inbox card's agent link a full-height target on a phone", () => {
    expect(rule(read("features/inbox/Inbox.module.css"), ".agent", true)).toContain("min-height: var(--hit-target-min)");
  });

  it("keeps the page from scrolling: the list column and the pane scroll inside the body", () => {
    const app = read("App.module.css");
    expect(rule(app, ".sidebar")).toContain("overflow-y: auto");
    expect(rule(app, ".main")).toContain("overflow-y: auto");
  });

  it("takes the visually hidden text out of the flow of a scrolling column", () => {
    // An absolute caption in an unpositioned scroller lengthened the whole page.
    expect(read("index.css")).toMatch(/\.sr-only \{ position: fixed;/);
  });

  it("clears the fixed bottom bar with padding on the detail pane and on the list column", () => {
    expect(read("features/rail/BottomNav.module.css")).toContain(":global([data-has-bottom-nav] #main)");
    expect(read("App.module.css")).toMatch(/:global\(\[data-has-bottom-nav\]\) \.sidebar \{\s*padding-bottom: calc\(var\(--bottom-nav-height\)/);
  });

  it("hides the pane wrapper that is not shown on a phone, so it takes no height", () => {
    const app = read("App.module.css");
    expect(app).toContain('.body[data-narrow-pane="detail"] .area > div > div:has(> .sidebar)');
    expect(app).toContain('.body[data-narrow-pane="list"] .area > div > div:has(> .main)');
  });

  it("drops the Ctrl Enter hint on a phone so the Post review label stays on one line", () => {
    expect(rule(read("features/reviews/ActionDialogs.module.css"), ".hint", true)).toContain("display: none");
  });

  it("never writes a bare #id selector in a CSS module: it would be hashed and never match", () => {
    const offenders = modules(srcRoot).flatMap((path) =>
      readFileSync(path, "utf8")
        .split("\n")
        .map((line, index) => ({ line, index }))
        .filter(({ line }) => /^[^{/*]*#[a-z][\w-]*/i.test(line) && !/:global\([^)]*#[a-z]/i.test(line) && !/^\s*(\/\*|\*|\/\/)/.test(line))
        .map(({ index }) => `${path.slice(srcRoot.length)}:${index + 1}`),
    );
    expect(offenders).toEqual([]);
  });
});
