import { chromium } from "playwright";
// Usage: node take-shots.mjs <repo root>   (vite on :1420; playwright resolvable from NODE_PATH or this script's directory)
const ROOT = process.argv[2] ?? process.cwd();
const OUT = `${ROOT}/docs/design/ask-phase1/shots`;
const MOCK = `${ROOT}/desktop/test/tauri-mock.js`;
const sizes = { desktop: { width: 1280, height: 800 }, phone: { width: 390, height: 844 } };
const items = [
  { id: "u1", at: "2026-12-15T06:00:00Z", kind: "user", text: "You answer questions about a pull request. Long preamble." },
  { id: "t0", at: "2026-12-15T06:00:01Z", kind: "thinking", text: "hidden thoughts" },
  { id: "tu0", at: "2026-12-15T06:00:02Z", kind: "toolUse", toolUseId: "x0", name: "Read", summary: ".ws-context/untrusted.md", input: "{}" },
  { id: "tr0", at: "2026-12-15T06:00:03Z", kind: "toolResult", toolUseId: "x0", text: "file contents", isError: false },
  { id: "a1", at: "2026-12-15T06:00:10Z", kind: "assistant", text: "The limiter keys on **IP** because the login handler runs before the account is resolved. See `internal/auth/limiter.go`." },
  { id: "tu1", at: "2026-12-15T06:00:12Z", kind: "toolUse", toolUseId: "x1", name: "Bash", summary: "gh pr view 42", input: "{}" },
  { id: "tr1", at: "2026-12-15T06:00:13Z", kind: "toolResult", toolUseId: "x1", text: "Permission to use Bash with command gh pr view 42 has been denied. This is a read-only agent and it cannot reach the network.", isError: true },
  { id: "tu2", at: "2026-12-15T06:00:14Z", kind: "toolUse", toolUseId: "x2", name: "Grep", summary: "Limiter internal/", input: "{}" },
  { id: "a2", at: "2026-12-15T06:00:20Z", kind: "assistant", text: "The tests only cover the per-IP path, so an account lockout is untested." },
];
const b = await chromium.launch();
for (const [name, vp] of Object.entries(sizes)) {
  const p = await b.newPage({ viewport: vp });
  await p.addInitScript({ path: MOCK });
  await p.goto(`http://localhost:${process.env.PORT ?? 1420}/`);
  await p.waitForTimeout(1000);
  await p.getByRole("button", { name: /^Reviews/ }).first().click();
  await p.waitForTimeout(600);
  await p.evaluate((items) => {
    window.__TAURI_MOCK__.handlers.read_transcript = ({ offset }) => ({ items: offset > 0 ? [] : items, next: items.length, reset: false, dropped: 0, found: true, permissionMode: "default" });
  }, items);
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
  await dlg.getByLabel("Your question").fill("Why does the limiter key on IP and not on the account?");
  await p.waitForTimeout(700);
  await p.screenshot({ path: `${OUT}/ask-conversation-${name}.png` });
  const m = await p.evaluate(() => { const se = document.scrollingElement; const d = [...document.querySelectorAll("[role=dialog]")].find((x) => x.textContent.includes("Ask Claude about")); const log = d.querySelector("[role=log]"); return { docScroll: [se.scrollWidth, se.clientWidth], dialogScroll: [d.scrollWidth, d.clientWidth], rows: log.children.length, rowHeights: [...log.children].map((c) => Math.round(c.getBoundingClientRect().height)) }; });
  console.log(name, JSON.stringify(m));
  await p.close();
}
await b.close();
