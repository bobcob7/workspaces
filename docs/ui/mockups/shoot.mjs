// Renders mockup screens to PNG, and checks that index.html and the pages agree.
//   node docs/ui/mockups/shoot.mjs --check          static checks, no browser, no Playwright
//   PW_DIR=/path/to/dir-with-playwright node docs/ui/mockups/shoot.mjs [--all] [page.html ...]
// Playwright is not a repo dependency: install it in PW_DIR (npm i playwright).
// Default: a curated set into img/ (committed): the first screen of each page in
// dark/light x desktop/phone, EXTRA below, and the contrast/graphite shell shots.
// --all: every screen of every page into img/all/ (gitignored).
// --check exits non-zero on: duplicate screen ids, index.html and the pages disagreeing about
// screen ids, a data-icon name missing from the kit.js sprite, an EXTRA entry naming no screen,
// or a curated PNG missing from img/. A shoot run also exits non-zero on: a console
// or page error, or a shot where the requested screen is not the one shown, visible and
// non-empty, or data-theme/data-scheme differ from the request.
import { createRequire } from "node:module";
import { pathToFileURL, fileURLToPath } from "node:url";
import fs from "node:fs";
import path from "node:path";

const dir = path.dirname(fileURLToPath(import.meta.url));
const args = process.argv.slice(2);
const checkOnly = args.includes("--check");
const all = args.includes("--all");
const only = args.filter((a) => !a.startsWith("--"));

// Screens, besides each page's first, that the design READMEs (docs/design/ui-ux/README.md and
// docs/ui/mockups/README.md) link as <screen-id>-<theme>-<width>.png. --check fails if one names no screen.
const EXTRA = new Set([
  "conversation-needs-input-dark-phone.png",
  "settings-models-light-phone.png",
  "artifacts-notices-light-desktop.png",
  "agents-select-dark-desktop.png",
  "agents-select-dark-phone.png",
  "agents-bulk-remove-light-desktop.png",
  "agents-bulk-failed-dark-phone.png",
  "agents-select-children-light-desktop.png",
  "agents-select-not-shown-dark-phone.png",
  "agents-bulk-remove-kept-dark-desktop.png",
  "agents-bulk-resume-order-light-phone.png",
  "agents-waiting-light-desktop.png",
  "agents-waiting-dark-phone.png",
  "conversation-dialog-dark-desktop.png",
  "inbox-question-light-desktop.png",
  "inbox-question-dark-phone.png",
  "inbox-question-held-dark-desktop.png",
  "inbox-blocked-light-desktop.png",
  "inbox-blocked-long-dark-phone.png",
  "inbox-question-ended-light-desktop.png",
  "inbox-question-ended-dark-phone.png",
  "inbox-question-ended-after-light-desktop.png",
  "inbox-question-ended-after-dark-phone.png",
  "inbox-blocked-no-terminal-light-desktop.png",
  "inbox-blocked-no-terminal-dark-phone.png",
]);

const read = (f) => fs.readFileSync(path.join(dir, f), "utf8");
const pages = fs.readdirSync(dir).filter((f) => f.endsWith(".html") && f !== "index.html").sort();
// Screen ids of a page, in document order: every <section> whose class has "screen", attributes in any order.
const idsOf = (file) => [...read(file).matchAll(/<section\b[^>]*>/g)]
  .filter((m) => /\bclass="[^"]*\bscreen\b/.test(m[0]))
  .map((m) => /\bid="([^"]+)"/.exec(m[0])?.[1] ?? `(screen without id in ${file})`);

const problems = [];
const existing = new Map();
for (const f of pages) for (const id of idsOf(f)) {
  if (existing.has(id)) problems.push(`duplicate screen id ${id}: ${existing.get(id)} and ${f}`);
  else existing.set(id, f);
}

// index.html links every screen id that exists in the pages, to the right page, and nothing else.
const listed = new Map();
for (const m of read("index.html").matchAll(/<a\b[^>]*\bhref="([a-z0-9-]+\.html)#([^"]+)"/g)) listed.set(m[2], m[1]);
for (const i of existing.keys()) if (!listed.has(i)) problems.push(`${i} is missing from index.html`);
for (const [i, f] of listed) {
  if (!existing.has(i)) problems.push(`index.html links ${f}#${i}, which is in no page`);
  else if (existing.get(i) !== f) problems.push(`index.html links ${i} to ${f}, but it is in ${existing.get(i)}`);
}

// Every data-icon name is in the sprite of kit.js (kit.js only logs an unknown one at render time).
const kit = read("kit.js");
const sprite = /const ICONS = \{([\s\S]*?)\n  \};/.exec(kit)?.[1] ?? "";
const known = new Set([...sprite.matchAll(/^\s*"?([a-z0-9-]+)"?:/gm)].map((m) => m[1]));
if (!known.size) problems.push("kit.js: found no icons in the ICONS table");
const used = new Map(); // icon name -> a file that uses it
for (const f of [...pages, "index.html", "kit.js"]) {
  for (const m of read(f).matchAll(/data-icon="([^"]+)"/g)) if (!m[1].includes("${") && !used.has(m[1])) used.set(m[1], f);
}
// kit.js builds the rail and bottom navigation from SECTIONS (icon = section id) and "more-sections".
const sections = /const SECTIONS = \[([\s\S]*?)\n  \];/.exec(kit)?.[1] ?? "";
for (const m of sections.matchAll(/\["([a-z0-9-]+)"/g)) if (!used.has(m[1])) used.set(m[1], "kit.js SECTIONS");
used.set("more-sections", "kit.js");
for (const [name, f] of used) if (!known.has(name)) problems.push(`unknown icon "${name}" (in ${f}); not in the ICONS table of kit.js`);

// The curated screenshots: the first screen of each page, EXTRA, and the shell in the other schemes.
const THEMES = ["dark", "light"], WIDTHS = ["desktop", "phone"];
const curated = new Set(EXTRA);
for (const f of pages) { const first = idsOf(f)[0]; if (first) for (const t of THEMES) for (const w of WIDTHS) curated.add(`${first}-${t}-${w}.png`); }
for (const name of EXTRA) {
  const m = /^(.+)-(dark|light)-(desktop|phone)\.png$/.exec(name);
  if (!m || !existing.has(m[1])) problems.push(`EXTRA names ${name}, which is not <screen-id>-<theme>-<width>.png of an existing screen`);
}
const schemeShots = THEMES.flatMap((t) => ["contrast", "graphite"].map((sc) => `shell-wide-${t}-${sc}-desktop.png`));
if (!existing.has("shell-wide")) problems.push("shell.html has no shell-wide screen (used for the contrast and graphite shots)");
for (const name of [...curated, ...schemeShots]) if (!fs.existsSync(path.join(dir, "img", name))) problems.push(`img/${name} is not committed; run shoot.mjs`);

if (problems.length) {
  console.error(`mockups check failed:\n  ${problems.join("\n  ")}`);
  process.exit(1);
}
console.log(`check ok: ${existing.size} screens in ${pages.length} pages, all in index.html; ${used.size} icon names used, all in the sprite; ${curated.size + schemeShots.length} committed screenshots present`);
if (checkOnly) process.exit(0);

if (!process.env.PW_DIR) { console.error("PW_DIR is not set (the directory where `npm i playwright` was run)."); process.exit(1); }
const { chromium } = createRequire(process.env.PW_DIR + "/package.json")("playwright");
const out = all ? path.join(dir, "img", "all") : path.join(dir, "img");
fs.mkdirSync(out, { recursive: true });

const errors = [];
let count = 0;
const browser = await chromium.launch();
for (const width of WIDTHS) {
  const ctx = await browser.newContext(width === "desktop"
    ? { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 }
    : { viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true });
  const p = await ctx.newPage();
  await p.emulateMedia({ reducedMotion: "reduce" });
  let where = "";
  p.on("console", (m) => { if (m.type() === "error") errors.push(`${where}: ${m.text()}`); });
  p.on("pageerror", (e) => errors.push(`${where}: ${e.message}`));
  const shoot = async (file, id, theme, scheme, name) => {
    where = `${file}#${id} ${theme} ${scheme} ${width}`;
    await p.goto(`${pathToFileURL(path.join(dir, file)).href}?shot=${id}&theme=${theme}&scheme=${scheme}`);
    await p.waitForFunction(() => document.documentElement.dataset.kitReady === "1", null, { timeout: 15000 });
    await p.evaluate(() => document.fonts.ready);
    const s = await p.evaluate((id) => {
      const el = document.getElementById(id);
      const r = el?.getBoundingClientRect();
      const root = document.documentElement.dataset;
      return {
        found: !!el, shot: !!el?.classList.contains("is-shot"),
        visible: !!el && getComputedStyle(el).display !== "none" && getComputedStyle(el).visibility !== "hidden" && r.width > 0 && r.height > 0,
        text: (el?.textContent || "").trim().length, children: el?.children.length || 0,
        shown: [...document.querySelectorAll("section.screen")].filter((e) => getComputedStyle(e).display !== "none").length,
        theme: root.theme, scheme: root.scheme,
      };
    }, id);
    const bad = [];
    if (!s.found) bad.push("screen not found");
    if (!s.shot) bad.push("screen is not the shot screen");
    if (!s.visible) bad.push("screen not visible");
    if (!s.text || !s.children) bad.push("screen is empty");
    if (s.shown !== 1) bad.push(`${s.shown} screens shown, want 1`);
    if (s.theme !== theme) bad.push(`data-theme ${s.theme}, want ${theme}`);
    if (s.scheme !== scheme) bad.push(`data-scheme ${s.scheme}, want ${scheme}`);
    if (bad.length) { errors.push(`${where}: ${bad.join("; ")}`); return; }
    await p.screenshot({ path: path.join(out, name) });
    count++;
  };
  for (const file of pages) {
    if (only.length && !only.includes(file)) continue;
    for (const [n, id] of idsOf(file).entries()) {
      for (const theme of THEMES) {
        const name = `${id}-${theme}-${width}.png`;
        if (all || curated.has(name)) await shoot(file, id, theme, "default", name);
      }
    }
  }
  if (width === "desktop" && (!only.length || only.includes("shell.html"))) {
    for (const scheme of ["contrast", "graphite"]) for (const theme of ["dark", "light"])
      await shoot("shell.html", "shell-wide", theme, scheme, `shell-wide-${theme}-${scheme}-desktop.png`);
  }
  await ctx.close();
}
await browser.close();
console.log(`${count} PNGs written to ${out}`);
if (errors.length) { console.error(errors.join("\n")); process.exit(1); }
