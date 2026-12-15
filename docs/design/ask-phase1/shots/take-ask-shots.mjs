// Usage: node take-ask-shots.mjs <repo root>   (vite on $PORT; playwright resolvable via NODE_PATH)
// Writes ask-dialog-{streaming,followup,mode-warning}, ask-disabled and settings-ask-model PNGs plus layout.json.
import { chromium } from "playwright";
import { writeFileSync } from "node:fs";
const ROOT = process.argv[2] ?? process.cwd();
const OUT = `${ROOT}/docs/design/ask-phase1/shots`;
const MOCK = `${ROOT}/desktop/test/tauri-mock.js`;
const PORT = process.env.PORT ?? 1420;
const sizes = { desktop: { width: 1280, height: 800 }, phone: { width: 390, height: 844 } };
const T = (n) => `2026-12-15T06:00:${String(n).padStart(2, "0")}Z`;
const longPath = "internal/auth/ratelimit/keyed_by_remote_address_and_forwarded_header_normalisation/limiter_with_a_very_long_file_name_that_cannot_break.go";
const items = [
  { id: "u1", at: T(0), kind: "user", text: "You answer questions about a pull request. Long preamble." },
  { id: "t0", at: T(1), kind: "thinking", text: "hidden thoughts" },
  { id: "tu0", at: T(2), kind: "toolUse", toolUseId: "x0", name: "Read", summary: ".ws-context/untrusted.md", input: "{}" },
  { id: "tr0", at: T(3), kind: "toolResult", toolUseId: "x0", text: "file contents", isError: false },
  { id: "a1", at: T(10), kind: "assistant", text: "The limiter keys on **IP** because the login handler runs before the account is resolved. See `internal/auth/limiter.go`." },
  { id: "tu1", at: T(12), kind: "toolUse", toolUseId: "x1", name: "Bash", summary: "gh pr view 42", input: "{}" },
  { id: "tr1", at: T(13), kind: "toolResult", toolUseId: "x1", text: "Permission to use Bash with command gh pr view 42 has been denied. This is a read-only agent and it cannot reach the network, so it cannot fetch the pull request from the forge. Use the files in .ws-context instead.", isError: true },
  { id: "tu2", at: T(14), kind: "toolUse", toolUseId: "x2", name: "Grep", summary: "Limiter internal/", input: "{}" },
  { id: "a2", at: T(20), kind: "assistant", text: "The tests only cover the per-IP path, so an account lockout is untested." },
  { id: "a3", at: T(25), kind: "assistant", text: `The long path ${longPath} and a long link https://example.com/${"segment/".repeat(14)}end both have to wrap inside the dialog without a horizontal scrollbar.` },
  { id: "a4", at: T(30), kind: "assistant", text: "Next I would check whether `Limiter.Allow` is called before or after the session lookup; that decides whether the key can be the account at all." },
];
const followUp = "Can the limiter key on the account after login instead?";
const answer = { id: "a5", at: T(40), kind: "assistant", text: "Yes, after the session lookup the account id is known; the key could be `acct:<id>` with the IP as a fallback." };
const b = await chromium.launch();
const report = {};
const rect = (e) => { const r = e.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), b: Math.round(r.bottom), r: Math.round(r.right) }; };

async function open(name, { mode, preflight, section = "Reviews" }) {
  const vp = sizes[name];
  const p = await b.newPage({ viewport: vp });
  await p.addInitScript({ path: MOCK });
  // The mock's settings have no askModel (a mock gap); serve the backend default before the app first fetches them.
  await p.addInitScript(() => {
    const h = window.__TAURI_MOCK__.handlers;
    const base = h.settings_get;
    h.settings_get = (a) => { const s = base(a); return { ...s, reviews: { ...s.reviews, askModel: "sonnet" } }; };
  });
  await p.goto(`http://localhost:${PORT}/`);
  await p.waitForTimeout(1000);
  await p.evaluate(({ items, mode, preflight, answer }) => {
    const h = window.__TAURI_MOCK__.handlers;
    window.__sent = [];
    if (preflight) h.ask_preflight = () => preflight;
    const baseSend = h.ask_send;
    h.ask_send = (a) => { window.__sent.push(a.text); return baseSend(a); };
    h.read_transcript = ({ offset }) => {
      const extra = window.__sent.flatMap((t, i) => [{ id: `f${i}`, at: "2026-12-15T06:00:35Z", kind: "user", text: t }, answer]);
      const all = [...items, ...extra];
      return { items: offset > 0 ? all.slice(offset) : all, next: all.length, reset: false, dropped: 0, found: true, permissionMode: mode };
    };
  }, { items, mode, preflight, answer });
  if (section === "Settings" && name === "phone") {
    await p.getByRole("button", { name: /^More$/ }).click();
    await p.waitForTimeout(400);
    await p.getByText("Settings", { exact: true }).last().click();
    await p.waitForTimeout(600);
    await p.locator("div[class*=_option_]", { hasText: /^Reviews$/ }).click();
  } else await p.getByRole("button", { name: new RegExp(`^${section}`) }).first().click();
  await p.waitForTimeout(600);
  return p;
}
async function openDialog(p) {
  await p.getByText("Add rate limiting to login").first().click();
  await p.waitForTimeout(900);
  if (await p.getByRole("button", { name: /Ask Claude/ }).count()) await p.getByRole("button", { name: /Ask Claude/ }).first().click();
  else {
    const mores = p.getByRole("button", { name: "More actions" });
    for (let i = (await mores.count()) - 1; i >= 0; i--) {
      await mores.nth(i).click();
      await p.waitForTimeout(300);
      const it = p.getByRole("menuitem", { name: /Ask Claude/ });
      if (await it.count()) { await it.first().click(); break; }
      await p.keyboard.press("Escape");
    }
  }
  const dlg = p.locator("[role=dialog]", { hasText: "Ask Claude about" });
  await dlg.getByRole("log").waitFor({ timeout: 5000 });
  await p.waitForTimeout(900);
  return dlg;
}
const measure = (p) => p.evaluate(() => {
  const rect = (e) => { const r = e.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), b: Math.round(r.bottom), r: Math.round(r.right) }; };
  const se = document.scrollingElement;
  const d = [...document.querySelectorAll("[role=dialog]")].find((x) => x.textContent.includes("Ask Claude about"));
  const paper = d.querySelector(".MuiDialog-paper") ?? d;
  const log = d.querySelector("[role=log]");
  const ta = d.querySelector("textarea:not([aria-hidden])");
  const taBox = ta.closest(".MuiInputBase-root");
  const buttons = [...d.querySelectorAll("button")].filter((x) => x.offsetParent !== null).map((x) => ({ text: x.textContent.trim() || x.getAttribute("aria-label"), ...rect(x) }));
  const rows = [...log.children].map((c) => ({ text: c.textContent.slice(0, 40), h: Math.round(c.getBoundingClientRect().height), lh: parseFloat(getComputedStyle(c).lineHeight) || null, fs: getComputedStyle(c).fontSize, sw: c.scrollWidth, cw: c.clientWidth, color: getComputedStyle(c).color }));
  const denial = rows.find((r) => /^Denied/.test(r.text));
  const warn = d.querySelector(".MuiAlert-root");
  const overflowing = [...log.querySelectorAll("*")].filter((e) => e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).display !== "inline").map((e) => e.tagName + ":" + e.className + ":" + e.scrollWidth + ">" + e.clientWidth).slice(0, 5);
  const inter = (a, c) => !(a.r <= c.x || c.r <= a.x || a.b <= c.y || c.b <= a.y);
  const regions = { log: rect(log), input: rect(taBox), actions: rect(d.querySelector("[class*=actions]") ?? d) };
  return {
    vp: [innerWidth, innerHeight], docScroll: [se.scrollWidth, se.clientWidth], dialogScroll: [paper.scrollWidth, paper.clientWidth], paper: rect(paper),
    logScroll: [log.scrollWidth, log.clientWidth], logScrollTop: [log.scrollTop, log.scrollHeight, log.clientHeight], rows: rows.length, rowHeights: rows.map((r) => r.h), denial, warn: warn ? { ...rect(warn), text: warn.textContent } : null,
    input: rect(taBox), textarea: rect(ta), taClipped: ta.scrollWidth > ta.clientWidth, buttons, regions,
    overlaps: { logInput: inter(regions.log, regions.input), logActions: inter(regions.log, regions.actions), inputActions: inter(regions.input, regions.actions) },
    overflowing, inView: { input: regions.input.y >= 0 && regions.input.b <= innerHeight, send: buttons.filter((x) => /Send/.test(x.text)).map((x) => x.y >= 0 && x.b <= innerHeight) },
  };
});

for (const name of Object.keys(sizes)) {
  const r = (report[name] = {});
  // 1 streaming (auto mode, no warning)
  let p = await open(name, { mode: "auto" });
  let dlg = await openDialog(p);
  await dlg.getByLabel("Your question").fill("Anything about the tests?");
  await p.waitForTimeout(500);
  await p.screenshot({ path: `${OUT}/ask-dialog-streaming-${name}.png` });
  r.streaming = await measure(p);
  // probe (not product code): what the log looks like if its rows cannot shrink
  await p.addStyleTag({ content: "[role=log] > * { flex: none !important; }" });
  await p.waitForTimeout(300);
  await p.screenshot({ path: `${OUT}/probe-flex-none-${name}.png` });
  r.streamingWithFlexNone = await measure(p);
  await p.reload();
  await p.close();
  p = await open(name, { mode: "auto" });
  dlg = await openDialog(p);
  // 2 follow-up
  await dlg.getByLabel("Your question").fill(followUp);
  await dlg.getByRole("button", { name: /^Send/ }).click();
  await p.waitForTimeout(1500);
  r.followupDialogOpen = await dlg.isVisible();
  r.followupDraftCleared = (await dlg.getByLabel("Your question").inputValue()) === "";
  await dlg.getByLabel("Your question").fill("");
  await p.screenshot({ path: `${OUT}/ask-dialog-followup-${name}.png` });
  r.followup = await measure(p);
  if (name === "phone") {
    await p.setViewportSize({ width: 390, height: 500 });
    await p.waitForTimeout(500);
    await dlg.getByLabel("Your question").click();
    await p.screenshot({ path: `${OUT}/ask-dialog-keyboard-phone.png` });
    r.keyboard = await measure(p);
  }
  await p.close();
  // 3 mode warning
  p = await open(name, { mode: "default" });
  dlg = await openDialog(p);
  await dlg.getByLabel("Your question").fill("Anything about the tests?");
  await p.waitForTimeout(500);
  await p.screenshot({ path: `${OUT}/ask-dialog-mode-warning-${name}.png` });
  r.modeWarning = await measure(p);
  await p.close();
  // 4 disabled
  p = await open(name, { mode: "auto", preflight: { claudeVersion: "2.1.290", supported: false, reason: "Ask Claude needs Claude Code 2.1.302 or newer; found 2.1.290." } });
  await p.getByText("Add rate limiting to login").first().click();
  await p.waitForTimeout(900);
  let btn = p.getByRole("button", { name: /^Ask Claude$/ }).first();
  if (!(await btn.isVisible())) {
    r.disabledInMenu = true;
    const mores = p.getByRole("button", { name: "More actions" });
    for (let i = (await mores.count()) - 1; i >= 0; i--) {
      await mores.nth(i).click();
      await p.waitForTimeout(300);
      if (await p.getByRole("menuitem", { name: /Ask Claude/ }).count()) break;
      await p.keyboard.press("Escape");
    }
    btn = p.getByRole("menuitem", { name: /Ask Claude/ }).first();
  }
  await btn.hover({ force: true });
  await p.waitForTimeout(900);
  await p.screenshot({ path: `${OUT}/ask-disabled-${name}.png` });
  r.disabled = await p.evaluate(() => {
    const el = [...document.querySelectorAll("button,[role=menuitem]")].find((x) => /Ask Claude/.test(x.getAttribute("aria-label") ?? x.textContent) && x.offsetParent !== null);
    const tip = document.querySelector("[role=tooltip]");
    const rr = el?.getBoundingClientRect();
    const tr = tip?.getBoundingClientRect();
    return { ariaDisabled: el?.getAttribute("aria-disabled"), opacity: el && getComputedStyle(el).opacity, color: el && getComputedStyle(el).color, rect: rr && { w: rr.width, h: rr.height }, tooltip: tip?.textContent, tipRect: tr && { x: tr.x, r: tr.right, w: innerWidth }, docScroll: [document.scrollingElement.scrollWidth, innerWidth] };
  });
  await p.close();
  // 5 settings
  p = await open(name, { mode: "auto", section: "Settings" });
  await p.waitForTimeout(900);
  const lab = p.getByText("Ask Claude", { exact: true }).first();
  await lab.scrollIntoViewIfNeeded();
  await p.evaluate(() => document.getElementById("ask-model")?.scrollIntoView({ block: "center" }));
  await p.waitForTimeout(500);
  await p.screenshot({ path: `${OUT}/settings-ask-model-${name}.png` });
  r.settings = await p.evaluate(() => {
    const rect = (e) => { const r = e.getBoundingClientRect(); return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height), r: Math.round(r.right), b: Math.round(r.bottom) }; };
    const q = (id) => document.getElementById(id);
    const ask = q("ask-model");
    const row = ask?.closest("[class*=row],[class*=Row]") ?? ask?.parentElement;
    const labels = [...document.querySelectorAll("label,span,div,h3,h4")].filter((e) => e.children.length === 0 && ["Review agent", "Ask Claude"].includes(e.textContent.trim())).map((e) => ({ t: e.textContent.trim(), ...rect(e) }));
    const selects = [...document.querySelectorAll(".MuiSelect-select")].map((e) => ({ id: e.id, text: e.textContent, ...rect(e) }));
    const ae = selects.find((s) => /ask-model/.test(s.id)) ?? null;
    return { askSelect: ask ? rect(ask) : null, selects, labels, askText: ae?.text, docScroll: [document.scrollingElement.scrollWidth, innerWidth], rowRect: row && rect(row) };
  });
  await p.close();
}
writeFileSync(`${OUT}/layout.json`, JSON.stringify(report, null, 1));
await b.close();
console.log("done");
