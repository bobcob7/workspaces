#!/usr/bin/env node
// Computes WCAG 2.x contrast ratios for every token pair the guidelines rely on,
// for each theme x scheme in tokens.css. No dependencies.
// Usage: node docs/ui/contrast.mjs [path/to/tokens.css] [--markdown]
// Exits 1 when a required pair falls below its minimum.
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const args = process.argv.slice(2);
const markdown = args.includes("--markdown");
const file = args.find((a) => !a.startsWith("--")) ?? join(dirname(fileURLToPath(import.meta.url)), "tokens.css");
const css = readFileSync(file, "utf8").replace(/\/\*[\s\S]*?\*\//g, "");

// Top-level blocks only (media blocks hold no colours).
const blocks = [];
for (const m of css.matchAll(/(?<=^|\})\s*([^{}@]+?)\s*\{([^{}]*)\}/g)) {
  const vars = {};
  for (const d of m[2].matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)) vars[d[1]] = d[2].trim();
  blocks.push({ selector: m[1].replace(/\s+/g, " "), vars });
}
const pick = (pred) => Object.assign({}, ...blocks.filter((b) => pred(b.selector)).map((b) => b.vars));
const resolve = (theme, scheme) => {
  const base = pick((s) => s.startsWith(":root"));
  const themed = theme === "dark" ? {} : pick((s) => s === `[data-theme="${theme}"]`);
  const schemed = pick((s) => s === `[data-theme="${theme}"][data-scheme="${scheme}"]`);
  return { ...base, ...themed, ...schemed };
};

const hex = (v) => {
  const m = /^#([0-9a-f]{6})$/i.exec(v ?? "");
  if (!m) throw new Error(`not a 6-digit hex colour: ${v}`);
  return [0, 2, 4].map((i) => parseInt(m[1].slice(i, i + 2), 16) / 255);
};
const lum = (v) => {
  const [r, g, b] = hex(v).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const ratio = (a, b) => {
  const [l1, l2] = [lum(a), lum(b)].sort((x, y) => y - x);
  return (l1 + 0.05) / (l2 + 0.05);
};

const surfaces = ["bg", "surface", "surface-raised", "surface-sunken", "surface-hover", "surface-selected"].map((s) => `--color-${s}`);
const statuses = ["working", "needs-input", "idle", "done", "starting", "stopped", "running", "pending", "unknown"].map((s) => `--status-${s}`);
const pairs = []; // [fg, bg, min, kind]
const text = (fg, bgs, min = 4.5) => bgs.forEach((bg) => pairs.push([fg, bg, min, "text"]));
const ui = (fg, bgs) => bgs.forEach((bg) => pairs.push([fg, bg, 3, "non-text"]));
text("--color-text", [...surfaces, "--color-accent-subtle", "--color-danger-subtle", "--color-warning-subtle", "--color-success-subtle"]);
text("--color-text-muted", surfaces);
text("--color-accent", ["--color-bg", "--color-surface", "--color-surface-raised", "--color-surface-hover", "--color-accent-subtle"]);
for (const s of ["success", "warning", "danger", "info"]) text(`--color-${s}`, ["--color-bg", "--color-surface", "--color-surface-raised", `--color-${s}-subtle`]);
text("--color-text-on-accent", ["--color-accent-solid", "--color-accent-solid-hover"]);
text("--color-text-on-danger", ["--color-danger-solid", "--color-danger-solid-hover"]);
for (const s of statuses) text(s, ["--color-bg", "--color-surface", "--color-surface-raised", "--color-surface-selected"]);
text("--color-text-on-accent", ["--status-needs-input"]); // rail badge text
ui("--color-border-strong", ["--color-bg", "--color-surface", "--color-surface-raised"]);
ui("--color-focus-ring", ["--color-bg", "--color-surface", "--color-surface-raised", "--color-surface-selected"]);
ui("--color-accent-solid", ["--color-surface", "--color-surface-raised"]);
ui("--color-danger-solid", ["--color-surface", "--color-surface-raised"]);
text("--color-terminal-fg", ["--color-terminal-bg", "--color-terminal-selection"]);
text("--color-text", ["--color-highlight"]);
ui("--color-terminal-cursor", ["--color-terminal-bg"]);
pairs.push(["--color-text-disabled", "--color-surface", 0, "info (exempt: inactive control)"]);

let failures = 0;
const rows = [];
for (const theme of ["dark", "light"]) {
  for (const scheme of ["default", "contrast", "graphite"]) {
    const t = resolve(theme, scheme);
    for (const [fg, bg, min, kind] of pairs) {
      const r = ratio(t[fg], t[bg]);
      const ok = r >= min;
      if (!ok) failures++;
      rows.push({ theme, scheme, fg, bg, fgv: t[fg], bgv: t[bg], r, min, kind, ok });
    }
  }
}
if (markdown) {
  const combos = [...new Set(rows.map((x) => `${x.theme}/${x.scheme}`))];
  console.log(`| Foreground | Background | Use | Min | ${combos.join(" | ")} |`);
  console.log(`|---|---|---|---:|${combos.map(() => "---:").join("|")}|`);
  for (let i = 0; i < pairs.length; i++) {
    const cells = combos.map((c) => rows.find((x) => `${x.theme}/${x.scheme}` === c && x.fg === pairs[i][0] && x.bg === pairs[i][1] && x.kind === pairs[i][3]));
    const fmt = (x) => (x.ok ? x.r.toFixed(2) : `**${x.r.toFixed(2)} FAIL**`);
    console.log(`| \`${pairs[i][0]}\` | \`${pairs[i][1]}\` | ${pairs[i][3]} | ${pairs[i][2] || "—"} | ${cells.map(fmt).join(" | ")} |`);
  }
} else {
  for (const x of rows) if (!x.ok || args.includes("--all")) console.log(`${x.ok ? "ok  " : "FAIL"} ${x.theme}/${x.scheme} ${x.fg} ${x.fgv} on ${x.bg} ${x.bgv}: ${x.r.toFixed(2)} (min ${x.min}, ${x.kind})`);
  console.log(`${rows.length} pairs, ${failures} below minimum`);
}
process.exit(failures > 0 ? 1 : 0);
