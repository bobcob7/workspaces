#!/usr/bin/env node
// Computes WCAG 2.x contrast ratios for every token pair the guidelines rely on,
// for each theme x scheme in tokens.css. No dependencies.
// Usage: node docs/ui/contrast.mjs [path/to/tokens.css] [--all] [--markdown]
//        node docs/ui/contrast.mjs --self-test
// Exits 1 when a pair is below its minimum, an expected theme x scheme block is
// missing, a token a pair needs does not resolve, a colour token is covered by
// no pair, or a selector this script does not understand appears.
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const THEMES = ["dark", "light"];
const SCHEMES = ["default", "contrast", "graphite"];
const TEXT_MIN = 4.5;
const TEXT_MIN_CONTRAST = 7; // the `contrast` scheme promises 7:1 on text (contrast.md)
const NON_TEXT_MIN = 3;

// Selectors tokens.css may use at the top level. Anything else is an error.
const ROOT = ":root";
const DARK_BASE = ':root, [data-theme="dark"]';
const themeSel = (t) => `[data-theme="${t}"]`;
const schemeSel = (t, s) => `[data-theme="${t}"][data-scheme="${s}"]`;
// Blocks that must exist (the default scheme has no block of its own).
const REQUIRED = [
  DARK_BASE,
  themeSel("light"),
  ...THEMES.flatMap((t) => SCHEMES.filter((s) => s !== "default").map((s) => schemeSel(t, s))),
];

// ---- Pairs --------------------------------------------------------------
const surfaces = ["bg", "surface", "surface-raised", "surface-sunken", "surface-hover", "surface-selected"].map((s) => `--color-${s}`);
const statuses = ["working", "needs-input", "idle", "done", "starting", "stopped", "running", "pending", "unknown"].map((s) => `--status-${s}`);
const pairs = []; // [fg, bg, min, kind]; a text pair's min is TEXT_MIN_CONTRAST in the contrast scheme
const text = (fg, bgs) => bgs.forEach((bg) => pairs.push([fg, bg, TEXT_MIN, "text"]));
const ui = (fg, bgs) => bgs.forEach((bg) => pairs.push([fg, bg, NON_TEXT_MIN, "non-text"]));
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

// Colour tokens that no pair covers, each with the reason. A new hex colour token
// that is in neither the pairs nor this list makes the script fail.
const UNCHECKED = {
  "--color-border": "decorative divider; the strong border carries the 3:1 pair",
};

// ---- CSS ----------------------------------------------------------------
// Splits tokens.css into top-level blocks. Returns { blocks, errors }.
// Nested blocks are only accepted inside @media, which must hold no colour tokens.
export function parseBlocks(source) {
  const css = source.replace(/\/\*[\s\S]*?\*\//g, "");
  const blocks = [];
  const errors = [];
  let depth = 0;
  let start = 0;
  let prelude = "";
  let bodyStart = 0;
  for (let i = 0; i < css.length; i++) {
    const c = css[i];
    if (c === "{") {
      if (depth === 0) {
        prelude = css.slice(start, i).trim().replace(/\s+/g, " ").replace(/\s*,\s*/g, ", ");
        bodyStart = i + 1;
      }
      depth++;
    } else if (c === "}") {
      depth--;
      if (depth < 0) {
        errors.push("unbalanced '}' in tokens.css");
        depth = 0;
        start = i + 1;
      } else if (depth === 0) {
        const body = css.slice(bodyStart, i);
        if (prelude.startsWith("@")) {
          if (!prelude.startsWith("@media")) errors.push(`unsupported at-rule "${prelude}"`);
          else if (/--(?:color|status)-[\w-]+\s*:/.test(body)) errors.push(`colour token inside "${prelude}" is not checked; move it to a theme block`);
        } else {
          const vars = {};
          for (const d of body.matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)) vars[d[1]] = d[2].trim();
          blocks.push({ selector: prelude, vars });
        }
        start = i + 1;
      }
    } else if (depth === 0 && c === ";") {
      start = i + 1; // a top-level statement such as @import
    }
  }
  if (depth !== 0) errors.push("unbalanced '{' in tokens.css");
  const known = new Set([ROOT, ...REQUIRED]);
  for (const b of blocks) if (!known.has(b.selector)) errors.push(`selector not understood: ${b.selector}`);
  for (const sel of REQUIRED) if (!blocks.some((b) => b.selector === sel)) errors.push(`missing block: ${sel}`);
  return { blocks, errors };
}

// Cascade for one theme x scheme: :root and the dark base, then the theme, then the scheme.
function resolve(blocks, theme, scheme) {
  const get = (...sels) => Object.assign({}, ...blocks.filter((b) => sels.includes(b.selector)).map((b) => b.vars));
  const base = get(ROOT, DARK_BASE);
  const themed = theme === "dark" ? {} : get(themeSel(theme));
  const schemed = scheme === "default" ? {} : get(schemeSel(theme, scheme));
  return { ...base, ...themed, ...schemed };
}

const HEX = /^#([0-9a-f]{6})$/i;
const channels = (v) => [0, 2, 4].map((i) => parseInt(HEX.exec(v)[1].slice(i, i + 2), 16) / 255);
const lum = (v) => {
  const [r, g, b] = channels(v).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const ratio = (a, b) => {
  const [l1, l2] = [lum(a), lum(b)].sort((x, y) => y - x);
  return (l1 + 0.05) / (l2 + 0.05);
};
const minFor = (pair, scheme) => (pair[3] === "text" && scheme === "contrast" ? TEXT_MIN_CONTRAST : pair[2]);

// Checks a whole stylesheet. Returns { rows, errors, failures }.
export function analyze(source) {
  const { blocks, errors } = parseBlocks(source);
  const rows = [];
  const unresolved = new Set();
  for (const theme of THEMES) {
    for (const scheme of SCHEMES) {
      const t = resolve(blocks, theme, scheme);
      for (const pair of pairs) {
        const [fg, bg, , kind] = pair;
        const bad = [fg, bg].filter((n) => !HEX.test(t[n] ?? ""));
        for (const n of bad) {
          const key = `${theme}/${scheme}: ${n} does not resolve to a 6-digit hex colour (${t[n] ?? "undefined"})`;
          if (!unresolved.has(key)) { unresolved.add(key); errors.push(key); }
        }
        if (bad.length) continue;
        const r = ratio(t[fg], t[bg]);
        const min = minFor(pair, scheme);
        rows.push({ theme, scheme, fg, bg, fgv: t[fg], bgv: t[bg], r, min, kind, ok: r >= min });
      }
    }
  }
  // Every hex colour token must be covered by a pair or listed in UNCHECKED.
  const covered = new Set([...pairs.flatMap((p) => [p[0], p[1]]), ...Object.keys(UNCHECKED)]);
  for (const theme of THEMES) {
    for (const scheme of SCHEMES) {
      for (const [n, v] of Object.entries(resolve(blocks, theme, scheme))) {
        const msg = `colour token ${n} is covered by no pair; add one in contrast.mjs or list it in UNCHECKED`;
        if (/^--(?:color|status)-/.test(n) && HEX.test(v) && !covered.has(n) && !errors.includes(msg)) errors.push(msg);
      }
    }
  }
  return { rows, errors, failures: rows.filter((r) => !r.ok) };
}

// ---- Self-test ----------------------------------------------------------
function fixture({ drop = [], extra = "", rename = [] } = {}) {
  const asFg = new Set(pairs.map((p) => p[0]));
  const asBg = new Set(pairs.map((p) => p[1]));
  const all = new Set([...asFg, ...asBg]);
  // Black for tokens only used as a background (not solid fills) and for text-on-*, white for the rest.
  const value = (n) => ((asBg.has(n) && !asFg.has(n) && !n.includes("-solid")) || n.startsWith("--color-text-on-") ? "#000000" : "#ffffff");
  const decls = [...all].filter((n) => !drop.includes(n)).map((n) => `  ${n}: ${value(n)};`).join("\n");
  const scheme = (t, s) => `[data-theme="${t}"][data-scheme="${s}"] {\n  color-scheme: ${t};\n}`;
  let css = [
    `${DARK_BASE} {\n${decls}\n}`,
    `${themeSel("light")} {\n  color-scheme: light;\n}`,
    ...THEMES.flatMap((t) => ["contrast", "graphite"].map((s) => scheme(t, s))),
    "@media (max-width: 720px) {\n  :root {\n    --row-height: 48px;\n  }\n}",
    extra,
  ].join("\n");
  for (const [from, to] of rename) css = css.replace(from, to);
  return css;
}

function selfTest() {
  const cases = [
    ["good fixture passes", fixture(), (r) => r.errors.length === 0 && r.failures.length === 0 && r.rows.length > 0],
    ["missing theme x scheme block is an error", fixture({ rename: [[schemeSel("light", "graphite"), schemeSel("light", "graphit")]] }),
      (r) => r.errors.some((e) => e.includes(`missing block: ${schemeSel("light", "graphite")}`)) && r.errors.some((e) => e.includes("selector not understood"))],
    ["renamed theme selector is an error, not a silent {}", fixture({ rename: [[themeSel("light") + " {", '[data-theme="lite"] {']] }),
      (r) => r.errors.some((e) => e.includes(`missing block: ${themeSel("light")}`))],
    ["unresolved token is an error", fixture({ drop: ["--status-done"] }),
      (r) => r.errors.some((e) => e.includes("--status-done does not resolve"))],
    ["unknown selector is an error, not merged", fixture({ extra: ':root[data-x="1"] {\n  --color-text: #000000;\n}' }),
      (r) => r.errors.some((e) => e.includes('selector not understood: :root[data-x="1"]'))],
    [":root, :host is an error", fixture({ extra: ":root, :host {\n  --a: 1;\n}" }),
      (r) => r.errors.some((e) => e.includes("selector not understood: :root, :host"))],
    ["colour token in @media is an error", fixture({ extra: "@media (max-width: 720px) {\n  :root {\n    --color-text: #000000;\n  }\n}" }),
      (r) => r.errors.some((e) => e.includes("inside"))],
    ["uncovered colour token is an error", fixture({ extra: ":root {\n  --color-newthing: #123456;\n}" }),
      (r) => r.errors.some((e) => e.includes("--color-newthing is covered by no pair"))],
    ["low-contrast text fails the 4.5 minimum", fixture({ extra: '[data-theme="dark"][data-scheme="graphite"] {\n  --color-text-muted: #333333;\n}' }),
      (r) => r.failures.some((f) => f.theme === "dark" && f.scheme === "graphite" && f.fg === "--color-text-muted" && f.min === 4.5)],
    ["contrast scheme text at ~4.7:1 fails the 7 minimum", fixture({ extra: '[data-theme="dark"][data-scheme="contrast"] {\n  --color-text: #777777;\n}' }),
      (r) => r.failures.length > 0 && r.failures.every((f) => f.scheme === "contrast" && f.min === 7)],
  ];
  let bad = 0;
  for (const [name, css, expect] of cases) {
    const r = analyze(css);
    const ok = expect(r);
    if (!ok) bad++;
    console.log(`${ok ? "ok  " : "FAIL"} ${name} (${r.errors.length} errors, ${r.failures.length} below minimum)`);
  }
  console.log(`${cases.length} cases, ${bad} unexpected`);
  return bad === 0;
}

// ---- Main ---------------------------------------------------------------
const args = process.argv.slice(2);
if (args.includes("--self-test")) process.exit(selfTest() ? 0 : 1);

const markdown = args.includes("--markdown");
const file = args.find((a) => !a.startsWith("--")) ?? join(dirname(fileURLToPath(import.meta.url)), "tokens.css");
const { rows, errors, failures } = analyze(readFileSync(file, "utf8"));

if (errors.length) {
  for (const e of errors) console.error(`ERROR ${e}`);
  console.error(`${errors.length} error(s) in ${file}; nothing was checked reliably`);
  process.exit(1);
}
if (markdown) {
  const combos = [...new Set(rows.map((x) => `${x.theme}/${x.scheme}`))];
  console.log(`| Foreground | Background | Use | Min | ${combos.join(" | ")} |`);
  console.log(`|---|---|---|---:|${combos.map(() => "---:").join("|")}|`);
  for (const p of pairs) {
    const cells = combos.map((c) => rows.find((x) => `${x.theme}/${x.scheme}` === c && x.fg === p[0] && x.bg === p[1] && x.kind === p[3]));
    const fmt = (x) => (x.ok ? x.r.toFixed(2) : `**${x.r.toFixed(2)} FAIL**`);
    const min = p[3] === "text" ? `${p[2]} (${TEXT_MIN_CONTRAST} in contrast)` : p[2] || "—";
    console.log(`| \`${p[0]}\` | \`${p[1]}\` | ${p[3]} | ${min} | ${cells.map(fmt).join(" | ")} |`);
  }
} else {
  for (const x of rows) if (!x.ok || args.includes("--all")) console.log(`${x.ok ? "ok  " : "FAIL"} ${x.theme}/${x.scheme} ${x.fg} ${x.fgv} on ${x.bg} ${x.bgv}: ${x.r.toFixed(2)} (min ${x.min}, ${x.kind})`);
  console.log(`${rows.length} pairs, ${failures.length} below minimum`);
}
process.exit(failures.length > 0 ? 1 : 0);
