// baseline-dialog.mjs: Ask Phase 0 baseline, measurement 4 (click to dialog
// visible). Drives the Vite dev server in Chromium with desktop/test/tauri-mock.js
// and a reviews_ask delayed 3600 ms. This is NOT the Tauri webview and the IPC
// is mocked (the pod has no display).
//
// Usage: node baseline-dialog.mjs <vite url> <mock path> [samples]
// Env:   PW_DIR, a directory with `npm i playwright` done (kept outside the repo).
// Prints one JSON line per sample, then a summary line.
import { createRequire } from "node:module";
import path from "node:path";

const [url, mockPath, samplesArg] = process.argv.slice(2);
if (!url || !mockPath) {
  console.error("usage: node baseline-dialog.mjs <vite url> <mock path> [samples]");
  process.exit(2);
}
const pwDir = process.env.PW_DIR;
if (!pwDir) {
  console.error("set PW_DIR to a directory with playwright installed");
  process.exit(2);
}
const { chromium } = createRequire(path.join(pwDir, "x.js"))("playwright");
const samples = Number(samplesArg ?? 5);
const ipcDelayMs = 3600;

const browser = await chromium.launch();
const rows = [];
try {
  for (let i = 1; i <= samples; i++) {
    const context = await browser.newContext({ permissions: ["clipboard-read", "clipboard-write"] });
    const page = await context.newPage();
    await page.addInitScript({ path: mockPath });
    await page.addInitScript((delay) => {
      const handlers = window.__TAURI_MOCK__.handlers;
      const real = handlers.reviews_ask;
      handlers.reviews_ask = (args) => new Promise((resolve) => setTimeout(() => resolve(real(args)), delay));
    }, ipcDelayMs);
    await page.goto(url);
    await page.getByRole("button", { name: /^Reviews/ }).click();
    await page.getByText("#311 Move retries into the client").click();
    const button = page.getByRole("button", { name: "Ask Claude" });
    await button.waitFor();
    const start = Date.now();
    await button.click();
    const afterClick = Date.now();
    await page.getByRole("dialog").waitFor({ state: "visible" });
    const visibleAt = Date.now();
    // Wait for the delayed IPC so the Timings pane has the full marks.
    await page.getByText("Ready for your question").waitFor({ timeout: 15000 });
    await page.getByText("Timings", { exact: true }).click();
    await page.getByRole("button", { name: "Copy JSON" }).click();
    const copied = JSON.parse(await page.evaluate(() => navigator.clipboard.readText()));
    const marks = copied.desktop ?? copied;
    const row = {
      sample: i,
      click_to_dialog_ms: visibleAt - afterClick,
      click_call_ms: afterClick - start,
      dialog_painted_minus_t0_ms: marks.dialog_painted - marks.t0,
      ipc_returned_minus_t0_ms: marks.ipc_returned - marks.t0,
    };
    rows.push(row);
    console.log(JSON.stringify(row));
    await context.close();
  }
} finally {
  await browser.close();
}
const median = (values) => {
  const sorted = [...values].sort((a, b) => a - b);
  const mid = sorted.length >> 1;
  return sorted.length % 2 ? sorted[mid] : (sorted[mid - 1] + sorted[mid]) / 2;
};
const field = (name) => rows.map((r) => r[name]);
console.log(
  JSON.stringify({
    summary: {
      n: rows.length,
      click_to_dialog_ms: { median: median(field("click_to_dialog_ms")), max: Math.max(...field("click_to_dialog_ms")) },
      dialog_painted_minus_t0_ms: { median: median(field("dialog_painted_minus_t0_ms")), max: Math.max(...field("dialog_painted_minus_t0_ms")) },
    },
  }),
);
