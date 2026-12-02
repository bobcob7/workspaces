// Renders mockup screens to PNG, and checks that index.html and the pages agree.
//   node docs/design/ui-ux/mockups/shoot.mjs --check          ids only, no browser, no Playwright
//   PW_DIR=/path/to/dir-with-playwright node docs/design/ui-ux/mockups/shoot.mjs [--all] [page.html ...]
// Playwright is not a repo dependency: install it in PW_DIR (npm i playwright).
// Default: a curated set into img/ (committed): the first screen of each page in
// dark/light x desktop/phone, EXTRA below, and the contrast/graphite shell shots.
// --all: every screen of every page into img/all/ (gitignored).
// Exits non-zero on: index.html and the pages disagreeing about screen ids, a console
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

// Screens (besides each page's first) that the PR description links, as <screen-id>-<theme>-<width>.png.
const EXTRA = new Set([
  "conversation-needs-input-dark-phone.png",
  "settings-models-light-phone.png",
  "artifacts-notices-light-desktop.png",
]);

const pages = fs.readdirSync(dir).filter((f) => f.endsWith(".html") && f !== "index.html").sort();
const idsOf = (file) => [...fs.readFileSync(path.join(dir, file), "utf8").matchAll(/<section\b[^>]*\bclass="[^"]*\bscreen\b[^"]*"[^>]*\bid="([^"]+)"/g)].map((m) => m[1]);

// Check: index.html links every screen id that exists in the pages, to the right page, and nothing else.
const index = fs.readFileSync(path.join(dir, "index.html"), "utf8");
const listed = new Map();
for (const m of index.matchAll(/<a\b[^>]*\bhref="([a-z0-9-]+\.html)#([^"]+)"/g)) listed.set(m[2], m[1]);
const existing = new Map(pages.flatMap((f) => idsOf(f).map((i) => [i, f])));
const missing = [...existing.keys()].filter((i) => !listed.has(i));
const extra = [...listed.keys()].filter((i) => !existing.has(i));
const wrongPage = [...listed].filter(([i, f]) => existing.has(i) && existing.get(i) !== f).map(([i, f]) => `${i} (index says ${f}, found in ${existing.get(i)})`);
if (missing.length || extra.length || wrongPage.length) {
  console.error(`index.html disagrees with the pages.\n  missing from index: ${missing.join(", ") || "-"}\n  not in any page: ${extra.join(", ") || "-"}\n  linked to the wrong page: ${wrongPage.join(", ") || "-"}`);
  process.exit(1);
}
console.log(`ids ok: ${existing.size} screens in ${pages.length} pages, all listed in index.html`);
if (checkOnly) process.exit(0);

if (!process.env.PW_DIR) { console.error("PW_DIR is not set (the directory where `npm i playwright` was run)."); process.exit(1); }
const { chromium } = createRequire(process.env.PW_DIR + "/package.json")("playwright");
const out = all ? path.join(dir, "img", "all") : path.join(dir, "img");
fs.mkdirSync(out, { recursive: true });

const errors = [];
let count = 0;
const browser = await chromium.launch();
for (const width of ["desktop", "phone"]) {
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
      for (const theme of ["dark", "light"]) {
        const name = `${id}-${theme}-${width}.png`;
        if (all || n === 0 || EXTRA.has(name)) await shoot(file, id, theme, "default", name);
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
