// Renders every screen of every mockup page to img/.
//   PW_DIR=/path/to/dir-with-playwright node docs/design/ui-ux/mockups/shoot.mjs [page.html ...]
// Playwright is not a repo dependency: install it in PW_DIR (npm i playwright).
// Output: img/<page>-<screen>-<theme>-<width>.png, plus shell-wide in the contrast
// and graphite schemes. Exits non-zero on a console error, a page error, or when
// index.html and the pages disagree about screen ids.
import { createRequire } from "node:module";
import { pathToFileURL, fileURLToPath } from "node:url";
import fs from "node:fs";
import path from "node:path";

const require = createRequire(process.env.PW_DIR + "/package.json");
const { chromium } = require("playwright");

const dir = path.dirname(fileURLToPath(import.meta.url));
const out = path.join(dir, "img");
fs.mkdirSync(out, { recursive: true });

const only = process.argv.slice(2);
const pages = fs.readdirSync(dir).filter((f) => f.endsWith(".html") && f !== "index.html").sort();
const idsOf = (file) => [...fs.readFileSync(path.join(dir, file), "utf8").matchAll(/<section class="screen" id="([^"]+)"/g)].map((m) => m[1]);

// Check: index.html lists exactly the screen ids that exist in the pages.
const index = fs.readFileSync(path.join(dir, "index.html"), "utf8");
const listed = new Set([...index.matchAll(/<a href="[a-z0-9-]+\.html#([^"]+)"><code>/g)].map((m) => m[1]));
const existing = new Set(pages.flatMap(idsOf));
const missing = [...existing].filter((i) => !listed.has(i));
const extra = [...listed].filter((i) => !existing.has(i));
if (missing.length || extra.length) {
  console.error(`index.html disagrees with the pages.\n  missing from index: ${missing.join(", ") || "-"}\n  not in any page: ${extra.join(", ") || "-"}`);
  process.exit(1);
}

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
    await p.screenshot({ path: path.join(out, name) });
    count++;
  };
  for (const file of pages) {
    if (only.length && !only.includes(file)) continue;
    const page = file.replace(/\.html$/, "");
    for (const id of idsOf(file)) {
      const screen = id.startsWith(page + "-") ? id.slice(page.length + 1) : id;
      for (const theme of ["dark", "light"]) await shoot(file, id, theme, "default", `${page}-${screen}-${theme}-${width}.png`);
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
