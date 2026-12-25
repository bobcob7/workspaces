// Screenshots of the running app (desktop/ built with Vite, driven with the mock backends)
// and the layout checks that go with them. Playwright is not a repo dependency: install it
// outside the repo (npm i playwright in PW_DIR) like docs/ui/mockups/shoot.mjs.
//
//   PW_DIR=../pw node docs/ui/screenshots/shoot-app.mjs [options]
//
//   (no option)        the gallery set into docs/ui/screenshots/, and the checks into
//                      $CHECKS_JSON (default: no file; the summary is printed)
//   --only a,b         only the screens whose id contains one of these words
//   --readme           the desktop/docs/*.png set that desktop/README.md links, instead
//   --checks-only      run the checks, write no PNG
//   --list             print the screens and exit (no browser)
//   --out <dir>        write PNGs there instead
//   APP_URL=<url>      use a dev server that is already running; otherwise this script starts
//                      `npx vite` itself (in desktop/, port APP_PORT, default 1421) and stops it
//                      on exit, on a signal and on a crash.
//
// Desktop 1440x900 at scale 1; phone 390x844 at scale 3 (isMobile, hasTouch); reduced motion;
// the theme is set before load through localStorage (ws.theme, ws.scheme), like the pre-paint script reads it.
import { createRequire } from "node:module";
import { spawn } from "node:child_process";
import { fileURLToPath } from "node:url";
import fs from "node:fs";
import path from "node:path";

const here = path.dirname(fileURLToPath(import.meta.url));
const repo = path.resolve(here, "../../..");
const desktop = path.join(repo, "desktop");
const argv = process.argv.slice(2);
const flag = (n) => argv.includes(n);
const opt = (n) => (argv.includes(n) ? argv[argv.indexOf(n) + 1] : undefined);

// ---------------------------------------------------------------------------------------------
// Helpers for driving the app
// ---------------------------------------------------------------------------------------------
const SECTION_RE = { inbox: /^Inbox/, agents: /^Agents/, repos: /^Repos/, reviews: /^Reviews/, loops: /^Loops/, artifacts: /^Artifacts/, wiki: /^Wiki/, stats: /^Stats/, settings: /^Settings/ };
const settle = (p, ms = 500) => p.waitForTimeout(ms);
const click = async (p, role, name, opts = {}) => { await p.getByRole(role, { name, ...opts }).first().click({ timeout: 8000 }); await settle(p, 250); };
const clickText = async (p, text) => { await p.getByText(text, { exact: false }).first().click({ timeout: 8000 }); await settle(p, 250); };

/** Go to a section: the rail on desktop; the bottom bar (or its More sheet) on a phone. */
async function section(p, v, name) {
  if (!v.phone) return click(p, "button", SECTION_RE[name]);
  const bar = p.getByRole("button", { name: SECTION_RE[name] });
  if (await bar.count()) { await bar.first().click(); }
  else { await click(p, "button", "More", { exact: true }); await settle(p, 400); await click(p, "button", SECTION_RE[name]); }
  await settle(p, 400);
}
/** Open a list row by (part of) its name. */
async function pick(p, name) {
  const re = name instanceof RegExp ? name : new RegExp(name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
  // Match the row's text (it starts with the name), not its accessible name, so /^plan-scope-/ does not hit a child that says "Started by plan-scope-…".
  const row = p.getByRole("treeitem").or(p.getByRole("option")).filter({ hasText: re }).first();
  await row.click({ timeout: 8000 });
  await settle(p, 700);
}
/** Open report #7 and mark its first finding Comment (the Post drawer needs a decided finding). */
async function decideSome(p, v) {
  await section(p, v, "reviews"); await pick(p, /#7 /);
  await p.getByRole("button", { name: /^Comment$/ }).first().click({ timeout: 8000 });
  await settle(p, 600);
}
const reveal = (p, text) => p.getByText(text, { exact: false }).first().waitFor({ timeout: 8000 });
const openMore = (p) => click(p, "button", "More actions");

// ---------------------------------------------------------------------------------------------
// The screens. id = <screen>-<state>; each is shot as <id>-<theme>-<width>.png
//   keep: which of the four theme x width variants are written to the gallery
//   web : use the web build (web-mock.js after tauri-mock.js)
// ---------------------------------------------------------------------------------------------
const ALL4 = ["dark-desktop", "light-desktop", "dark-phone", "light-phone"];
const SCREENS = [
  { id: "inbox-list", keep: ALL4, mock: "inbox.html#inbox-list", run: async (p, v) => { await section(p, v, "inbox"); } },
  { id: "inbox-question", keep: ALL4, mock: "inbox.html#inbox-question", run: async (p, v) => { await section(p, v, "inbox"); await pick(p, /^Merge now\?/); } },
  { id: "inbox-child-question", keep: ALL4, mock: "inbox.html#inbox-child-question", run: async (p, v) => { await section(p, v, "inbox"); await pick(p, /^Keep the old column\?/); } },
  { id: "inbox-message", keep: ALL4, mock: "inbox.html#inbox-message", run: async (p, v) => { await section(p, v, "inbox"); await pick(p, /^Release notes are ready/); } },
  { id: "inbox-long-question", keep: ALL4, mock: "inbox.html#inbox-question", run: async (p, v) => { await section(p, v, "inbox"); await pick(p, /^Which of these plans/); } },
  { id: "inbox-question-held", keep: ALL4, mock: "inbox.html#inbox-question-held", run: async (p, v) => { await section(p, v, "inbox"); await pick(p, /^Which branch\?/); } },
  { id: "inbox-question-answered", keep: ALL4, mock: "inbox.html#inbox-question-answered", run: async (p, v) => { await section(p, v, "inbox"); await pick(p, /^Run the migration\?/); } },
  { id: "agents-list", keep: ALL4, mock: "agents.html#agents-list", run: async () => {} },
  { id: "agents-detail", keep: ALL4, mock: "agents.html#agents-detail", run: async (p, v) => { await pick(p, "docs-sweep"); } },
  { id: "conversation-needs-input", keep: ALL4, mock: "conversation.html#conversation-needs-input", run: async (p) => { await pick(p, /^fix-login-d8efb24f/); } },
  { id: "terminal-tab", keep: ALL4, mock: "conversation.html#terminal-view", run: async (p) => { await pick(p, "docs-sweep"); await click(p, "tab", "Terminal"); await settle(p, 900); } },
  { id: "agents-new-drawer", keep: ALL4, mock: "create.html#create-agent", run: async (p) => { await click(p, "button", "New agent…"); await reveal(p, "Start agent"); } },
  { id: "reviews-list", keep: ALL4, mock: "reviews.html#reviews-list", run: async (p, v) => { await section(p, v, "reviews"); } },
  { id: "reviews-pr", keep: ALL4, mock: "reviews.html#reviews-pr", run: async (p, v) => { await section(p, v, "reviews"); await pick(p, /#42 /); } },
  { id: "reviews-report", keep: ALL4, mock: "report.html#report-findings", run: async (p, v) => { await section(p, v, "reviews"); await pick(p, /#7 /); } },
  { id: "reviews-report-decided", keep: ALL4, mock: "report.html#report-findings", run: async (p, v) => { await decideSome(p, v); } },
  { id: "reviews-post-drawer", keep: ALL4, mock: "report.html#report-post", run: async (p, v) => { await decideSome(p, v); const go = p.getByRole("button", { name: /^Comment on \d/ }).first(); if (v.phone) await go.evaluate((e) => e.click()); /* a real tap lands on the bottom bar (F12 in impl-check.md) */ else await go.click(); await reveal(p, "Post review"); await settle(p, 700); } },
  { id: "loops-list", keep: ALL4, mock: "loops.html#loops-list", run: async (p, v) => { await section(p, v, "loops"); } },
  { id: "loops-detail", keep: ALL4, mock: "loops.html#loops-detail", run: async (p, v) => { await section(p, v, "loops"); await pick(p, /Dependency bumps/); } },
  { id: "loops-form", keep: ALL4, mock: "loops.html#loops-form", run: async (p, v) => { await section(p, v, "loops"); await click(p, "button", "New loop…"); await settle(p, 700); } },
  { id: "repos-list", keep: ALL4, mock: "repos.html#repos-list", run: async (p, v) => { await section(p, v, "repos"); } },
  { id: "repos-detail", keep: ALL4, mock: "repos.html#repos-detail", run: async (p, v) => { await section(p, v, "repos"); await pick(p, /^api/); } },
  { id: "artifacts-list", keep: ALL4, mock: "artifacts.html#artifacts-list", run: async (p, v) => { await section(p, v, "artifacts"); } },
  { id: "artifacts-markdown", keep: ALL4, mock: "artifacts.html#artifacts-markdown", run: async (p, v) => { await section(p, v, "artifacts"); await pick(p, /Pitch: cache sharing/); await settle(p, 700); } },
  { id: "wiki-page", keep: ALL4, mock: "wiki.html#wiki-page", run: async (p, v) => { await section(p, v, "wiki"); await pick(p, /Deploy runbook/); } },
  { id: "wiki-editor", keep: ALL4, mock: "wiki.html#wiki-editor", run: async (p, v) => { await section(p, v, "wiki"); await pick(p, /Deploy runbook/); await click(p, "button", /^Edit/); await settle(p, 700); } },
  { id: "stats-page", keep: ALL4, mock: "stats.html#stats-overview", run: async (p, v) => { await section(p, v, "stats"); await settle(p, 700); } },
  { id: "settings-appearance", keep: ALL4, mock: "shell.html#shell-appearance", run: async (p, v) => { await section(p, v, "settings"); await click(p, "option", /^Appearance/); await reveal(p, "High contrast"); await settle(p, 400); } },
  { id: "settings-models", keep: ALL4, mock: "settings-2.html#settings-models", run: async (p, v) => { await section(p, v, "settings"); await click(p, "option", /^Models/); await settle(p, 500); } },
  { id: "settings-environments", keep: ALL4, mock: "settings-2.html#settings-environments", run: async (p, v) => { await section(p, v, "settings"); await click(p, "option", /^Environments/); await settle(p, 500); } },
  { id: "more-sheet", keep: ["dark-phone", "light-phone"], phoneOnly: true, mock: "shell.html#shell-more-sheet", run: async (p) => { await click(p, "button", "More", { exact: true }); await settle(p, 600); } },
  { id: "shortcuts-panel", keep: ALL4, mock: "shell.html#shell-shortcuts", run: async (p, v) => {
      if (v.phone) { await section(p, v, "settings"); await click(p, "option", /^About/); const kb = p.getByRole("button", { name: /Keyboard shortcuts/ }); await kb.evaluate((e) => e.scrollIntoView({ block: "center" })); await settle(p, 300); await kb.evaluate((e) => e.click()); /* a real tap lands on the bottom bar: see impl-check.md */ }
      else { await p.keyboard.press("?"); }
      await reveal(p, "Open the keyboard shortcuts panel"); await settle(p, 500); } },
  { id: "toast-stack", keep: ALL4, mock: "shell.html#shell-toasts", run: async (p, v) => {
      // Fetch all (in the header on desktop, in More actions on a phone) raises a toast each time.
      await section(p, v, "repos");
      for (let i = 0; i < 3; i++) {
        if (v.phone) { await click(p, "button", "More actions"); await click(p, "menuitem", "Fetch all"); }
        else await click(p, "button", "Fetch all");
        await settle(p, 250);
      }
      await settle(p, 500); } },
  { id: "confirm-dialog", keep: ALL4, mock: "dialogs.html#dialogs-confirm", run: async (p) => { await pick(p, "docs-sweep"); await openMore(p); await click(p, "menuitem", /^Remove/); await reveal(p, "Remove"); await settle(p, 500); } },
  // The web build (Workspace Online): the same shell with the web mock.
  { id: "web-agents-list", web: true, keep: [], mock: "shell.html#shell-wide", run: async () => {} },
  { id: "web-settings-appearance", web: true, keep: ["dark-desktop"], mock: "shell.html#shell-appearance", run: async (p, v) => { await section(p, v, "settings"); await click(p, "option", /^Appearance/); await reveal(p, "High contrast"); await settle(p, 400); } },
];
// Looks other than the default scheme, for one screen.
const SCHEME_SHOTS = [
  { screen: "agents-detail", scheme: "contrast", theme: "dark", width: "desktop" },
  { screen: "agents-detail", scheme: "graphite", theme: "dark", width: "desktop" },
  { screen: "settings-appearance", scheme: "contrast", theme: "light", width: "phone" },
];

// The desktop/README.md set is produced by README_SHOTS in shoot-readme.mjs-style data below.
// (See the README_SHOTS table at the end of this file.)

// ---------------------------------------------------------------------------------------------
// In-page checks. Run after the screen is set up.
// ---------------------------------------------------------------------------------------------
function inPageChecks(opts) {
  const INTERACTIVE = 'button, a[href], [role=button], [role=tab], [role=menuitem], [role=option], [role=treeitem], [role=switch], [role=checkbox], [role=radio], [role=slider], input:not([type=hidden]), select, textarea, summary';
  const vis = (el) => {
    const cs = getComputedStyle(el);
    if (cs.display === "none" || cs.visibility === "hidden" || Number(cs.opacity) === 0) return false;
    const r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  };
  const label = (el) => {
    const n = el.getAttribute("aria-label") || (el.textContent || "").trim().replace(/\s+/g, " ").slice(0, 28) || el.getAttribute("placeholder") || el.getAttribute("name") || "";
    const cls = typeof el.className === "string" ? el.className.split(/\s+/).filter(Boolean).slice(0, 2).join(".") : "";
    return `${el.tagName.toLowerCase()}${el.getAttribute("role") ? `[role=${el.getAttribute("role")}]` : ""}${cls ? "." + cls : ""} "${n}"`;
  };
  // An element is "reached" if it is what a tap at its centre hits (not hidden behind a drawer, backdrop or sheet).
  const reached = (el) => {
    const r = el.getBoundingClientRect();
    const x = Math.min(Math.max(r.left + r.width / 2, 0), innerWidth - 1);
    const y = Math.min(Math.max(r.top + r.height / 2, 0), innerHeight - 1);
    if (r.bottom < 0 || r.top > innerHeight || r.right < 0 || r.left > innerWidth) return false;
    const hit = document.elementFromPoint(x, y);
    return !!hit && (hit === el || el.contains(hit) || hit.contains(el));
  };
  const els = [...document.querySelectorAll(INTERACTIVE)].filter((e) => vis(e) && !e.closest("[aria-hidden=true]") && !e.closest(".sr-only") && !(e.tagName === "A" && e.textContent.trim() === "Skip to content")).filter(reached);
  // The part of an element that can be seen: its box cut by every scrolling or clipping ancestor (a row scrolled half under the
  // bottom bar is clipped by its scroller, so its hidden half does not overlap the bar).
  const visibleRect = (el) => {
    const r = el.getBoundingClientRect();
    let { left, top, right, bottom } = r;
    for (let a = el.parentElement; a && a !== document.documentElement; a = a.parentElement) {
      const cs = getComputedStyle(a);
      if (cs.overflowX === "visible" && cs.overflowY === "visible") continue;
      const ar = a.getBoundingClientRect();
      left = Math.max(left, ar.left); top = Math.max(top, ar.top); right = Math.min(right, ar.right); bottom = Math.min(bottom, ar.bottom);
    }
    return { left, top, right, bottom };
  };
  const boxes = els.map((el) => ({ el, r: el.getBoundingClientRect(), v: visibleRect(el) }));

  // 1. Tap targets (phone only): hit area of the element, or of the largest ancestor that is the same control (label/wrapper).
  const small = [];
  const under44 = [];
  if (opts.phone) {
    for (const { el, r } of boxes) {
      // A checkbox or radio input is shown by its label row: measure the label when the input fills nothing.
      let w = r.width, h = r.height;
      // A text field's hit area is its whole outlined box, not the inner <input>.
      const field = el.closest(".MuiInputBase-root");
      if (field) { const fr = field.getBoundingClientRect(); w = fr.width; h = fr.height; }
      const wrap = el.closest("label");
      if (wrap && (el.tagName === "INPUT")) { const lr = wrap.getBoundingClientRect(); w = Math.max(w, lr.width); h = Math.max(h, lr.height); }
      const item = { sel: label(el), w: Math.round(w * 10) / 10, h: Math.round(h * 10) / 10 };
      if (w < 40 || h < 40) small.push(item); else if (w < 44 || h < 44) under44.push(item);
    }
  }
  // 2. Horizontal scroll.
  const sw = document.documentElement.scrollWidth, iw = innerWidth;
  // Document scroll (the app shell should fill the window; the page itself should not scroll).
  const sh = document.documentElement.scrollHeight, ih = innerHeight;
  // 3. Overlap of interactive elements: boxes that intersect (>4 px2) and neither contains the other.
  const overlaps = [];
  for (let i = 0; i < boxes.length; i++) for (let j = i + 1; j < boxes.length; j++) {
    const a = boxes[i], b = boxes[j];
    if (a.el.contains(b.el) || b.el.contains(a.el)) continue;
    const ix = Math.min(a.v.right, b.v.right) - Math.max(a.v.left, b.v.left);
    const iy = Math.min(a.v.bottom, b.v.bottom) - Math.max(a.v.top, b.v.top);
    if (ix > 1 && iy > 1 && ix * iy > 4) overlaps.push({ a: label(a.el), b: label(b.el), px: `${Math.round(ix)}x${Math.round(iy)}` });
  }
  // 4. Toasts versus the bottom nav and the reply box.
  const toasts = [...document.querySelectorAll('section[aria-label="Notifications"] > *')].filter(vis).map((e) => e.getBoundingClientRect());
  const guard = [...document.querySelectorAll('nav[aria-label], [class*=bottomNav], [class*=BottomNav], textarea[aria-label="Message"], [class*=replyBox], [class*=ReplyBox]')].filter(vis);
  const toastCover = [];
  for (const t of toasts) for (const g of guard) {
    const gr = g.getBoundingClientRect();
    const ix = Math.min(t.right, gr.right) - Math.max(t.left, gr.left), iy = Math.min(t.bottom, gr.bottom) - Math.max(t.top, gr.top);
    if (ix > 1 && iy > 1) toastCover.push({ toast: `${Math.round(t.width)}x${Math.round(t.height)} @${Math.round(t.left)},${Math.round(t.top)}`, covers: label(g), px: `${Math.round(ix)}x${Math.round(iy)}` });
  }
  // 5. Contrast: 10 visible text elements, computed colour against the first opaque background up the tree.
  const cv = document.createElement("canvas"); cv.width = cv.height = 1;
  const cx = cv.getContext("2d", { willReadFrequently: true });
  const rgba = (c) => { cx.clearRect(0, 0, 1, 1); cx.fillStyle = "#000"; cx.fillStyle = c; cx.fillRect(0, 0, 1, 1); const d = cx.getImageData(0, 0, 1, 1).data; return [d[0], d[1], d[2], d[3] / 255]; };
  const over = (top, bottom) => { const a = top[3]; return [0, 1, 2].map((i) => top[i] * a + bottom[i] * (1 - a)).concat([1]); };
  const lum = ([r, g, b]) => { const f = (v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; }; return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b); };
  const bgOf = (el) => {
    const layers = [];
    for (let e = el; e; e = e.parentElement) { const c = rgba(getComputedStyle(e).backgroundColor); if (c[3] > 0) { layers.push(c); if (c[3] >= 1) break; } }
    let base = [255, 255, 255, 1];
    const root = rgba(getComputedStyle(document.documentElement).backgroundColor); if (root[3] > 0) base = over(root, base);
    for (const l of layers.reverse()) base = over(l, base);
    return base;
  };
  const textEls = [];
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    const el = n.parentElement;
    if (!el || !n.nodeValue.trim() || n.nodeValue.trim().length < 3) continue;
    if (!vis(el) || el.closest("[aria-hidden=true], .sr-only, script, style")) continue;
    const r = el.getBoundingClientRect();
    if (r.bottom < 0 || r.top > innerHeight || r.right < 0 || r.left > innerWidth) continue;
    if (el.closest("input, textarea")) continue;
    if (!textEls.includes(el)) textEls.push(el);
  }
  const step = Math.max(1, Math.floor(textEls.length / 10));
  const sample = textEls.filter((_, i) => i % step === 0).slice(0, 10);
  const contrast = sample.map((el) => {
    const cs = getComputedStyle(el);
    let fg = rgba(cs.color);
    const bg = bgOf(el);
    if (fg[3] < 1) fg = over(fg, bg);
    const [l1, l2] = [lum(fg), lum(bg)].sort((a, b) => b - a);
    const ratio = (l1 + 0.05) / (l2 + 0.05);
    const size = parseFloat(cs.fontSize), bold = Number(cs.fontWeight) >= 700;
    const large = size >= 24 || (size >= 18.66 && bold);
    // Disabled controls are exempt from WCAG 1.4.3; they are listed but not counted as failures.
    const disabled = !!el.closest("[disabled], .Mui-disabled, [aria-disabled=true]");
    return { sel: label(el), text: (el.textContent || "").trim().slice(0, 24), ratio: Math.round(ratio * 100) / 100, need: large ? 3 : 4.5, size, disabled };
  });
  return { sw, iw, sh, ih, small, under44, overlaps, toastCover, hasToast: toasts.length, contrast, count: els.length };
}

// ---------------------------------------------------------------------------------------------
// Dev server: start it here, stop it on every way out
// ---------------------------------------------------------------------------------------------
let vite;
const stopVite = () => { if (vite && !vite.killed) { try { vite.kill("SIGTERM"); } catch { /* already gone */ } } };
for (const sig of ["SIGINT", "SIGTERM", "SIGHUP"]) process.on(sig, () => { stopVite(); process.exit(130); });
process.on("exit", stopVite);
process.on("uncaughtException", (e) => { console.error(e); stopVite(); process.exit(1); });

async function startApp() {
  if (process.env.APP_URL) return process.env.APP_URL.replace(/\/$/, "");
  const port = process.env.APP_PORT || "1421";
  // Run vite's own entry with node (not through npx, whose child would outlive a kill of npx).
  vite = spawn(process.execPath, [path.join(desktop, "node_modules/vite/bin/vite.js"), "--port", port, "--strictPort"], { cwd: desktop, stdio: "ignore" });
  const url = `http://localhost:${port}`;
  for (let i = 0; i < 90; i++) {
    try { if ((await fetch(url + "/")).ok) return url; } catch { /* not up yet */ }
    if (vite.exitCode !== null) throw new Error(`vite exited with ${vite.exitCode}`);
    await new Promise((r) => setTimeout(r, 1000));
  }
  throw new Error("vite did not answer in 90 s");
}

// ---------------------------------------------------------------------------------------------
// README set: desktop/docs/*.png (see the table at the bottom)
// ---------------------------------------------------------------------------------------------
import { README_SHOTS } from "./readme-shots.mjs";

// ---------------------------------------------------------------------------------------------
// Main
// ---------------------------------------------------------------------------------------------
const only = (opt("--only") || "").split(",").filter(Boolean);
if (flag("--list")) {
  for (const s of SCREENS) console.log(`${s.id}\t${s.keep.join(",")}\t${s.mock}${s.web ? "\tweb" : ""}`);
  // Every mock id must exist in docs/ui/mockups (the Deviations table in impl-check.md compares against it).
  const mdir = path.join(repo, "docs/ui/mockups");
  for (const s of SCREENS) {
    const [page, id] = s.mock.split("#");
    const ok = fs.existsSync(path.join(mdir, page)) && fs.readFileSync(path.join(mdir, page), "utf8").includes(`id="${id}"`);
    if (!ok) console.log(`  warning: ${s.id}: mockup ${s.mock} not found`);
  }
  console.log(`${README_SHOTS.length} README shots`);
  process.exit(0);
}
if (!process.env.PW_DIR) { console.error("PW_DIR is not set (the directory where `npm i playwright` was run)."); process.exit(1); }
const { chromium } = createRequire(path.resolve(process.env.PW_DIR) + "/package.json")("playwright");
const base = await startApp();
const outDir = path.resolve(opt("--out") || (flag("--readme") ? path.join(desktop, "docs") : here));
const checksOnly = flag("--checks-only");
fs.mkdirSync(outDir, { recursive: true });
const browser = await chromium.launch();

const viewportOf = (phone) => (phone ? { width: 390, height: 844 } : { width: 1440, height: 900 });
const viewport = (phone) => (phone
  ? { viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true }
  : { viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });

async function newPage(ctx, web, theme, scheme) {
  const p = await ctx.newPage();
  await p.addInitScript({ path: path.join(desktop, "test/tauri-mock.js") });
  if (web) await p.addInitScript({ path: path.join(desktop, "test/web-mock.js") });
  await p.addInitScript(([t, s]) => { localStorage.setItem("ws.theme", t); localStorage.setItem("ws.scheme", s); }, [theme, scheme]);
  await p.emulateMedia({ reducedMotion: "reduce" });
  return p;
}

const results = [];     // one per shot
const problems = [];    // console errors, page errors, failed steps
const mockGaps = [];    // page errors from the mock backend, not the app (tauri-mock.js has no event-plugin internals)
const unhandled = new Map();
let written = 0;

async function shoot(spec, theme, scheme, width, save, fileName) {
  const phone = width === "phone";
  const v = { phone, theme, scheme, web: !!spec.web };
  const ctx = await browser.newContext(viewport(phone));
  const p = await newPage(ctx, v.web, theme, scheme);
  const where = `${spec.id} ${theme}${scheme === "default" ? "" : "/" + scheme} ${width}`;
  p.on("console", (m) => {
    const t = m.text();
    if (t.includes("tauri-mock: unhandled command")) { const k = t.replace(/^.*unhandled command\s*/, "").trim(); unhandled.set(k, (unhandled.get(k) || new Set()).add(where)); }
    else if (m.type() === "error") problems.push(`${where}: console error: ${t.slice(0, 200)}`);
  });
  p.on("pageerror", (e) => (e.message.includes("unregisterListener") ? mockGaps : problems).push(`${where}: page error: ${e.message.slice(0, 200)}`));
  try {
    await p.goto(base + "/", { waitUntil: "load" });
    await p.getByRole("button", { name: /Agents|Settings/ }).first().waitFor({ timeout: 20000 });
    await p.evaluate(() => document.fonts.ready);
    await settle(p, 600);
    await spec.run(p, v);
    await p.evaluate(() => document.fonts.ready);
    // Park the pointer in a corner and blur the focused control so no hover tooltip or ring is painted over the shot.
    await p.mouse.move(viewportOf(phone).width - 1, viewportOf(phone).height - 1);
    await p.evaluate(() => { const a = document.activeElement; if (a && a !== document.body && a.closest(".MuiTooltip-popper, nav, [role=tablist]")) a.blur(); });
    await settle(p, 500);
    const root = await p.evaluate(() => ({ theme: document.documentElement.dataset.theme, scheme: document.documentElement.dataset.scheme }));
    const checks = await p.evaluate(inPageChecks, { phone });
    results.push({ id: spec.id, theme, scheme, width, root, ...checks });
    if (save && !checksOnly) { await p.screenshot({ path: path.join(outDir, fileName) }); written++; }
  } catch (e) {
    problems.push(`${where}: ${e.message.split("\n")[0]}`);
    if (save && !checksOnly) { try { await p.screenshot({ path: path.join(outDir, "FAILED-" + fileName) }); } catch { /* ignore */ } }
  } finally { await ctx.close(); }
}

if (flag("--readme")) {
  for (const s of README_SHOTS) {
    if (only.length && !only.some((w) => s.file.includes(w))) continue;
    const [sw, sh, dsf] = s.size;
    const small = sw <= 480;
    const ctx = await browser.newContext({ viewport: { width: sw, height: sh }, deviceScaleFactor: dsf, ...(small ? { isMobile: true, hasTouch: true } : {}) });
    const p = await newPage(ctx, !!s.web, "dark", "default");
    p.on("console", (m) => { const t = m.text(); if (t.includes("unhandled command")) unhandled.set(t.replace(/^.*unhandled command\s*/, "").trim(), (unhandled.get(t) || new Set()).add(s.file)); else if (m.type() === "error") problems.push(`${s.file}: console error: ${t.slice(0, 160)}`); });
    p.on("pageerror", (e) => (e.message.includes("unregisterListener") ? mockGaps : problems).push(`${s.file}: page error: ${e.message.slice(0, 160)}`));
    try {
      await p.goto(base + "/", { waitUntil: "load" });
      await p.getByRole("button", { name: /Agents|Settings|Log in|Sign in/ }).first().waitFor({ timeout: 20000 });
      await p.evaluate(() => document.fonts.ready);
      await settle(p, 600);
      await s.run(p, { phone: small, section: (n) => section(p, { phone: small }, n), pick: (n) => pick(p, n), click: (r, n, o) => click(p, r, n, o), settle: (ms) => settle(p, ms), reveal: (t) => reveal(p, t) });
      await settle(p, 300);
      await p.screenshot({ path: path.join(outDir, s.file) });
      written++;
    } catch (e) {
      problems.push(`${s.file}: ${e.message.split("\n")[0]}`);
      try { await p.screenshot({ path: path.join(outDir, "FAILED-" + s.file) }); } catch { /* ignore */ }
    } finally { await ctx.close(); }
  }
} else {
  for (const spec of SCREENS) {
    if (only.length && !only.some((w) => spec.id.includes(w))) continue;
    for (const width of ["desktop", "phone"]) {
      if (spec.phoneOnly && width !== "phone") continue;
      for (const theme of ["dark", "light"]) {
        const key = `${theme}-${width}`;
        await shoot(spec, theme, "default", width, spec.keep.includes(key), `${spec.id}-${theme}-${width}.png`);
      }
    }
  }
  for (const s of SCHEME_SHOTS) {
    if (only.length && !only.some((w) => s.screen.includes(w))) continue;
    const spec = SCREENS.find((x) => x.id === s.screen);
    await shoot(spec, s.theme, s.scheme, s.width, true, `${s.screen}-${s.theme}-${s.scheme}-${s.width}.png`);
  }

  // Cold load: with ws.theme=light there must be no dark first frame.
  const cold = [];
  for (const theme of ["light", "dark"]) for (const phone of [false, true]) {
    const ctx = await browser.newContext(viewport(phone));
    const p = await ctx.newPage();
    await p.addInitScript({ path: path.join(desktop, "test/tauri-mock.js") });
    await p.addInitScript((t) => {
      localStorage.setItem("ws.theme", t); localStorage.setItem("ws.scheme", "default");
      window.__cold = [];
      const snap = (when) => { const cs = getComputedStyle(document.documentElement); const b = document.body ? getComputedStyle(document.body).backgroundColor : null; window.__cold.push({ when, theme: document.documentElement.dataset.theme || null, scheme: document.documentElement.dataset.scheme || null, rootBg: cs.backgroundColor, colorScheme: cs.colorScheme, bodyBg: b }); };
      document.addEventListener("DOMContentLoaded", () => snap("domcontentloaded"));
      requestAnimationFrame(() => snap("first-frame"));
    }, theme);
    await p.emulateMedia({ reducedMotion: "reduce" });
    await p.goto(base + "/", { waitUntil: "domcontentloaded" });
    const shot = await p.screenshot();
    const snaps = await p.evaluate(() => window.__cold);
    const probe = await ctx.newPage();
    const lumOfShot = await probe.evaluate(async (b64) => {
      const img = new Image(); img.src = "data:image/png;base64," + b64; await img.decode();
      const c = document.createElement("canvas"); c.width = img.width; c.height = img.height;
      const x = c.getContext("2d"); x.drawImage(img, 0, 0);
      const d = x.getImageData(0, 0, c.width, c.height).data; let sum = 0, n = 0;
      for (let i = 0; i < d.length; i += 4 * 97) { sum += 0.2126 * d[i] + 0.7152 * d[i + 1] + 0.0722 * d[i + 2]; n++; }
      return Math.round((sum / n) * 10) / 10;
    }, shot.toString("base64"));
    cold.push({ theme, width: phone ? "phone" : "desktop", meanLuma: lumOfShot, snaps });
    await ctx.close();
  }
  if (opt("--cold-json")) fs.writeFileSync(opt("--cold-json"), JSON.stringify(cold, null, 2));
  globalThis.__cold = cold;
}
await browser.close();
stopVite();

const summary = { written, problems, mockGaps: mockGaps.length, mockGapExample: mockGaps[0] ?? null, unhandled: [...unhandled].map(([k, v]) => ({ command: k, in: [...v] })), results, cold: globalThis.__cold };
if (opt("--json")) fs.writeFileSync(opt("--json"), JSON.stringify(summary, null, 2));
console.log(`${written} PNGs written to ${outDir}; ${results.length} checked shots; ${problems.length} problems; ${unhandled.size} unhandled mock commands`);
for (const pr of problems) console.log("PROBLEM " + pr);
process.exit(problems.length && !flag("--tolerate") ? 1 : 0);
