# PR 3 constraints: proven environment facts

Facts the designer measured on 2026-12-02 in a ws-online pod, at
`origin/docs/ui-mockups` (`c8300e8`). Every implementer, reviewer and
verifier of [tasks-impl.md](tasks-impl.md) reads this page first. When a
fact here turns out wrong, fix this page in the same commit.

## Toolchain

| Fact | Value | How it was proven |
|---|---|---|
| Node in the pod | v20.19.2, npm 9.2.0 (`/usr/bin/node`) | `node -v` |
| Node in the image | `node:22-trixie-slim` (deploy/docker/Dockerfile:21), which runs `npm ci && npm run build` in `desktop/` | read the Dockerfile |
| Installed versions | @mui/material 9.5.0, react 19.3.1, vite 8.3.8, vitest 5.1.0, jsdom 29.1.1, typescript 5.9.3, @testing-library/user-event 14.6.10 | `node_modules/*/package.json` |
| vite 8 on Node 20 | Supported: vite's `engines` is `^20.19.0 \|\| >=22.12.0` | `npm run build` passed |
| vitest 5 on Node 20 | Works, with an `EBADENGINE` warning (vitest wants `^22.12.0`; jest-dom 7 wants `>=22`). Not an error | full suite passed |
| `npm ci` | 6 s, exit 0, 428 packages; prints `EBADENGINE` warnings and "10 vulnerabilities" (pre-existing; not ours) | `cd desktop && npm ci` |
| `npm run typecheck` | 11 s, exit 0 | |
| Full suite | `npx vitest run --maxWorkers=4 --testTimeout=60000`: **152 files, 2113 tests, all passed, 150 s wall** (load average 16–19 on 48 cores) | |
| `npm run build` | 13 s, exit 0 (`tsc --noEmit && vite build`); one chunk-size note, no error. `public/` is copied to `dist/` as is | |
| Vitest output | The default reporter prints nothing until the end when stdout is not a TTY. A run that looks silent for 2–3 minutes is still running: wait for its completion notice, don't poll it |
| Test file pattern | `src/**/*.test.ts(x)`; setup `src/test/setup.ts` (jest-dom, `__TAURI_INTERNALS__ = {}`, cleanup). Helpers: `src/test/render.tsx` (`renderWithStore`, `testStore`), `src/test/fixtures.ts` |
| Node types | The project has **no `@types/node`**. A test that reads a file declares the module in `src/test/nodeFs.d.ts` (today only `readFileSync(file: URL, "utf8")`). Add any other Node API you need there (e.g. `execFileSync` from `node:child_process`); do not add `@types/node` |
| Reading a repo file in a test | `readFileSync(new URL("../../../docs/ui/tokens.css", import.meta.url), "utf8")` (see `features/wiki/wikiStyles.test.ts`) |
| CSS Modules in tests | `css.modules.classNameStrategy: "non-scoped"`: class names in jsdom are the plain names from the module (`styles.toast` → `toast`) |

**No new runtime dependency is needed for PR 3.** Icons are inline SVG
(iconography.md), toasts, splitters, lists and drawers are built on MUI 9
and React. If a task still believes it needs one, it stops and reports;
the verifier would then also run `npm ci` under Node 22 (the image's), since
Node 20/npm 9 and npm 10 resolve optional lock entries differently.

## CI

`.github/workflows/ci.yml` runs, besides the Go tests, `make lint`, a Windows
build and the Docker image build (`npm ci && npm run build` under Node 22), a
`ui-docs` job (Node 22) with the token contrast gate, the mockup check and, since
T39, the desktop `npm ci && npm run typecheck && npx vitest run --maxWorkers=2
--testTimeout=60000`. That is the Node half of `make desktop-test`; its Rust
half (`cargo test`, `clippy`) is **not** run in CI. Before T39 CI ran no desktop
tests and no typecheck. The verifier also runs the build and the contrast check.
CHECKS for the verifier:

```bash
cd desktop && npm ci && npm run typecheck \
  && npx vitest run --maxWorkers=2 --testTimeout=60000 \
  && npm run build && node ../docs/ui/contrast.mjs
```

## Content Security Policy and theme-init.js

| Surface | CSP | Effect on `/theme-init.js` |
|---|---|---|
| Tauri desktop | `default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src ipc: http://ipc.localhost` (desktop/src-tauri/tauri.conf.json:24) | No `script-src`, so `default-src 'self'` applies: a same-origin **file** script is allowed, an inline `<script>` is blocked. `theme-init.js` must be a file in `desktop/public/` |
| Workspace Online | `CONTENT_SECURITY_POLICY` in desktop/src-tauri/src/online/server.rs:44: `default-src 'self'; … worker-src 'self'; manifest-src 'self'; frame-ancestors 'none'`; files served by `ServeDir` from `WS_ONLINE_WEB_DIR` (`/opt/ws-online/web` in the image = `desktop/dist`) | Same: a file script is allowed |
| Cache headers (online) | `cache_policy` (server.rs:478) sends `no-cache` only for `index.html`, `sw.js`, `manifest.webmanifest`, `/` and extension-less paths; `/theme-init.js` gets no `Cache-Control` | Acceptable: the browser revalidates heuristically; the script is 20 lines |
| Service worker | `desktop/public/sw.js` caches `["/", "/manifest.webmanifest"]` at install and `/assets/`, `/icons/` cache-first | Add `"/theme-init.js"` to `SHELL` so the installed PWA paints the right theme offline (T2) |
| `style-src 'unsafe-inline'` | allowed on both | Emotion (MUI) and `style=` attributes keep working; setting `document.documentElement.style.colorScheme` is fine |

**No Rust or Go change is needed.** Keep the script a classic file
(`<script src="/theme-init.js"></script>`, no `type="module"`, no
`defer`/`async`) in `<head>` before any stylesheet; Vite leaves
`public/` files untouched.

## jsdom limits (what unit tests can't prove)

| Limit | Consequence |
|---|---|
| No layout: `getBoundingClientRect`, `offsetWidth`, `clientHeight` are 0 | Tap-target sizes, overlap, horizontal scroll, sticky positions and splitter drag distances are checked with Playwright (the screenshots task), not Vitest. Unit tests for `SplitPane` drive it with the keyboard and with synthetic `pointerdown/move/up` carrying `clientX/clientY`, and read `aria-valuenow`, never a measured width |
| `window.matchMedia` is **undefined** | MUI `useMediaQuery` returns `false` (desktop layout). Your code must guard: `window.matchMedia?.(query)`; tests that need phone or dark mode stub it (pattern: `features/agents/EntryPane.test.tsx:223-240`, restore in `finally`) |
| No CSS cascade from `tokens.css` | `getComputedStyle(el).getPropertyValue("--color-bg")` is empty in jsdom unless the test injects the CSS. `buildMuiTheme(read)` takes a `read` function so tests pass a fake |
| `HTMLCanvasElement.getContext` not implemented | Prints "Not implemented" warnings (xterm, mermaid); harmless, pre-existing |
| `document.visibilityState` | Settable with `Object.defineProperty(document, "visibilityState", { value: "hidden", configurable: true })` + `document.dispatchEvent(new Event("visibilitychange"))` |
| Fake timers | `vi.useFakeTimers({ shouldAdvanceTime: true })` with `userEvent.setup({ advanceTimers: vi.advanceTimersByTime })` for toast durations and spinner delays |
| `localStorage` | Real (jsdom), shared across tests in one file: `localStorage.clear()` in `beforeEach` of every test that persists (`ws.theme`, `ws.scheme`, `ws.layout.*`, `ws.disclosure.*`) |

## MUI 9 facts

| Question | Answer |
|---|---|
| `Button` `loading` | **Exists**: `loading?: boolean \| null`, `loadingIndicator`, `loadingPosition` (node_modules/@mui/material/Button/Button.d.ts:57-68). With `loading` the button is disabled and shows a spinner. No wrapper needed (decision 5). Tests: `expect(button).toBeDisabled()` and the progressbar inside it |
| `ToggleButtonGroup` | Used today in 3 places; `exclusive` gives `aria-pressed` per button |
| `Tabs` | Gives `role="tablist"`/`tab`, arrow keys, `aria-selected` |
| `Drawer` | `anchor`, `variant="temporary"` (modal, focus trap) or `"persistent"`; `ModalProps.disableEscapeKeyDown` for busy |
| Theme | `createTheme` with `palette.mode`, `zIndex`, `components.*.styleOverrides`, `transitions.duration`. `cssVariables` is **not** used (color-and-theming.md) |

## Screenshots (Playwright)

Proven: Vite 8 dev server on Node 20 plus Playwright 1.65.1 with the cached
`chromium_headless_shell-1255` (no download needed): a 1440×900 shot took
5 s including launch; scroll width 1440 at 1440, 390 at 390.

```bash
mkdir -p $CLAUDE_JOB_DIR/tmp/pw && cd $CLAUDE_JOB_DIR/tmp/pw && npm init -y && npm i playwright@1.65.1
# scripts live in that folder (ESM import ignores NODE_PATH)
cd <repo>/desktop && npx vite --port 1421 --strictPort   # run_in_background; 1420 may be taken
```

```js
// shot.mjs in $CLAUDE_JOB_DIR/tmp/pw
await page.addInitScript({ path: "<repo>/desktop/test/tauri-mock.js" });           // desktop app
// web app (Workspace Online): add web-mock.js AFTER tauri-mock.js
await page.addInitScript(() => { localStorage.setItem("ws.theme", "dark"); localStorage.setItem("ws.scheme", "default"); });
await page.emulateMedia({ reducedMotion: "reduce" });
```

| Mock | What it covers |
|---|---|
| `desktop/test/tauri-mock.js` (2128 lines) | Defines `window.__TAURI_INTERNALS__` (`invoke`, `transformCallback`, `metadata`) with sample data for every command the app calls (agents incl. needs-input, offline env, children; repos; reviews with a report; loops; artifacts; wiki; stats; settings incl. environments and models). Unknown commands log `tauri-mock: unhandled command <cmd>` with `console.warn` (line 2120): listen for it |
| `desktop/test/web-mock.js` (207 lines) | Load after `tauri-mock.js`. Removes `__TAURI_INTERNALS__`, turns the same handlers into the web build's `/api` fetches and WebSocket, logged in as `me`, push `subscribed`; `window.__WEB_MOCK__` lets a script change `authenticated`/`push` |

Stop Vite by its PID (`kill <pid>`), never `pkill -f <pattern>`: it matches
the shell running it and kills your own command (it did, here). Delete
`.playwright-mcp/` if a tool creates it.

## Tests that pin strings and counts

Renames ([terminology](../../ui/terminology.md#renames-this-implies)) break
these tests; the task that renames a string updates them (never delete the
assertion; change the expected text):

| String today | Source | Tests that pin it |
|---|---|---|
| "N waiting for you" / "waiting" | App.tsx:223,236; NewAgentDialog.tsx | App.test.tsx, NewAgentDialog.test.tsx |
| "Waiting" (idle) | features/agents/status.ts; ConversationView.tsx | status.test.ts, ConversationView.test.tsx |
| "All workspaces", "No workspaces yet." | Sidebar.tsx | Sidebar.test.tsx |
| "Select a workspace…" | App.tsx (Main, OrphanShell) | App.test.tsx |
| "Rename workspace", "old environment", "Open...", "Open in Editor" | EntryPane.tsx | EntryPane.test.tsx |
| "New shell workspace", "Open shell" | NewShellDialog.tsx | NewShellDialog.test.tsx |
| "Restore stopped" | AgentsActions.tsx | AgentsActions.test.tsx, App.test.tsx |
| "Open Stats" | StatsBar.tsx | StatsBar.test.tsx |
| "Event" (T23 renamed it "Verdict") | CommentDialog.tsx | ActionDialogs.test.tsx |
| "Open on GitHub" | ReviewsPane.tsx, CommentDialog.tsx | ActionDialogs.test.tsx, ReviewsPane.test.tsx |
| "Roles" (models) | ModelsGroup.tsx, RolesGroup.tsx | RolesGroup.test.tsx (check ModelsGroup.test.tsx too) |
| "Run code on …" / "Run on …" | ConfirmRemoteCodeDialog.tsx | ConfirmRemoteCodeDialog.test.tsx, LoopForm.test.tsx |
| "Reload" | MemoryDialog.tsx, WikiEditor.tsx (stays there: conflict), useArtifactDetail.ts | MemoryCard.test.tsx, WikiEditor.test.tsx |
| "Loading..." | ArtifactsList.tsx, WikiGraph.tsx, WikiPane.tsx | ArtifactsList.test.tsx |
| `window.confirm` | WikiEditor.tsx | WikiEditor.test.tsx |
| `state.ui.notice` (45 reads) | App.tsx | agentsSlice, ArtifactsPane, MarkdownViewer, ThreadList, artifactsSlice, loopDataSlice, loopsSlice, reposSlice, ActionDialogs, actionsSlice, reportsSlice, reviewsSlice, ReplyBox, terminalsSlice, wikiSlice tests (15 files); T6 replaces them with `lastNotice(state)` |
| `title=` tooltips | 72 `title=` in non-test .tsx | Tests that query `getByTitle` must move to `getByRole(…, { name })` when the area task replaces `title=` with `IconButton`/`Tooltip` |
| Dialog roles | 33 non-test files render `<Dialog`; their tests use `getByRole("dialog")` | A Drawer (MUI `Drawer` temporary) renders `role="presentation"` + a paper: give the drawer paper `role="dialog"` and `aria-labelledby` (T8) so those queries keep working |

Grep before you rename: `grep -rn "<old text>" desktop/src` (the pod's
`grep` is ugrep; `--include` globs are not supported the GNU way, so pipe
through `grep test` instead).

## Load and timeouts

- The pod is shared (load 16–19 while measuring). Always pass
  `--testTimeout=60000`; run one heavy command at a time with
  `--maxWorkers=2` in task children.
- Scope test runs to the task's folders first
  (`npx vitest run src/ui src/features/agents --maxWorkers=2 --testTimeout=60000`), then the full suite once before the verdict.
- A timeout in a file the task never touched is load, not a regression:
  rerun that file alone before reporting it.

## Storage keys (existing and new)

| Key | Owner | Status |
|---|---|---|
| `ws.sidebarCollapsed` | uiSlice.ts | existing, kept (list column collapse) |
| `ws.agentDetailsExpanded` | features/agents/detailsPreference.ts | existing, kept (Details disclosure for agents) |
| `ws.environment.last` | create flows | existing, kept |
| `ws.theme`, `ws.scheme` | `styles/useTheme.ts`, `public/theme-init.js` | new (T2) |
| `ws.layout.listWidth.<section>`, `ws.layout.agentDetailsHeight`, `ws.layout.artifactMarginWidth`, `ws.layout.wikiEditorSplit` | `ui/SplitPane.tsx` | new (T9, used by T13, T16, T23, T24) |
| `ws.disclosure.<id>` | `ui/Disclosure.tsx` | new (T7) |
