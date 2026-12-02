# PR 3 tasks: implement the design system in `desktop/`

The task plan for PR 3 of the [UI/UX overhaul](README.md). Haiku
implementers take one task each (`## T<n>.`), Sonnet reviews it, the
orchestrator merges it into `feat/ui-ux-update`. Environment facts:
[constraints.md](constraints.md). Everything that moves or is removed:
[moved-removed.md](moved-removed.md).

## Top rules (every task)

1. **Read first, in this order:** [constraints.md](constraints.md); [docs/ui/README.md](../../ui/README.md); [components.md](../../ui/components.md); [tokens.md](../../ui/tokens.md); then only the guideline sections your task names; then the mockup screens your task names, opened as files (`docs/ui/mockups/<page>.html#<id>`; the CSS for every mockup primitive is in [mockups/kit.css](../../ui/mockups/kit.css) under the same class name, e.g. `.toast`, `.drawer`, `.splitter`, and uses only tokens: port those rules). If a page your task names is not in the branch yet, use its screen spec in [tasks-mockups.md](tasks-mockups.md) (same id).
2. **Keep every feature.** Every action, field, fact and state of the files you touch stays reachable on desktop and phone. Anything you move (to `⋯`, a drawer, a disclosure, the More sheet) or remove gets a row in [moved-removed.md](moved-removed.md) in your commit (set its Status to `done` if the row exists). Removing a feature is not allowed; removing a duplicate or a decoration (spinner, glyph) is, with a row.
3. **Tokens only.** In `.module.css` and `style=`: no hex, `rgb()`/`rgba()`, `hsl()`, z-index number, duration in ms, or px value that a token covers (font sizes, line heights, spacing 2/4/6/8/12/16/20/24/32/40/48, radii 2/4/6/8/12/999, control and row heights, icon sizes). Allowed px: 1px borders, 0, and values with no token (state why in a comment). Use `var(--token)` with no fallback. Old alias names (`--bg`, `--panel`, `--panel-raised`, `--border`, `--text`, `--text-muted`, `--accent`, `--selected`, `--danger`) are replaced by their `--color-*` names in every file you touch.
4. **Primitives, not hand-rolled.** Use `desktop/src/ui/*` (from T3–T12) for buttons with icons, menus, chips, tags, disclosures, drawers, confirms, empty/error/loading states, lists. MUI `Button`, `TextField`, `Tabs`, `Switch`, `Checkbox`, `Select`/`TextField select`, `Alert` (inline form/section messages only) stay MUI, themed. No `title=` attribute (except `<abbr>`/`<iframe>`): use `IconButton` (label → aria-label + Tooltip) or visible text.
5. **Words:** [terminology.md](../../ui/terminology.md): sentence case, verb-first buttons, `…` (one character) when a button opens a form/menu/confirm, the renames table. Never `...`.
6. **Breakpoints** come from `desktop/src/styles/breakpoints.ts` (T1) in TS (`useMediaQuery(PHONE_QUERY)`); CSS uses only `@media (max-width: 720px)`, `(min-width: 721px) and (max-width: 1099px)`, `(min-width: 1100px)`, `(pointer: coarse)`, `(hover: none)`, `(prefers-reduced-motion: reduce)`. Delete any 899px/480px queries in files you touch.
7. **Tests.** Update every test your change breaks by changing the expectation, never by deleting the assertion or the coverage. Add tests for what you add: behaviour, aria (query by role and name), keyboard, persistence (`localStorage`), and feedback states. **Mutation check:** for each new test, break its target on a scratch copy (`cp X.tsx /tmp/X.bak`, edit, run the test, restore with `cp`) and confirm the test fails; list the mutations and results in your report.
8. **Heavy checks one at a time**, always `--maxWorkers=2 --testTimeout=60000`. Run your task's folders first, then the full suite once before the verdict. A timeout in a file you didn't touch: rerun that file alone (load, see constraints.md).
9. **Commit and push after each file** you finish (and before the full suite): `git add <file> && git commit -m "<type>(desktop): …" && git push`. Conventional commits (`feat(desktop):`, `refactor(desktop):`, `test(desktop):`, `docs(design):`). **Every commit message ends with** `Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>` (the user's explicit instruction for this run; it overrides the repo/handbook no-trailer rule).
10. **Never wait with a loop on `pgrep -f <pattern>`** (it matches itself); never `pkill -f` (it kills your own shell). Run long commands as background commands and wait for their completion notice, or `wait <pid>`. Before `ws machine result`, make sure none of your background jobs (Vite, vitest) is still running.
11. **Never wait on a permission prompt.** If a command is refused, pick another way or list it under `## Not run here` in your report; record `PASS` if everything that could run passed.
12. **Don't change** Rust, Go, `package.json`/`package-lock.json`, or files another task owns (each task lists its files; "owns" means only that task edits them in its group). If you must touch an unlisted file, keep the change minimal and say why in the report.
13. Report: files changed, tests added/updated (with the mutation results), the moved-removed rows you added, checks run with counts and times, `## Not run here`, and anything that differs from this spec.
14. **Living mockups.** The mockups in [`docs/ui/mockups/`](../../ui/mockups/index.html) are living documentation of the UI, not part of this design. A task that changes the UI updates the matching mockup screen (and its `index.html` entry) in the same commit and regenerates its screenshots (see [docs/ui/mockups.md](../../ui/mockups.md) and [checklist.md](../../ui/checklist.md)). Screenshots of the implementation (T36) go to `docs/ui/screenshots/`, not into `docs/design/`.

## Order and parallel groups

Tasks in one group touch disjoint files and can run side by side
(memory permitting: at most one heavy implementer per 8 GB). A task starts
when everything in its "Depends on" has merged.

| Group | Tasks | After |
|---|---|---|
| A | T1 | — |
| B | T2 ∥ T4 ∥ T9 | T1 |
| C | T3 ∥ T5 ∥ T6 ∥ T7 ∥ T8 ∥ T11 ∥ T12 | T2 and T4 (T3 needs both; the rest need T4) |
| D | T10 | T7 |
| E | T13 | T5, T6, T8, T9, T10, T11 |
| F | T14 | T13, T12 |
| G | T15 ∥ T16 ∥ T17 ∥ T18 ∥ T19 ∥ T20 ∥ T21 ∥ T22 ∥ T23 ∥ T24 ∥ T25 ∥ T26 ∥ T27 ∥ T28 ∥ T29 ∥ T30 ∥ T31 ∥ T32 ∥ T33 ∥ T34 | T14 |
| H | T35 | all of G |
| I | T36 (Sonnet, run by the orchestrator) | T35 |

| Id | Title | Depends on | Group | Size |
|---|---|---|---|---|
| T1 | Tokens in the app | — | A | small |
| T2 | Theme state, pre-paint script and MUI theme | T1 | B | |
| T3 | Settings › Appearance and SegmentedControl | T2, T4 | C | |
| T4 | Icons, IconButton and Kbd | T1 | B | |
| T5 | OverflowMenu, MenuButton and PaneHeader | T4 | C | |
| T6 | Toast system | T4 | C | |
| T7 | Disclosure, InlinePanel, InlineEditor, SaveStatus | T4 | C | |
| T8 | Drawer, BottomSheet, ConfirmDialog | T4 | C | |
| T9 | SplitPane | T1 | B | |
| T10 | EmptyState, ErrorState, Banner, Spinner, ListSkeleton, DisabledReason | T7 | D | |
| T11 | Tag, ChipButton, CountBadge, StatusDot, SearchField, Card, DataTable | T4 | C | |
| T12 | List, ListRow and Tree | T4 | C | |
| T13 | App shell layout and web shell | T5, T6, T8, T9, T10, T11 | E | |
| T14 | Rail, phone bottom navigation, More sheet, shortcuts | T12, T13 | F | |
| T15 | Agents list | T14 | G | |
| T16 | Agent detail pane | T14 | G | |
| T17 | Conversation view | T14 | G | |
| T18 | Terminal and reply box | T14 | G | |
| T19 | New agent and new shell drawers | T14 | G | |
| T20 | Reviews list, top bar, Watched repos | T14 | G | |
| T21 | Pull request pane and review agents | T14 | G | |
| T22 | Findings report | T14 | G | |
| T23 | Post a review and Fix drawers | T14 | G | small |
| T24 | Loops list, detail and form | T14 | G | |
| T25 | Loop history and memory | T14 | G | |
| T26 | Repos | T14 | G | |
| T27 | Artifacts list and pane | T14 | G | |
| T28 | Artifact viewers and comments | T14 | G | |
| T29 | Wiki list, tree, search, graph, check | T14 | G | |
| T30 | Wiki page and editor | T14 | G | |
| T31 | Stats and status bar | T14 | G | |
| T32 | Settings (1): list, pane, Repos, Reviews, Forges, Notifications, Workspaces | T14 | G | |
| T33 | Settings (2): Models | T14 | G | |
| T34 | Settings (3): Agent roles, Environments, About | T14 | G | |
| T35 | Cleanup: aliases, dead CSS, literal guard | T15–T34 | H | |
| T36 | Screenshots and layout checks | T35 | I | |

36 tasks, more than the 15–25 aimed for: every screen task stays at about
six substantially changed files so a Haiku implementer stays under 100K
tokens of context (EntryPane.tsx alone is 653 lines, ModelsGroup.tsx 1036).

Shared seams fixed here so parallel tasks don't collide:

- **Undo and toast commands** register through `desktop/src/ui/undo.ts` (T6). Each area registers its handlers in its own new file `features/<area>/undo.ts`, imported for its side effect by the component that dispatches the toast. Nobody edits `ui/undo.ts` after T6.
- **StatusDot**: T11 creates `ui/StatusDot.tsx`. `features/agents/StatusDot.tsx` stays until T35; each area task switches its own imports.
- **Phone Back**: T5's `PaneHeader` renders Back on phone and reports itself through `ui/paneChrome.ts`; T13's shell hides its fallback back bar while a `PaneHeader` is mounted. T35 deletes the fallback.
- **Old `Main`/`OrphanShell`** move out of `App.tsx` into `features/agents/AgentsMain.tsx` in T13 (unchanged); T15 restyles them.
- **Slices**: each slice file is owned by one area task (named in its Files). Toast wording changes happen in the slice owner's task.

---

## T1. Tokens in the app

- **Depends on**: — · **Group**: A · **Size**: small
- **Read**: tokens.md (all), color-and-theming.md › "Applying the theme before first paint" items 4 and 6, layout.md › Breakpoints, accessibility.md › Focus.
- **Files**:
  - create `desktop/src/styles/tokens.css`: a **byte-identical** copy of `docs/ui/tokens.css` (`cp docs/ui/tokens.css desktop/src/styles/tokens.css`).
  - create `desktop/src/styles/tokens.test.ts`.
  - create `desktop/src/styles/breakpoints.ts`.
  - modify `desktop/src/test/nodeFs.d.ts` (add `node:child_process`).
  - modify `desktop/src/index.css`, `desktop/src/main.tsx`.
- **breakpoints.ts** (exactly):
  ```ts
  export const PHONE_QUERY = "(max-width: 720px)";
  export const COMPACT_QUERY = "(min-width: 721px) and (max-width: 1099px)";
  export const WIDE_QUERY = "(min-width: 1100px)";
  export const COARSE_QUERY = "(pointer: coarse)";
  export const REDUCED_MOTION_QUERY = "(prefers-reduced-motion: reduce)";
  ```
- **nodeFs.d.ts** adds:
  ```ts
  declare module "node:child_process" {
    export function execFileSync(file: string, args: readonly string[], options: { readonly encoding: "utf8" }): string;
  }
  ```
  (keep the existing `node:fs` block; add `readdirSync(dir: URL): string[]` only if T35 needs it, not now).
- **tokens.test.ts**: two tests.
  1. `"the app's tokens.css is byte-identical to docs/ui/tokens.css"`: `readFileSync(new URL("./tokens.css", import.meta.url), "utf8")` equals `readFileSync(new URL("../../../docs/ui/tokens.css", import.meta.url), "utf8")`.
  2. `"every token pair passes the contrast check"`: `execFileSync("node", [contrastPath, tokensPath], { encoding: "utf8" })` where both are `new URL(...).pathname` of `../../../docs/ui/contrast.mjs` and `./tokens.css`; it throws on exit 1, so the test is `expect(() => run()).not.toThrow()` plus `expect(output).toMatch(/, 0 below minimum/)`.
- **main.tsx**: first import becomes `import "./styles/tokens.css";`, then `@xterm/xterm/css/xterm.css`, then `./index.css`. Nothing else (the theme comes in T2).
- **index.css**: delete the whole `:root { … }` block (its names now come from the alias block at the end of `tokens.css`; `--status-*` and `--font-mono` are defined there). Replace with:
  ```css
  :root { color-scheme: dark; }
  html, body, #root { height: 100%; margin: 0; }
  body {
    background: var(--color-bg); color: var(--color-text);
    font-family: var(--font-sans); font-size: var(--font-size-base); line-height: var(--line-height-base);
    -webkit-font-smoothing: antialiased; overflow: hidden;
  }
  :focus-visible { outline: var(--focus-ring-width) solid var(--color-focus-ring); outline-offset: var(--focus-ring-offset); }
  mark { background: var(--color-highlight); color: var(--color-text); }
  .sr-only { position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; border: 0; }
  ```
  (`color-scheme` is overwritten by T2's script; `.sr-only` is used by T6 and T13.)
- **Acceptance**: the app renders with the new dark values (shell.html#shell-wide colours); `node docs/ui/contrast.mjs desktop/src/styles/tokens.css` exits 0; no module changed yet (aliases keep them working).
- **Tests**: the two above. Mutation: change one byte in the app copy → test 1 fails; set `--color-text-muted` to `#555555` in the app copy → both fail. Restore.
- **Verify**:
  ```bash
  cd desktop && npm run typecheck && npx vitest run src/styles --maxWorkers=2 --testTimeout=60000 \
    && npx vitest run --maxWorkers=2 --testTimeout=60000 && npm run build && node ../docs/ui/contrast.mjs src/styles/tokens.css
  ```

## T2. Theme state, pre-paint script and MUI theme

- **Depends on**: T1 · **Group**: B (∥ T4, T9) · **Size**: normal
- **Read**: color-and-theming.md (all), motion.md › Reduced motion, constraints.md › CSP.
- **Files**:
  - create `desktop/public/theme-init.js` (the exact script in color-and-theming.md § "Applying the theme before first paint" item 1).
  - modify `desktop/index.html`: in `<head>`, **before** the manifest link and any stylesheet: `<script src="/theme-init.js"></script>`; replace `<meta name="theme-color" content="#0f1115" />` with two: `<meta name="theme-color" media="(prefers-color-scheme: dark)" content="#161920" />` and `<meta name="theme-color" media="(prefers-color-scheme: light)" content="#ffffff" />`.
  - modify `desktop/public/sw.js`: `SHELL = ["/", "/manifest.webmanifest", "/theme-init.js"]`.
  - create `desktop/src/styles/muiTheme.ts`, `desktop/src/styles/muiTheme.test.ts`.
  - create `desktop/src/styles/useTheme.tsx` (provider + hook), `desktop/src/styles/useTheme.test.tsx`.
  - create `desktop/src/styles/useReducedMotion.ts`.
  - create `desktop/src/test/theme.ts`; delete `desktop/src/theme.ts`; modify `desktop/src/main.tsx`, `desktop/src/test/render.tsx`, `features/agents/FilterBar.test.tsx`, `features/artifacts/MarkdownViewer.test.tsx` (import `testTheme` from `src/test/theme.ts` instead of `theme`).
  - create `desktop/src/styles/themeInit.test.ts`.
- **API**:
  ```ts
  // muiTheme.ts
  export type TokenReader = (name: string) => string;
  export const cssTokenReader: TokenReader = (name) =>
    getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  export const buildMuiTheme = (read: TokenReader, options?: { readonly reducedMotion?: boolean }): Theme;

  // useTheme.tsx
  export type ThemePreference = "system" | "light" | "dark";
  export type Scheme = "default" | "contrast" | "graphite";
  export const THEME_KEY = "ws.theme"; export const SCHEME_KEY = "ws.scheme";
  export const readThemePreference = (): ThemePreference;   // invalid/missing/throwing storage → "system"
  export const readScheme = (): Scheme;                      // → "default"
  export const resolveTheme = (pref: ThemePreference, systemDark: boolean): "light" | "dark";
  export const applyTheme = (resolved: "light" | "dark", scheme: Scheme): void; // sets html data-theme, data-scheme, style.colorScheme, and the theme-color meta matching the forced theme to --color-surface
  export interface ThemeControls { readonly preference: ThemePreference; readonly scheme: Scheme; readonly resolved: "light" | "dark";
    readonly setPreference: (p: ThemePreference) => void; readonly setScheme: (s: Scheme) => void; }
  export const AppThemeProvider: (props: { readonly children: ReactNode }) => JSX.Element; // wraps MUI ThemeProvider + CssBaseline
  export const useThemeControls = (): ThemeControls;          // throws outside the provider

  // useReducedMotion.ts
  export const useReducedMotion = (): boolean;                 // matchMedia?.(REDUCED_MOTION_QUERY), live; false when matchMedia is missing
  // test/theme.ts
  export const testTheme: Theme; // buildMuiTheme(reader over the :root block of src/styles/tokens.css, read with readFileSync)
  ```
- **buildMuiTheme mapping**: exactly color-and-theming.md § "The MUI theme": `palette.mode` ← `document.documentElement.dataset.theme` when `read` is `cssTokenReader`, else an explicit `options.mode` (add `mode?: "light" | "dark"` to options; default `"dark"`); primary/error/warning/success/info/background/text/divider/action from the tokens listed; `shape.borderRadius: 6`; `zIndex` from `--z-app-bar` (appBar), `--z-drawer` (drawer), `--z-modal` (modal), `--z-toast` (snackbar), `--z-tooltip` (tooltip) parsed with `Number`; `typography.fontFamily` ← `--font-sans`, `fontSize: 13`, `button: { textTransform: "none", fontWeight: 600 }`; `transitions.duration` shortest 100, shorter 150, short 200, standard 300 (all 0 with `reducedMotion`); `components`: `MuiButtonBase.defaultProps.disableRipple` = `reducedMotion`; `MuiButtonBase.styleOverrides.root["&.Mui-focusVisible"]` = `{ outline: "var(--focus-ring-width) solid var(--color-focus-ring)", outlineOffset: "var(--focus-ring-offset)" }`; `MuiButton.styleOverrides.root` `{ minHeight: "var(--control-height-sm)" }` and `sizeMedium` `{ minHeight: "var(--control-height-md)" }`; `MuiDialog.styleOverrides.paper` `{ borderRadius: "var(--radius-xl)", boxShadow: "var(--shadow-3)" }`; `MuiBackdrop` `{ backgroundColor: "var(--color-overlay)" }` (not for `invisible`); `MuiTooltip.defaultProps.enterDelay = 400`, `styleOverrides.tooltip` `{ background: "var(--color-surface-raised)", color: "var(--color-text)", fontSize: "var(--font-size-sm)", borderRadius: "var(--radius-lg)", boxShadow: "var(--shadow-2)", border: "1px solid var(--color-border)" }`; `MuiMenu.styleOverrides.paper` `{ borderRadius: "var(--radius-lg)", boxShadow: "var(--shadow-2)" }`; `MuiAlert.styleOverrides` standard variants: `standardError` `{ background: "var(--color-danger-subtle)", color: "var(--color-text)" }` and the same for warning/info/success. (CSS `var()` strings inside MUI `styleOverrides` are fine: they're emitted as CSS; palette colours must be real values, which is why `read` exists.)
- **Behaviour**: `AppThemeProvider` state starts from `readThemePreference()`/`readScheme()`; `resolved` follows `matchMedia?.("(prefers-color-scheme: dark)")` with a `change` listener only while the preference is `system`; on every change: `applyTheme`, write storage inside `try/catch`, rebuild the MUI theme with `useMemo` keyed on `[resolved, scheme, reducedMotion]` (read tokens **after** `applyTheme` ran: use `useLayoutEffect` to apply, then a state tick to rebuild). With no `matchMedia` (jsdom) `systemDark` is `true` (dark default, matching `:root`).
- **main.tsx**: `<AppThemeProvider>` replaces `<ThemeProvider theme={theme}><CssBaseline/>…`.
- **Acceptance**: shell.html#shell-wide (dark) and the light variant render with the right colours on first paint (no flash: the screenshot task checks a cold load in light); changing `ws.theme` in devtools + reload follows it; the Tauri CSP is unchanged and the script runs (constraints.md › CSP).
- **Tests**:
  - `themeInit.test.ts`: read `public/theme-init.js` with `readFileSync`, run it with `new Function(source)()` after stubbing `window.matchMedia`; cases: no storage + system dark → `data-theme="dark"`, `data-scheme="default"`; `ws.theme=light` → light; `ws.scheme=contrast` → contrast; invalid values → defaults; `localStorage.getItem` throwing → defaults; `documentElement.style.colorScheme` matches.
  - `muiTheme.test.ts`: with a fake reader map: `palette.primary.main` equals the reader's `--color-accent-solid`; `zIndex.snackbar === 1400`; `transitions.duration.short === 200` and `0` with `reducedMotion`; `palette.mode` honours `options.mode`.
  - `useTheme.test.tsx`: render a probe in `AppThemeProvider`; `setPreference("light")` sets `data-theme="light"` and `localStorage["ws.theme"]="light"`; `setScheme("graphite")` sets `data-scheme` and storage; system preference follows a stubbed `matchMedia` `change` event; storage that throws on `setItem` doesn't crash. `beforeEach`: `localStorage.clear()`, remove the html attributes.
- **Verify**:
  ```bash
  cd desktop && npm run typecheck && npx vitest run src/styles src/features/agents/FilterBar.test.tsx src/features/artifacts/MarkdownViewer.test.tsx --maxWorkers=2 --testTimeout=60000 \
    && npx vitest run --maxWorkers=2 --testTimeout=60000 && npm run build && test -f dist/theme-init.js
  ```

## T3. Settings › Appearance and SegmentedControl

- **Depends on**: T2, T4 · **Group**: C · **Size**: normal
- **Read**: color-and-theming.md › Settings › Appearance; components.md › Tabs and SegmentedControl; mockup `shell.html#shell-appearance`.
- **Files**: create `desktop/src/ui/SegmentedControl.tsx`, `.module.css`, `.test.tsx`; create `features/settings/AppearanceGroup.tsx`, `.module.css`, `.test.tsx`; modify `features/settings/settingsSlice.ts` (`SettingsGroup` gains `"appearance"`; initial group unchanged), `features/settings/SettingsList.tsx` (Appearance first), `features/settings/SettingsPane.tsx` (`if (group === "appearance") return <AppearanceGroup />` before the others).
- **API**:
  ```ts
  export interface SegmentedOption<T extends string> { readonly value: T; readonly label: string; readonly icon?: ReactNode; readonly disabledReason?: string }
  export const SegmentedControl: <T extends string>(props: {
    readonly label: string;               // group aria-label
    readonly value: T; readonly options: readonly SegmentedOption<T>[]; readonly onChange: (value: T) => void;
    readonly size?: "sm" | "md";           // 28/32 desktop, 44 touch via tokens
  }) => JSX.Element;
  ```
  MUI `ToggleButtonGroup exclusive` with `aria-label={label}`; ignore `null` from MUI (clicking the selected one keeps it); selected = `--color-accent-subtle` background + `--color-accent` text; heights `--control-height-sm`/`-md`; `--radius-md`. Port `.seg` from kit.css.
- **AppearanceGroup**: heading "Appearance"; row "Theme": `SegmentedControl` System · Light · Dark bound to `useThemeControls()`; row "Scheme": MUI `RadioGroup` (`FormLabel` "Scheme") with Default ("Blue accent."), High contrast ("Stronger text and borders for low vision and bright rooms."), Graphite ("Neutral accent; colour only for status."), each description as a second line in `--color-text-muted`. Applies at once, no Save, no toast.
- **Acceptance**: matches `shell.html#shell-appearance` desktop and phone; Appearance is first in the settings list; the change is visible immediately and persists (`ws.theme`, `ws.scheme`).
- **Tests**: SegmentedControl: `aria-pressed` on the selected button, click calls `onChange`, clicking the selected one doesn't emit `null`, arrow keys move focus. AppearanceGroup (inside `AppThemeProvider`): click "Light" → `data-theme="light"` + storage; choose "High contrast" → `data-scheme="contrast"`; reflects stored values on mount. SettingsList test: Appearance is the first item.
- **Verify**: `cd desktop && npm run typecheck && npx vitest run src/ui src/features/settings --maxWorkers=2 --testTimeout=60000 && npx vitest run --maxWorkers=2 --testTimeout=60000`

## T4. Icons, IconButton and Kbd

- **Depends on**: T1 · **Group**: B · **Size**: normal
- **Read**: iconography.md (all), components.md › IconButton, Small helpers (Kbd), accessibility.md › Names and labels.
- **Files**: create `desktop/src/ui/icons.tsx`, `ui/icons.test.tsx`, `ui/IconButton.tsx`, `ui/IconButton.module.css`, `ui/IconButton.test.tsx`, `ui/Kbd.tsx`, `ui/Kbd.module.css`, `ui/Kbd.test.tsx`, `ui/platform.ts`.
- **icons.tsx**: `export type IconProps = { readonly size?: 16 | 20; readonly title?: string }` and one named component per icon in iconography.md § The set: `ChevronRightIcon, ChevronDownIcon, MoreIcon, CloseIcon, CheckIcon, ArrowLeftIcon, ArrowReturnIcon, PlusIcon, SearchIcon, FilterIcon, RefreshIcon, CopyIcon, ExternalLinkIcon, UploadIcon, AttachIcon, EditIcon, TrashIcon, PlayIcon, PauseIcon, StopIcon, TerminalIcon, ChatIcon, EyeIcon, EyeOffIcon, BoltIcon, SidebarIcon, InfoIcon, SuccessIcon, WarningIcon, ErrorIcon, EnvironmentIcon, EnvironmentOfflineIcon, RepoIcon, ProjectIcon, LocalIcon, GlobalIcon, ImageIcon, DocumentIcon, TextIcon, KeyboardIcon` plus the eight section icons copied from `features/rail/Rail.tsx:8-81` as `AgentsIcon, ReposIcon, ReviewsIcon, LoopsIcon, ArtifactsIcon, WikiIcon, StatsIcon, SettingsIcon` (Rail keeps its own copies until T14). Every icon: `viewBox="0 0 24 24"`, `width`/`height` = size, `fill="none" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round"`, `aria-hidden="true"` unless `title` (then `role="img"` + `aria-label`). Paths from Lucide (ISC) keep the notice comment at the top of the file. Also export `const iconsByName: Readonly<Record<string, (p: IconProps) => JSX.Element>>` for the test.
- **platform.ts**: `export const isMac = (): boolean => /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);` `export const modLabel = (): string => (isMac() ? "⌘" : "Ctrl");`
- **IconButton**:
  ```ts
  export interface IconButtonProps { readonly label: string; readonly icon: ReactNode; readonly onClick?: (e: MouseEvent<HTMLButtonElement>) => void;
    readonly size?: "sm" | "md"; readonly tone?: "default" | "danger"; readonly pressed?: boolean; readonly disabled?: boolean;
    readonly disabledReason?: string; readonly shortcut?: string /* e.g. "Mod+B", shown in the tooltip with Kbd */;
    readonly "aria-expanded"?: boolean; readonly "aria-haspopup"?: "menu" | "dialog"; readonly "aria-controls"?: string; readonly className?: string }
  export const IconButton: ForwardRefExoticComponent<IconButtonProps & RefAttributes<HTMLButtonElement>>;
  ```
  A native `<button type="button">` with `aria-label={label}`, `aria-pressed` only when `pressed !== undefined`, wrapped in MUI `Tooltip title={<>{label}{shortcut && <Kbd keys={shortcut}/>}</>}`; when disabled, the button gets `aria-disabled="true"` (stays focusable so the tooltip and `aria-describedby` work) and ignores clicks; `disabledReason` renders nothing visible itself (the caller shows `DisabledReason`) but is appended to the tooltip. Sizes: `sm` 28px, `md` 32px desktop; under `(max-width: 720px), (pointer: coarse)` both 44px via `min-width/min-height: var(--hit-target-min)` and `--control-height-md`. Hover `--color-surface-hover`, `--radius-md`, `--duration-fast` colour transition, danger tone text `--color-danger`. Port `.icon-btn` from kit.css.
- **Kbd**: `export const Kbd = ({ keys }: { readonly keys: string }): JSX.Element` renders each `+`-separated part in `<kbd>`, `Mod` → `modLabel()`; `--font-mono`, `--radius-sm`, 1px `--color-border-strong`, `--font-size-xs`.
- **Acceptance**: `shell.html#shell-wide` icon buttons (sidebar toggle, more) and `shell.html#shell-shortcuts` Kbd look.
- **Tests**: icons: every exported icon renders an `svg` with `aria-hidden` and the given size; with `title` it has `role="img"` and the name. IconButton: accessible name = label; tooltip shows the label on hover/focus (`findByRole("tooltip")`); `pressed` → `aria-pressed`; disabled → `aria-disabled` and `onClick` not called; Kbd shows `Ctrl` with a non-Mac `navigator.platform` stub and `⌘` with `MacIntel`.
- **Verify**: `cd desktop && npm run typecheck && npx vitest run src/ui --maxWorkers=2 --testTimeout=60000`

## T5. OverflowMenu, MenuButton and PaneHeader

- **Depends on**: T4 · **Group**: C · **Size**: normal
- **Read**: components.md › OverflowMenu and MenuButton, PaneHeader; navigation.md › Where an action goes, Action priority per pane, Focus management; layout.md › Pane anatomy; mockups `shell.html#shell-overflow`, `#shell-open-menu`, `#shell-detail`.
- **Files**: create `ui/OverflowMenu.tsx` (exports `OverflowMenu`, `MenuButton`, type `MenuItemSpec`), `ui/OverflowMenu.module.css`, `ui/OverflowMenu.test.tsx`, `ui/PaneHeader.tsx`, `ui/PaneHeader.module.css`, `ui/PaneHeader.test.tsx`, `ui/paneChrome.ts`.
- **API**:
  ```ts
  export type MenuItemSpec =
    | { readonly divider: true }
    | { readonly label: string; readonly onSelect: () => void; readonly icon?: ReactNode; readonly danger?: boolean;
        readonly disabledReason?: string; readonly checked?: boolean; readonly divider?: false };
  export const OverflowMenu: (p: { readonly items: readonly MenuItemSpec[]; readonly label?: string /* default "More actions" */ }) => JSX.Element | null;
  export const MenuButton: (p: { readonly label: string; readonly items: readonly MenuItemSpec[]; readonly variant?: "text" | "outlined" }) => JSX.Element | null;

  export interface PaneAction { readonly id: string; readonly label: string; readonly onSelect: () => void; readonly icon?: ReactNode;
    readonly danger?: boolean; readonly disabledReason?: string; readonly busy?: boolean; readonly items?: readonly MenuItemSpec[] /* renders a MenuButton */ }
  export const PaneHeader: (p: {
    readonly title: ReactNode; readonly titleId?: string; readonly status?: ReactNode; readonly tags?: ReactNode;
    readonly actions: readonly PaneAction[];       // priority order; [0] is the primary (contained), unless primary={false}
    readonly primary?: boolean;                     // default true
    readonly overflow?: readonly MenuItemSpec[];    // always in ⋯ (rare + destructive, divider before destructive)
    readonly onBack?: () => void;                   // phone only; default dispatches narrowBack()
    readonly titleEditor?: ReactNode;               // replaces the title while renaming (InlineEditor)
  }) => JSX.Element;
  // paneChrome.ts
  export const PaneChromeContext: Context<{ readonly setHeaderMounted: (mounted: boolean) => void }>;
  export const usePaneHeaderMounted = (): void; // PaneHeader calls it; tells the shell a header is mounted
  ```
- **Behaviour**: OverflowMenu = `IconButton` (`MoreIcon`, `aria-haspopup="menu"`, `aria-expanded`) + MUI `Menu`; items 32px desktop / 48px touch; `danger` items `--color-danger` text; disabled items are `disabled` with the reason as a second line (Meta, muted) and stay readable; Esc closes and returns focus to the trigger; an empty list renders nothing (A111). Selecting an item closes the menu first, then calls `onSelect` (so a dialog it opens gets focus, and on close focus returns to the trigger). MenuButton: MUI `Button` with `ChevronDownIcon` end icon, same menu. PaneHeader: sticky (`--z-sticky`), `--topbar-height` min height, `--color-surface` background, bottom 1px `--color-border`; title is an `h1` (Page title role, `tabIndex={-1}`, ellipsis, full title in a Tooltip only when truncated is not required); visible actions: wide (≥1100px) up to 1 primary + 3 secondary, compact up to 1 + 2, phone 1 primary only; the rest of `actions` move into the ⋯ menu **in front of** `overflow`, in reverse priority order as width shrinks, so wide, compact and phone agree (navigation.md rule 4). A `disabledReason` action stays visible and disabled (`aria-describedby` to a `DisabledReason` the caller renders) or, in ⋯, shows its reason line. `busy` → MUI `loading`. Phone: `ArrowLeftIcon` + "Back" button (44×44) first, `onBack ?? (() => dispatch(narrowBack()))`; padding-top `env(safe-area-inset-top)`.
- **Acceptance**: `shell.html#shell-overflow` (actions collapsing into ⋯ at compact/phone), `#shell-open-menu` (Open ▾ menu), `#shell-detail` (phone header: Back, title, primary, ⋯).
- **Tests**: menu opens with Enter, arrow keys move, Esc closes and focus is back on the trigger; disabled item shows its reason text and doesn't call `onSelect`; empty `items` renders no trigger; MenuButton shows `label` + chevron. PaneHeader: with 6 actions at wide (stub `matchMedia` so WIDE matches) shows primary + 3 and puts 2 in ⋯; at phone shows Back + primary only and every other action is in ⋯ (open the menu and assert each label); Back dispatches `narrowBack` (store) or calls `onBack`; primary is the only `contained` button (`MuiButton-contained` class).
- **Verify**: `cd desktop && npm run typecheck && npx vitest run src/ui --maxWorkers=2 --testTimeout=60000`

## T6. Toast system

- **Depends on**: T4 · **Group**: C · **Size**: normal (many small test edits)
- **Read**: feedback.md › Toasts, Toast wording; components.md › Toast; motion.md; mockups `shell.html#shell-toasts`, `#shell-toast-kinds`.
- **Files**: modify `features/ui/uiSlice.ts`, `features/ui/uiSlice.test.ts`, `desktop/src/App.tsx` (only: remove `Snackbar`, `NoticeButton` and their imports, mount `<ToastHost />` as the last child of the root, keep everything else); create `ui/ToastHost.tsx`, `ui/ToastHost.module.css`, `ui/ToastHost.test.tsx`, `ui/undo.ts`, `ui/undo.test.ts`; in the 15 test files listed in constraints.md (`state.ui.notice` reads) replace `store.getState().ui.notice` with `lastNotice(store.getState())` (mechanical; keep every assertion).
- **API (uiSlice.ts)**:
  ```ts
  export type NoticeAction =
    | { readonly label: string; readonly href: string }
    | { readonly label: string; readonly agent: string }
    | { readonly label: string; readonly command: UndoAction };      // e.g. "Resume" after Stop
  export interface Notice { readonly severity: "info" | "success" | "warning" | "error"; readonly message: string;
    readonly detail?: string /* raw backend text, shown in a Details disclosure */; readonly action?: NoticeAction;
    readonly undo?: UndoAction; readonly key?: string }
  export interface Toast extends Notice { readonly id: number; readonly count: number }
  // UiState: `notice` is replaced by `toasts: readonly Toast[]` and `nextToastId: number`
  // reducers: noticeShown(Notice) — same `key`, or same severity+message as a toast in the queue → that toast's count+1 and it is moved to restart its timer (ToastHost keys the timer on id+count); else push.
  //           toastDismissed(id: number); noticeDismissed() — dismisses the oldest visible (kept for compatibility).
  export const lastNotice = (state: { readonly ui: UiState }): Notice | null; // newest toast as a Notice, or null
  // ui/undo.ts
  export type UndoKind = "unhide" | "hide" | "restorePr" | "resumeLoop" | "reopenThread" | "restoreMemory" | "restoreOwner" | "restoreHost" | "resumeAgent";
  export interface UndoAction { readonly kind: UndoKind; readonly target: string; readonly value?: string }
  export type UndoHandler = (undo: UndoAction) => AppThunk<unknown>;
  export const registerUndo = (kind: UndoKind, handler: UndoHandler): void;
  export const undoHandler = (kind: UndoKind): UndoHandler | undefined;
  ```
  (`AppThunk` from `src/thunk.ts` / `src/store.ts`; check the existing type name and use it.)
- **ToastHost**: `<section aria-label="Notifications" className={styles.stack}>` rendered after `<main>` in the DOM; plus two always-mounted `sr-only` live regions (`role="status"` and `role="alert"`) that receive each new toast's message (errors → alert). Visible = the first 3 toasts of the queue on desktop, the first 1 on phone (`useMediaQuery(PHONE_QUERY)`); newest visible closest to the edge. Each toast: severity icon (`InfoIcon/SuccessIcon/WarningIcon/ErrorIcon`, 20px, severity colour), message (Body), "×N" when `count>1`, `detail` in a small "Details" disclosure (a `<details>` is fine until T7 merges; T35 swaps it), the action button (text; `href` → `api.openExternal`; `agent` → `sectionChosen("agents")` + `selected(agent)`; `command` → `dispatch(undoHandler(kind)(undo))`), `Undo` (only if a handler is registered) → dispatch handler then dismiss, and a Close `IconButton` label "Dismiss". Durations: info/success 4000ms, warning 6000ms, any with action or undo 6000ms, error never. Timers pause while the pointer is over the stack, while focus is inside it, and while `document.visibilityState === "hidden"`. Esc with focus in the stack dismisses the newest. Desktop position: fixed, `right: var(--space-4)`, `bottom: calc(var(--space-4) + 24px)`, width `--toast-width`; phone: `left/right: var(--space-3)`, `bottom: calc(var(--bottom-nav-height) + env(safe-area-inset-bottom) + var(--space-2) + var(--composer-height, 0px))` (the only allowed `var()` fallback: the composer sets it only while shown). Look: port `.toast`, `.toast-stack` from kit.css. Motion: opacity + 8px rise, `--duration-moderate` `--ease-enter`; exit `--duration-base` `--ease-exit`. `z-index: var(--z-toast)`.
- **Acceptance**: `shell.html#shell-toasts` (desktop stack of 3, phone 1 above the bottom nav and reply box), `#shell-toast-kinds` (four severities, action, undo, ×2, details); every existing `noticeShown` call keeps working unchanged (19 files dispatch it).
- **Tests** (fake timers per constraints.md): success auto-hides after 4 s, error stays after 60 s; hover pauses (advance 10 s while hovered → still there); `visibilitychange` to hidden pauses; a 4th toast waits and appears when one is dismissed (desktop), phone shows 1 (stub matchMedia); duplicate message → one toast showing "×2"; `key` replaces; Undo calls the registered handler (register a fake in the test) and dismisses; no Undo button when no handler; live region `role="status"` gets a success message and `role="alert"` an error; Dismiss button closes; Esc dismisses the newest; `lastNotice` returns the newest. uiSlice tests: update `notice` expectations to `toasts`/`lastNotice`.
- **Moved/removed**: toasts move from bottom-left to bottom-right (desktop) — add the row.
- **Verify**: `cd desktop && npm run typecheck && npx vitest run src/ui src/features/ui src/App.test.tsx --maxWorkers=2 --testTimeout=60000 && npx vitest run --maxWorkers=2 --testTimeout=60000`

## T7. Disclosure, InlinePanel, InlineEditor and SaveStatus

- **Depends on**: T4 · **Group**: C · **Size**: normal
- **Read**: disclosure.md › The patterns, Rules for every pattern; components.md › Disclosure, InlinePanel and InlineEditor, Small helpers (SaveStatus); feedback.md › Success (Autosaved setting); motion.md (disclosure rows); mockups `dialogs.html#dialogs-inline` (or its spec), `shell.html#shell-detail` (Details disclosure).
- **Files**: create `ui/Disclosure.tsx`, `ui/Disclosure.module.css`, `ui/Disclosure.test.tsx`, `ui/InlinePanel.tsx`, `ui/InlineEditor.tsx`, `ui/Inline.module.css`, `ui/Inline.test.tsx`, `ui/SaveStatus.tsx`, `ui/SaveStatus.module.css`, `ui/SaveStatus.test.tsx`, `ui/useStoredBoolean.ts`.
- **API**:
  ```ts
  export const useStoredBoolean = (key: string | null, initial: boolean): readonly [boolean, (v: boolean) => void]; // key null = not persisted; try/catch around storage
  export const Disclosure: (p: { readonly id: string; readonly title: ReactNode; readonly count?: number; readonly meta?: ReactNode;
    readonly defaultOpen?: boolean; readonly remember?: boolean /* stores ws.disclosure.<id> */; readonly level?: "row" | "card" | "group";
    readonly open?: boolean; readonly onOpenChange?: (open: boolean) => void /* controlled mode, e.g. ws.agentDetailsExpanded */;
    readonly children: ReactNode }) => JSX.Element;
  export const InlinePanel: (p: { readonly open: boolean; readonly title: string; readonly submitLabel: string;
    readonly onSubmit: () => Promise<void> | void; readonly onCancel: () => void; readonly busy?: boolean; readonly error?: string | null;
    readonly children: ReactNode }) => JSX.Element | null;
  export const InlineEditor: (p: { readonly value: string; readonly label: string; readonly onSave: (v: string) => Promise<void>;
    readonly onCancel?: () => void; readonly validate?: (v: string) => string | null; readonly multiline?: boolean; readonly autoFocus?: boolean }) => JSX.Element;
  export type SaveState = "idle" | "saving" | "saved" | "error";
  export const SaveStatus: (p: { readonly state: SaveState; readonly onRetry?: () => void }) => JSX.Element | null;
  export const useSaveStatus = (): { readonly state: SaveState; readonly run: (save: () => Promise<void>) => Promise<void>; readonly retry: () => void };
  ```
- **Behaviour**: Disclosure header is one `<button aria-expanded aria-controls={bodyId}>` with `ChevronRightIcon` rotating 90° (`--duration-fast`), title, count (`CountBadge`-like plain number in Meta until T11; T35 swaps), right-aligned meta; min height `--row-height`; body animates `grid-template-rows: 0fr → 1fr` over `--duration-base` and is `hidden`/`inert` when closed (content not in the tab order). Levels: `row` (no border), `card` (Card border, `--radius-lg`), `group` (Group label style, uppercase `--font-size-xs`). InlinePanel: bordered `--color-surface-raised` block, `--radius-lg`, `--space-3` padding, title (Section title), body, error as MUI `Alert severity="error"` above the footer, footer `Cancel` (text) + submit (contained, `loading` while busy); Enter in a single-line field submits; Esc cancels unless busy; while busy Cancel is disabled. InlineEditor: MUI `TextField size="small"` with visible label; Enter saves (Mod+Enter when multiline), Esc reverts and calls `onCancel`, blur saves; `validate` error shows in `helperText` with `aria-invalid`; on a rejected `onSave` it stays in edit mode with the error text in `helperText`; shows `SaveStatus` after success. SaveStatus: `role="status"` for "Saving…" (Meta muted) → "Saved" with `CheckIcon` in `--color-success` for 2000ms → nothing; the error "Couldn't save." in `--color-danger` + `Retry` text button uses `role="alert"` (states.html#states-disabled).
- **Acceptance**: `dialogs.html#dialogs-inline`; the Details disclosure in `shell.html#shell-detail`.
- **Tests**: Disclosure toggles `aria-expanded`, hides the body from `getByRole` when closed, `remember` writes/reads `ws.disclosure.<id>`, controlled mode calls `onOpenChange`; InlinePanel Enter submits, Esc cancels, busy blocks Esc and disables Cancel, error renders as an alert; InlineEditor Enter saves, Esc reverts, validate blocks save and sets `aria-invalid`, rejected save keeps edit mode with the message; SaveStatus sequence with fake timers and Retry calls back.
- **Verify**: `cd desktop && npm run typecheck && npx vitest run src/ui --maxWorkers=2 --testTimeout=60000`

## T8. Drawer, BottomSheet and ConfirmDialog

- **Depends on**: T4 · **Group**: C · **Size**: normal
- **Read**: disclosure.md (all of The patterns, When to confirm, Confirm dialog anatomy, Rules); components.md › Drawer, Dialog and ConfirmDialog; navigation.md › Focus management; mockups `dialogs.html#dialogs-confirm`, `#dialogs-confirm-busy`, `#dialogs-confirm-failed`, `#dialogs-drawer`, `shell.html#shell-more-sheet`.
- **Files**: create `ui/Drawer.tsx` (exports `Drawer`, `BottomSheet`), `ui/Drawer.module.css`, `ui/Drawer.test.tsx`, `ui/ConfirmDialog.tsx`, `ui/ConfirmDialog.module.css`, `ui/ConfirmDialog.test.tsx`.
- **API**:
  ```ts
  export const ConfirmDialog: (p: { readonly open: boolean; readonly title: string; readonly children: ReactNode; readonly confirmLabel: string;
    readonly cancelLabel?: string /* "Cancel" */; readonly onConfirm: () => Promise<void> | void; readonly onClose: () => void;
    readonly tone?: "danger" | "default"; readonly extra?: ReactNode /* checkbox */ }) => JSX.Element;
  export const Drawer: (p: { readonly open: boolean; readonly title: string; readonly onClose: () => void; readonly children: ReactNode;
    readonly footer?: ReactNode; readonly width?: "default" | "wide"; readonly dirty?: boolean; readonly busy?: boolean;
    readonly modal?: boolean /* default true; false for the shortcuts panel */; readonly primary?: ReactNode /* phone header action */ }) => JSX.Element;
  export const BottomSheet: (p: { readonly open: boolean; readonly title: string; readonly onClose: () => void; readonly children: ReactNode }) => JSX.Element;
  ```
- **Behaviour**: ConfirmDialog: MUI `Dialog maxWidth="xs"`, title is the question, body, `extra`, inline error `Alert` above the buttons when `onConfirm` rejects (message = the error's `message`), buttons `Cancel` (text, left, `autoFocus`) and confirm (contained, `color="error"` for danger, right, `loading` while running); while running: both disabled, Esc and backdrop ignored; on success it calls `onClose`. Phone: stays small; buttons 44px, stacked full width when they don't fit (CSS). Drawer: MUI `Drawer anchor="right"`, `variant="temporary"` when `modal` else `"persistent"`; paper gets `role="dialog"`, `aria-modal` (modal only) and `aria-labelledby` the title id (so `getByRole("dialog", { name })` works as it did for MUI dialogs); width 480px / 640px (wide) — the only allowed px here: no token exists, say so in a comment; top offset `--topbar-height` on wide; header with title (Section title) and Close `IconButton`; scrollable body; sticky footer (`--color-surface`, top border); `--z-drawer`; scrim `--color-overlay` on compact/phone, none on wide (`hideBackdrop` at WIDE). Phone (`PHONE_QUERY`): full screen, header = Close (left) · title · `primary` (right), footer hidden if `primary` given. `dirty`: closing (Close, Esc, scrim) opens a `ConfirmDialog` "Discard changes?" body "Your changes to this form will be lost." with `Keep editing` / `Discard` (tone danger) and only `Discard` calls `onClose`. `busy`: Esc, scrim and Close do nothing. Focus: first field on open (`autoFocus` in content is respected; else the paper), back to the trigger on close (MUI default `disableRestoreFocus=false`). BottomSheet: `Drawer anchor="bottom"`, top corners `--radius-xl`, rows 48px, Esc/backdrop close, padding-bottom `env(safe-area-inset-bottom)`, `--z-drawer`.
- **Acceptance**: `dialogs.html#dialogs-confirm`, `-busy`, `-failed`, `#dialogs-drawer`; `shell.html#shell-more-sheet` sheet look.
- **Tests**: ConfirmDialog: initial focus on Cancel; confirm shows loading and disables both; Esc ignored while running; rejection shows the alert and re-enables; success calls `onClose`; `tone="danger"` gives the error colour class. Drawer: `getByRole("dialog", { name: title })`; Close calls `onClose`; dirty close asks "Discard changes?" and `Keep editing` keeps it open; busy ignores Esc; phone stub renders the primary in the header. BottomSheet: Esc closes.
- **Verify**: `cd desktop && npm run typecheck && npx vitest run src/ui --maxWorkers=2 --testTimeout=60000`

## T9. SplitPane

- **Depends on**: T1 · **Group**: B · **Size**: normal
- **Read**: layout.md › Resizable panels (all), components.md › SplitPane, accessibility.md › Keyboard; mockup `shell.html#shell-splitters`.
- **Files**: create `ui/SplitPane.tsx`, `ui/SplitPane.module.css`, `ui/SplitPane.test.tsx`, `ui/useStoredNumber.ts`, `ui/useStoredNumber.test.ts`.
- **API**:
  ```ts
  export const useStoredNumber = (key: string, fallback: number, valid: (n: number) => boolean): readonly [number, (n: number) => void]; // reads once; writes in try/catch
  export type SizeSpec = number | `${number}%`;
  export const SplitPane: (p: { readonly id: string /* ws.layout.<id> */; readonly orientation: "vertical" | "horizontal";
    readonly defaultSize: SizeSpec; readonly min: SizeSpec; readonly max: SizeSpec; readonly label: string;
    readonly primary: ReactNode; readonly secondary: ReactNode; readonly primaryId?: string;
    readonly primarySide?: "start" | "end" /* end: primary is right/bottom; arrows invert so ArrowLeft grows it */;
    readonly collapsible?: boolean; readonly collapsed?: boolean; readonly onCollapsedChange?: (c: boolean) => void;
    readonly secondaryMin?: number /* px the other pane keeps, e.g. 360 for the detail pane */; readonly disabled?: boolean /* phone: render panes stacked, no separator */ }) => JSX.Element;
  ```
- **Behaviour**: exactly layout.md › Behaviour: focusable `<div role="separator" tabIndex={0}>` with `aria-orientation` (vertical split → `"vertical"`), `aria-valuenow` (px), `aria-valuemin`, `aria-valuemax`, `aria-label`, `aria-controls={primaryId}`; arrows 16px, Shift+arrow 64px, Home=min, End=max, Enter collapses/restores (only if `collapsible`), double-click resets to default; pointer drag with `setPointerCapture`, live, no transition while dragging; clamp to min/max and to `container - secondaryMin` (re-clamp on window `resize`); percentages resolve against the container's measured size (`ResizeObserver` when present, else on mount and window `resize`); while it measures 0 (jsdom, first frame) a percent `defaultSize` is applied as a CSS percentage (`flex-basis: 40%`) and `aria-valuenow` is omitted, percent bounds are ignored (min 0, max ∞), and px sizes work as usual so keyboard tests use px; persist on pointer-up and 300ms after the last key; invalid stored values → default. Look: 1px `--color-border` line centred in `--splitter-size` hit area (24px under `(pointer: coarse)`), hover/focus 2px `--color-accent` line, `cursor: col-resize/row-resize`, focus ring; `z-index: var(--z-splitter)`. `disabled` renders `primary` then `secondary` with no separator. Port `.split`, `.splitter`, `.splitter-v`, `.splitter--h` from kit.css.
- **Acceptance**: `shell.html#shell-splitters`; keyboard operation per the APG window splitter pattern.
- **Tests**: role and aria values; ArrowRight +16, Shift+ArrowRight +64, Home → min, End → max, clamp at bounds; Enter collapses (primary hidden, `aria-valuenow` = 0) and restores the previous size; double-click resets; value persists to `ws.layout.<id>` after keys (fake timers 300ms) and is read back on remount; garbage in storage → default; a pointer drag (`pointerdown` at x=300, `pointermove` x=340, `pointerup`) → +40 (call the handler path that uses `clientX` deltas, not layout); `disabled` renders no separator; `primarySide="end"`: ArrowLeft grows the primary.
- **Verify**: `cd desktop && npm run typecheck && npx vitest run src/ui --maxWorkers=2 --testTimeout=60000`

## T10. EmptyState, ErrorState, Banner, Spinner, ListSkeleton and DisabledReason

- **Depends on**: T7 · **Group**: D · **Size**: normal (six tiny components)
- **Read**: feedback.md › Loading, Errors, Empty states, Disabled states; components.md › EmptyState, Spinner and Skeleton, ErrorState and Banner, Small helpers; mockups `states.html#states-empty`, `#states-loading`, `#states-errors`, `#states-disabled`, `shell.html#shell-banners`.
- **Files**: create `ui/EmptyState.tsx`, `ui/ErrorState.tsx`, `ui/Banner.tsx`, `ui/Spinner.tsx`, `ui/ListSkeleton.tsx`, `ui/DisabledReason.tsx`, `ui/states.module.css` (all six), `ui/states.test.tsx`.
- **API**:
  ```ts
  export const EmptyState: (p: { readonly title: string; readonly children?: ReactNode; readonly action?: ReactNode; readonly secondary?: ReactNode; readonly icon?: ReactNode }) => JSX.Element;
  export const ErrorState: (p: { readonly title: string; readonly children?: ReactNode /* one plain sentence */; readonly detail?: string; readonly onRetry?: () => void; readonly retrying?: boolean }) => JSX.Element;
  export const Banner: (p: { readonly severity: "info" | "success" | "warning" | "error"; readonly children: ReactNode; readonly action?: ReactNode;
    readonly dismissible?: boolean /* info only; remembered per message in sessionStorage "ws.banner.dismissed" */ }) => JSX.Element | null;
  export const Spinner: (p: { readonly label: string; readonly size?: 16 | 24; readonly delay?: number /* 400 */ }) => JSX.Element | null;
  export const ListSkeleton: (p: { readonly rows?: number /* 3–8, default 6 */; readonly lines?: 1 | 2; readonly label?: string /* "Loading" */ }) => JSX.Element;
  export const DisabledReason: (p: { readonly id: string; readonly children: ReactNode }) => JSX.Element;
  ```
- **Behaviour**: EmptyState: centred, `--space-10` top padding, max-width 360px (no token: comment), Section-title heading (`h2`), one sentence (muted), one action, optional secondary. ErrorState: `role="alert"`, `ErrorIcon` 20px `--color-danger`, title, a `Disclosure` "Details" with `detail` in mono, `Retry` button (`loading` while `retrying`). Banner: full-width, `--color-<sev>-subtle` background, severity icon, `--color-text` Body, radius 0, optional action; dismissible only for info. Spinner: MUI `CircularProgress size={16|24}` with `aria-label={label}` and `role="progressbar"`, renders `null` until `delay` ms, then stays at least 500ms after it would unmount (keep it mounted via an internal timer when the parent stops rendering it: implement as a hook `useDelayedFlag(loading, delay, minShow)` exported too and used by callers). ListSkeleton: MUI `Skeleton animation={false}` rows at `--row-height`, `--color-surface-hover`, wrapped in `role="status"` with `aria-label`. DisabledReason: `InfoIcon` + Meta muted text, `id` for `aria-describedby`.
- **Acceptance**: the four `states.html` screens above and `shell.html#shell-banners`.
- **Tests**: EmptyState renders heading and action; ErrorState role alert, Retry calls back, Details hides the raw text until opened; Banner severity class and dismiss persists for the session; Spinner hidden before 400ms and shown after (fake timers), accessible name; ListSkeleton row count; DisabledReason id.
- **Verify**: `cd desktop && npm run typecheck && npx vitest run src/ui --maxWorkers=2 --testTimeout=60000`

## T11. Tag, ChipButton, CountBadge, StatusDot, SearchField, Card and DataTable

- **Depends on**: T4 · **Group**: C · **Size**: normal (seven tiny components)
- **Read**: components.md › Tag, ChipButton and CountBadge; StatusDot; FormField and SearchField; Card; DataTable; typography-spacing.md › Lists and tables; color-and-theming.md › Colour rules 5; mockup `shell.html#shell-wide` (rows, tags, badges) and kit.css `.tag`, `.chip`, `.count`, `.dot`, `.search`, `.card`, `.table`.
- **Files**: create `ui/Tag.tsx`, `ui/ChipButton.tsx`, `ui/CountBadge.tsx`, `ui/StatusDot.tsx`, `ui/SearchField.tsx`, `ui/Card.tsx`, `ui/DataTable.tsx`, `ui/chips.module.css` (Tag, ChipButton, CountBadge, StatusDot), `ui/blocks.module.css` (SearchField, Card, DataTable), `ui/chips.test.tsx`, `ui/blocks.test.tsx`.
- **API**:
  ```ts
  export type Tone = "neutral" | "accent" | "success" | "warning" | "danger" | "info";
  export const Tag: (p: { readonly tone?: Tone; readonly icon?: ReactNode; readonly children: ReactNode }) => JSX.Element;
  export const ChipButton: (p: { readonly children: ReactNode; readonly onClick: () => void; readonly pressed?: boolean; readonly icon?: ReactNode;
    readonly onRemove?: () => void; readonly removeLabel?: string /* "Remove {children}" */; readonly disabled?: boolean }) => JSX.Element;
  export const CountBadge: (p: { readonly count: number; readonly label: string; readonly tone?: "attention" | "neutral" | "accent" }) => JSX.Element | null; // null at 0
  export type DotStatus = "working" | "needs-input" | "idle" | "done" | "starting" | "stopped" | "running" | "pending" | "unknown" | "online" | "offline" | "stale";
  export const StatusDot: (p: { readonly status: DotStatus; readonly label: string; readonly showLabel?: boolean }) => JSX.Element;
  export const SearchField: (p: { readonly label: string; readonly value: string; readonly onChange: (v: string) => void; readonly resultCount?: number;
    readonly resultNoun?: [string, string] /* ["agent","agents"] */; readonly slashFocus?: boolean; readonly debounceMs?: number /* 150 */ }) => JSX.Element;
  export const Card: (p: { readonly title?: ReactNode; readonly actions?: ReactNode; readonly children: ReactNode; readonly as?: "section" | "div" }) => JSX.Element;
  export const DataTable: <T>(p: { readonly label: string; readonly columns: readonly { readonly key: string; readonly header: string; readonly render: (row: T) => ReactNode; readonly numeric?: boolean }[];
    readonly rows: readonly T[]; readonly rowKey: (row: T) => string; readonly empty?: ReactNode }) => JSX.Element;
  ```
- **Behaviour**: Tag 20px, `--radius-sm`, `--font-size-sm`, `--space-1-5` padding, tone text on tone `-subtle` background (neutral: `--color-text-muted` on `--color-surface-hover`). ChipButton 24px desktop with a `--hit-target-min` hit area on touch (`::after` inset trick), `--color-border-strong` outline; `pressed` → `aria-pressed`, `CheckIcon`, `--color-accent-subtle` + `--color-accent`; `onRemove` → an inner `IconButton` (CloseIcon, label `removeLabel`). CountBadge 16px pill, `--font-size-2xs` 700, `aria-label={label}` (visible number `aria-hidden`). StatusDot 8px, `--status-*` colour (online → `--status-done`, offline → hollow ring `--status-stopped`, stale → dashed ring `--status-idle`); `working` and `starting` pulse (opacity 1→0.4, 1.4s; none under reduced motion); `role="img"` + `aria-label` when `showLabel` is false, else dot `aria-hidden` + visible label text. SearchField: MUI `TextField type="search" size="small"` with visible label, `SearchIcon` start adornment, a clear `IconButton` ("Clear search") when non-empty, Esc clears when non-empty, `/` focuses it when `slashFocus` (ignored in inputs/xterm/when Ctrl/Alt/Meta held), debounced `onChange`, and a `sr-only role="status"` with "{n} {noun}" when `resultCount` is set (use `Intl.PluralRules`). Card: `--color-surface`, 1px `--color-border`, `--radius-lg`, `--space-3` padding, Section-title heading (`h2`), actions right. DataTable: native `<table>` with `<caption class="sr-only">{label}</caption>`, Group-label headers, `--space-1-5`×`--space-2` padding, row hover, numeric columns right-aligned with tabular numbers; at `(max-width: 720px)` rows stack (each cell shows its header via `data-label` + `::before`); `empty` replaces the body.
- **Acceptance**: tags/chips/badges/dots as in `shell.html#shell-wide` and `#shell-detail`; tables as kit `.table`.
- **Tests**: ChipButton `aria-pressed` and remove button name; CountBadge hidden at 0 and named; StatusDot `role="img"` name vs visible label, `data-status` attribute; SearchField Esc clears, `/` focuses (and not while typing in another input), debounce (fake timers), status text "3 agents"/"1 agent"; DataTable headers, rows, `empty`; Card heading level.
- **Verify**: `cd desktop && npm run typecheck && npx vitest run src/ui --maxWorkers=2 --testTimeout=60000`

## T12. List, ListRow and Tree

- **Depends on**: T4 · **Group**: C · **Size**: normal
- **Read**: components.md › List and Tree; navigation.md › Keyboard shortcuts (↑↓ Home End ← → Enter), Focus management rules 1 and 4; accessibility.md › Keyboard; mockup `shell.html#shell-wide` (list column).
- **Files**: create `ui/List.tsx` (exports `List`, `ListRow`, `ListGroup`), `ui/Tree.tsx`, `ui/useRovingFocus.ts`, `ui/List.module.css`, `ui/List.test.tsx`, `ui/Tree.test.tsx`.
- **API**:
  ```ts
  export const useRovingFocus = (keys: readonly string[], activeKey: string | null): {
    readonly focusKey: string | null; readonly tabIndexFor: (key: string) => 0 | -1;
    readonly onKeyDown: (e: KeyboardEvent<HTMLElement>, extra?: Partial<Record<"ArrowLeft" | "ArrowRight", () => void>>) => string | null /* key to focus+select */;
    readonly register: (key: string) => (el: HTMLElement | null) => void };
  export const List: <T>(p: { readonly label: string; readonly items: readonly T[]; readonly getKey: (item: T) => string;
    readonly selectedKey: string | null; readonly onSelect: (key: string) => void; readonly renderItem: (item: T, state: { readonly selected: boolean }) => ReactNode;
    readonly groups?: readonly { readonly id: string; readonly label: ReactNode; readonly keys: readonly string[] }[]; readonly empty?: ReactNode }) => JSX.Element;
  export const ListRow: (p: { readonly leading?: ReactNode; readonly primary: ReactNode; readonly secondary?: ReactNode; readonly meta?: ReactNode; readonly trailing?: ReactNode; readonly muted?: boolean }) => JSX.Element;
  export interface TreeNode<T> { readonly key: string; readonly item: T; readonly children: readonly TreeNode<T>[] }
  export const Tree: <T>(p: { readonly label: string; readonly nodes: readonly TreeNode<T>[]; readonly expandedKeys: ReadonlySet<string>;
    readonly onToggle: (key: string, expanded: boolean) => void; readonly selectedKey: string | null; readonly onSelect: (key: string) => void;
    readonly renderItem: (item: T, state: { readonly selected: boolean; readonly level: number }) => ReactNode }) => JSX.Element;
  ```
- **Behaviour**: List = `role="listbox"` `aria-label`, options `role="option"` with `aria-selected`, roving `tabIndex` (one tab stop; the selected row, else the first); ↑/↓ move and **select** (selection follows focus), Home/End, Enter/Space select; groups render a Group-label heading (`role="presentation"` wrapper + `aria-labelledby` on a `role="group"`). Tree = `role="tree"`, `treeitem` with `aria-level`, `aria-expanded` (only on parents), `aria-selected`, children in `role="group"`; ← collapses or moves to the parent, → expands or moves to the first child; parents show `ChevronRightIcon` rotated when open (import it from `ui/icons.tsx`). Rows: `--row-height`, selected `--color-surface-selected` + an inset 2px accent bar, hover `--color-surface-hover`, focus ring inset (`outline-offset: calc(-1 * var(--focus-ring-width))`); `ListRow` grid: leading · primary/secondary (ellipsis) · meta/trailing. Never `aria-current` on rows.
- **Acceptance**: rows match `shell.html#shell-wide` list column; keyboard per APG listbox/tree.
- **Tests**: one tab stop; ↓ selects next and moves focus; Home/End; Enter selects; Tree → expands (calls `onToggle(key, true)`), ← on a child moves focus to the parent, `aria-level` values, `aria-expanded` only on parents; `aria-selected` on the selected option; no `aria-current` anywhere.
- **Verify**: `cd desktop && npm run typecheck && npx vitest run src/ui --maxWorkers=2 --testTimeout=60000`

## T13. App shell layout and web shell

- **Depends on**: T5, T6, T8, T9, T10, T11 · **Group**: E · **Size**: normal
- **Read**: layout.md (all), navigation.md › Sections, Focus management (page load, skip link), accessibility.md › Focus, feedback.md › Errors (Connection (web)); mockups `shell.html#shell-wide`, `#shell-detail`, `#shell-splitters`, `#shell-banners`, `#shell-login`, `states.html#states-web-loading`; audit A1–A9, A44, A93.
- **Files**: modify `desktop/src/App.tsx`, `desktop/src/App.module.css`, `desktop/src/App.test.tsx`; create `features/agents/AgentsMain.tsx` (move `Main` and `OrphanShell` there **unchanged**, exported as `AgentsMain`; `agentsView.pane = AgentsMain`); create `desktop/src/ShellBackBar.tsx` (the fallback back bar, removed in T35); modify `desktop/src/web/WebRoot.tsx` + `.module.css` + test and `desktop/src/web/LoginPage.tsx` + `.module.css` + test (the web shell).
- **Behaviour**:
  - Root: `height: 100vh; height: 100dvh;` (fallback first), grid: top bar (`--topbar-height`, `--z-app-bar`, padding-top `env(safe-area-inset-top)`), body (rail `--rail-width` · list column · detail), status bar (24px; there is no token: comment). Top bar: `SidebarToggle`, brand, attention `CountBadge` (label "{n} need input"; visible text "{n} need input" — rename from "waiting for you", A101), spacer, `view.actions`. Delete the second "waiting" badge in the back bar (the bottom nav carries it from T14).
  - List column ↔ detail: `SplitPane id={"listWidth." + section} orientation="vertical" defaultSize={wide ? 300 : 260} min={220} max="50%" secondaryMin={360} label="Resize list" collapsible collapsed={sidebarCollapsed} onCollapsedChange={…dispatch(sidebarToggled())}`; `disabled` on phone (`PHONE_QUERY`), where `data-narrow-pane` still switches list/detail as today. The `max` is `min(520px, 50%)`: pass `max={520}` and rely on `secondaryMin` for narrow windows. Keep `ws.sidebarCollapsed` behaviour (Mod+B) unchanged.
  - Warnings: `Warnings` renders a `Banner severity="warning"` (one per warning, not joined with " · ") under the top bar (wide/compact) or under the pane header (phone: render it inside `<main>` above `view.pane`).
  - Skip link: first focusable element, `<a href="#main" className={styles.skip}>Skip to content</a>`, visible on focus; `<main id="main" tabIndex={-1}>`.
  - Phone back: `PaneChromeContext.Provider` (T5) tracks whether a `PaneHeader` is mounted; `ShellBackBar` (ArrowLeftIcon + "Back", 44×44, `narrowBack`) renders only on phone in detail when no `PaneHeader` is mounted.
  - Breakpoints: only 720 / 1100 / coarse (layout.md); remove 899px/480px rules from App.module.css; tokens only (replace hex and aliases).
  - Web shell (`shell.html#shell-login`, `states.html#states-web-loading`): WebRoot's start-up spinner → `Spinner size={24} label="Loading Workspaces" delay={0}` centred (was 40px); a lost connection → `Banner severity="warning"` under the top bar "Disconnected. Reconnecting in {n} s…" with `Reconnect now` if WebRoot/transport exposes reconnect state (if it doesn't, keep today's behaviour and list it under `## Unfinished`); LoginPage: tokens, visible labels, errors inline under the form, "Your session ended. Log in again." when the session expired (A44), 44px controls on phone.
- **Acceptance**: `shell.html#shell-wide` (1440×900), `#shell-detail` (phone detail), `#shell-splitters` (list splitter), `#shell-banners` (warnings); nothing sideways at 390px; every section still shows its actions, list and pane.
- **Tests (App.test.tsx, WebRoot/LoginPage tests)**: web start-up spinner name "Loading Workspaces"; login error inline; renders top bar, rail, list, main; the list splitter exists with `aria-label="Resize list"` and is keyboard-resizable, persisting `ws.layout.listWidth.agents`; switching section uses `ws.layout.listWidth.<section>`; attention badge text "N need input" (update the old "waiting for you" expectations); warnings render as separate alerts; skip link is the first tab stop and focuses `main`; phone stub: no separator, back bar present in detail when the pane has no PaneHeader. Keep every existing App test (update text only).
- **Moved/removed**: back-bar "N waiting" badge (moves to bottom nav, T14); warnings join → separate banners.
- **Verify**: `cd desktop && npm run typecheck && npx vitest run src/App.test.tsx src/ui --maxWorkers=2 --testTimeout=60000 && npx vitest run --maxWorkers=2 --testTimeout=60000`

## T14. Rail, phone bottom navigation, More sheet and shortcuts

- **Depends on**: T12, T13 · **Group**: F · **Size**: normal
- **Read**: navigation.md › Sections, Keyboard shortcuts (all rules), layout.md › Phone; README.md › Decisions 1–2; iconography.md › Rules 4; mockups `shell.html#shell-wide` (rail), `#shell-more-sheet`, `#shell-shortcuts`.
- **Files**: modify `features/rail/Rail.tsx`, `Rail.module.css`, `Rail.test.tsx`; create `features/rail/BottomNav.tsx`, `BottomNav.module.css`, `BottomNav.test.tsx`; create `ui/shortcuts.ts`, `ui/ShortcutsPanel.tsx`, `ui/shortcuts.test.tsx`; modify `features/ui/SidebarToggle.tsx` (+ `.module.css`, `.test.tsx`); modify `features/stats/StatsBar.tsx` only to export `useStatusValues(): readonly { readonly label: string; readonly value: string }[]` (the same values it renders) so the More sheet shows them; modify `App.tsx` only to mount `<BottomNav />` and `<ShortcutsPanel />`.
- **shortcuts.ts**:
  ```ts
  export interface ShortcutRow { readonly keys: string /* "Mod+1" … "?" */; readonly action: string; readonly where: string; readonly group: "Navigation" | "Lists" | "Findings" | "Reply box" | "Dialogs" | "Splitters" }
  export const shortcutTable: readonly ShortcutRow[];   // every row of navigation.md › Keyboard shortcuts, same words
  export const isTypingTarget = (t: EventTarget | null): boolean; // input, textarea, select, [contenteditable], .xterm, [role="menu"]
  export const matchesMod = (e: Pick<KeyboardEvent, "metaKey" | "ctrlKey" | "altKey" | "shiftKey">): boolean; // ⌘ on Mac, Ctrl elsewhere, no Alt/Shift
  export const useShortcut = (key: string, handler: (e: KeyboardEvent) => void, options?: { readonly mod?: boolean; readonly allowInTerminal?: boolean; readonly enabled?: boolean }) => void;
  export const shortcutsPanelOpened: …; // a tiny local store or uiSlice-free event: export `useShortcutsPanel(): { open, setOpen }` via React context provided by ShortcutsPanel's host
  ```
  Single-key shortcuts are ignored in typing targets and with Ctrl/Alt/Meta; Mod shortcuts work in inputs but in `.xterm` only when `allowInTerminal` (Mod+1–8, Mod+B).
- **Rail**: icons from `ui/icons.tsx` (delete the local copies), `shortcutSection` uses `matchesMod` (fixes Ctrl on Windows/Linux, audit A10/navigation.md), badges with `CountBadge` (agents: "{n} need input", reviews: "{n} to review"), no `title=`: MUI `Tooltip` with label + `Kbd keys={"Mod+" + n}`; `aria-current="page"` kept; hidden at ≤720px.
- **BottomNav**: at ≤720px only, `<nav aria-label="Sections">` fixed bottom, `--bottom-nav-height` + `env(safe-area-inset-bottom)`, `--z-app-bar`; slots Agents, Reviews, Loops, Wiki, More (icon 20px + 11px label `--font-size-xs` + `CountBadge`); current section `aria-current="page"`; when the current section is Repos/Artifacts/Stats/Settings the More slot is current and shows that section's icon. More opens a `BottomSheet` "More" with the status values (from `useStatusValues`) at the top and rows Repos, Artifacts, Stats, Settings (48px, badges), closing on selection. The detail pane and lists get `padding-bottom: calc(var(--bottom-nav-height) + env(safe-area-inset-bottom))` on phone (App.module.css is T13's; add the rule in `BottomNav.module.css` as a `:global` rule on `[data-has-bottom-nav]` and set that attribute on the app root from BottomNav with an effect).
- **StatsBar** hidden on phone (its values are in the More sheet): CSS in `StatsBar.module.css` is T31's — set `display: none` from `App.module.css`? No: T13 owns it. Do it here in `BottomNav.module.css` with `:global([data-has-bottom-nav]) footer[aria-label="Stats"] { display: none; }`.
- **ShortcutsPanel**: non-modal `Drawer` "Keyboard shortcuts", opened by `?` (single-key rules) and by a context function other components call (Settings › About › "Keyboard shortcuts…" in T34); grouped tables from `shortcutTable` with `Kbd`; a note: "In a browser tab, the browser may keep Ctrl+1–8 for its own tabs; the desktop app and the installed web app get them."
- **SidebarToggle**: `IconButton` with `SidebarIcon`, label "Collapse list"/"Expand list" (`aria-expanded` kept), `shortcut="Mod+B"`; use `matchesMod` and `isTypingTarget`; no `title=`.
- **Acceptance**: `shell.html#shell-wide` rail, `#shell-more-sheet`, `#shell-shortcuts`; Ctrl+1–8 works on Linux; no feature lost on phone (Repos, Artifacts, Stats, Settings and the status values reachable from More).
- **Tests**: Rail: Ctrl+3 chooses Reviews with a Linux platform stub, Meta+3 with a Mac stub, Ctrl+3 on Mac does nothing; tooltip shows the Kbd; badge names. BottomNav (phone stub): five slots, More opens the sheet with the four sections and the status values, choosing Stats closes it and marks More current; badge on Agents. shortcuts: `?` opens the panel, not when typing in an input; `matchesMod` truth table; panel lists every navigation.md row (count equals `shortcutTable.length`). SidebarToggle: Ctrl+B toggles, not inside `.xterm`.
- **Moved/removed**: rail → bottom nav on phone; Repos/Artifacts/Stats/Settings → More sheet on phone; status bar values → More sheet on phone.
- **Verify**: `cd desktop && npm run typecheck && npx vitest run src/ui src/features/rail src/features/ui src/features/stats src/App.test.tsx --maxWorkers=2 --testTimeout=60000 && npx vitest run --maxWorkers=2 --testTimeout=60000`

---

**Every screen task (T15–T34) also:** converts its files' CSS to tokens
(top rule 3) and checks with
`grep -nE '#[0-9a-fA-F]{3,8}\b|rgba?\(|z-index: *[0-9]|[0-9]+ms|var\(--(bg|panel|panel-raised|border|text|text-muted|accent|selected|danger)\)' <your .module.css files>`
(must print nothing); replaces `title=` with `IconButton`/`Tooltip`/visible
text; gives every list/pane its empty, loading (first load and refresh) and
error state (feedback.md); shows disabled-with-reason (`DisabledReason`,
`aria-describedby`); turns success toasts into the feedback.md wording;
uses `PaneHeader` with the navigation.md action priority for its pane;
switches its `StatusDot` import to `ui/StatusDot`; and adds rows to
moved-removed.md. Verify for every screen task:
`cd desktop && npm run typecheck && npx vitest run <your folders> --maxWorkers=2 --testTimeout=60000 && npx vitest run --maxWorkers=2 --testTimeout=60000`.

## T15. Agents list

- **Depends on**: T14 · **Group**: G · **Size**: normal
- **Mockups**: `agents.html#agents-list`, `#agents-list-loading`, `#agents-empty`, `#agents-error`, `#agents-orphan-shell`, `#agents-toasts` (spec: tasks-mockups.md T1); `states.html#states-nothing-selected` (Select an agent). Audit: A6, A14, A18, A19, A45, A47, A65, A70, A91, A99–A102.
- **Files (owned)**: `features/agents/Sidebar.tsx` + `.module.css` + test, `FilterBar.tsx` + css + test, `EnvFilter.tsx` + css + test, `EntryRow.tsx` + test, `EnvBadge.tsx` + css, `ScopeBadges.tsx` + css + test, `StepProgress.tsx` + css, `AgentsActions.tsx` + test, `AgentsMain.tsx`, `status.ts` + test, `tree.ts` (only if the Tree needs a shape change).
- **Do**: Sidebar → `SearchField` (label "Search agents", `slashFocus`, result count) + Status as MUI `TextField select` (no native select) + "Show hidden (n)" as a `ChipButton pressed` + EnvFilter as `ChipButton pressed` chips with `StatusDot` online/offline/stale **and words** (replaces ●○◌, A70) + groups "Needs input" / "All agents" (rename from "All workspaces") as `Tree` with `ListRow` (StatusDot, name, status word + step line, env `Tag`, offline/stale `Tag`s, "Started by {parent}" with `ArrowReturnIcon` (not ↳ alone), `StepProgress`, age); hidden rows `muted` + "hidden" `Tag` (no opacity, A57). First load → `ListSkeleton rows={6} lines={2}`; empty → `EmptyState` "No agents yet" / "Start an agent or a shell in a new workspace." / `New agent…`; filtered → "No agents match" + the filters in words + `Clear filters`; all hidden → "Every agent is hidden" + `Show hidden`. AgentsActions: "Restore stopped agents" (rename; toast names the machine), `New shell…` (outlined), `New agent…` (contained); **remove the "Refreshing" spinner** (A45; moved-removed row: freshness is the list itself, polling every 4 s). status.ts: "Waiting" → "Idle" (A101). AgentsMain: "Select an agent" `EmptyState` with `New agent…`; error → `ErrorState` "Couldn't load agents" with `detail` and Retry (`fetchEntries`); `ws_missing` → keep today's text word for word ("Install ws (make build in this repo) and put it on your PATH.") as the ErrorState body, the raw `error.message` in `detail` (states.html#states-errors); OrphanShell header → `PaneHeader` with overflow `Close` (when exited) and "Shell exited; workspace removed" status text.
- **Tests**: update Sidebar/FilterBar/EnvFilter/EntryRow/ScopeBadges/AgentsActions/status tests for the new roles and words ("All agents", "No agents yet", "Idle", "Restore stopped agents"); add: tree keyboard (↓ selects next agent), env chip `aria-pressed`, offline chip has the word "offline", skeleton on first load, the three empty states, ErrorState Retry dispatches `fetchEntries`, no "Refreshing" progressbar.

## T16. Agent detail pane

- **Depends on**: T14 · **Group**: G · **Size**: large — **split point**: Part A (header, actions, rename, remove) may PASS alone with Part B under `## Unfinished`.
- **Mockups**: `agents.html#agents-detail`, `#agents-detail-offline`, `#agents-rename`, `#agents-remove`, `#agents-remove-failed`, `#agents-toasts`; `shell.html#shell-detail`, `#shell-open-menu`, `#shell-overflow`. Audit: A20, A21c, A21d, A25, A29, A48, A81, A86, A100, A102, A111.
- **Files (owned)**: `features/agents/EntryPane.tsx` + `.module.css` + test, `ChildrenCard.tsx` + css + test, `RunCard.tsx` + css, `RootProgress.tsx` + css + test, `RemoveDialog.tsx` + css, `detailsPreference.ts` + test, create `features/agents/undo.ts`.
- **Part A**: `PaneHeader` with title (agent name), StatusDot + status word, tags (env, repos, "{n} children", "Started before the daemon" (rename from "old environment"; its explanation moves from `title=` to the Details facts), project tag); actions in priority `Attach`/`Resume` (primary), `Open ▾` (`MenuButton` "Open": Open in editor, Open folder, Open terminal; replaces the hand SVG and "Open..."), `Stop`; overflow `Detach`, `Rename…`, `Hide`/`Unhide`, `Stop runner`, divider, `Remove…` (danger). Offline environment: actions disabled + one `DisabledReason` line from `remote.ts` and reasons on disabled menu items (A48). `Rename…` → `InlineEditor` in `titleEditor` (A21c; validation "Name can't contain spaces" kept from today's rules; Enter saves; error keeps edit mode). `Remove…` → `ConfirmDialog` "Remove agent {name}?" with body (workspace deleted, what stays) and the existing checkbox for children as `extra`; stays open until the result; failure inline (A21d, A22). Toasts: Stop → "Stopped {name}" with `action: { label: "Resume", command: { kind: "resumeAgent", target: key } }`; Hide → "Hid {name}" with `undo: { kind: "unhide", target: key }`; register both handlers in `features/agents/undo.ts` (`setEntryHidden` / resume thunk). View switch (Conversation / Terminal / Shell) → MUI `Tabs` under the header (A15).
- **Part B**: Details → `Disclosure id="agent-details" title="Details"` controlled by `detailsPreference.ts` (`ws.agentDetailsExpanded`), facts as a `<dl>` two columns (one on phone; collapsed by default on phone, never dropped, A86): path with Copy (`IconButton` → "Copied" 1.5 s, A40), session id, started, model, runner, permission mode, tokens line, `ScopeBadges`, links, reviewing PR, loop run "Loop n" + Needs attention/Blocked, hidden. Details ↔ conversation: `SplitPane id="agentDetailsHeight" orientation="horizontal" defaultSize="40%" min={96} max="70%" label="Resize details"`, collapsed when the disclosure is closed. ChildrenCard → `Disclosure level="card"` with `List` rows; RunCard and RootProgress → `Card`.
- **Tests**: header shows only one contained button; Open ▾ items; overflow items in order with the divider; offline: disabled actions have `aria-describedby` to the reason; rename via InlineEditor (Enter saves, error keeps editing); Remove confirm busy/failed/success; Hide toast has Undo and Undo dispatches unhide; Stop toast has Resume; Tabs switch views; details disclosure persists `ws.agentDetailsExpanded`; Copy path shows "Copied". Update the existing EntryPane tests' names ("Open in editor", "Rename…", tabs instead of toggle buttons).

## T17. Conversation view

- **Depends on**: T14 · **Group**: G · **Size**: normal
- **Mockups**: `conversation.html#conversation-view`, `#conversation-states`, `#conversation-needs-input`. Audit: A29, A45, A58, A78, A86, A92, A94.
- **Files (owned)**: `features/conversation/ConversationView.tsx` + `.module.css` + test, `ConversationArtifacts.tsx` + css + test, `rows.ts`, `features/wiki/ConversationWiki.tsx` + css + test, `features/artifacts/ArtifactRef.tsx` + css + test, `features/wiki/WikiRef.tsx` + css + test.
- **Do**: Task, Thinking and tool rows → `Disclosure level="row"` (not remembered); tool output in mono on `--color-surface-sunken`; "Waiting" hint → "Idle"/"Needs input" words; "Jump to latest" uses `behavior: useReducedMotion() ? "auto" : "smooth"`; first load `Spinner label="Loading conversation"`; error `ErrorState` "Couldn't load the conversation" + Retry; empty `EmptyState` "No messages yet"; needs-input `Banner severity="warning"` "{name} needs input" with `Attach`; artifact and wiki chips → `ChipButton` with kind/scope icons + text; "+n more" → a `ChipButton` that expands in place (nothing hidden on phone, A86); accessible names never contain ids (A94); phone query from `breakpoints.ts`.
- **Tests**: disclosures toggle and are keyboard operable; loading/error/empty states; needs-input banner; "+3 more" expands to show all chips; chip names are human ("Open artifact design-review.md").

## T18. Terminal and reply box

- **Depends on**: T14 · **Group**: G · **Size**: normal
- **Mockups**: `conversation.html#terminal-view`, `#terminal-detached`, `#terminal-paste`, `#terminal-text`, `#shell-view`, `#reply-states`. Audit: A21e, A21f, A30, A58, A85, A86.
- **Files (owned)**: `features/terminals/TerminalTools.tsx` + css + test, `TerminalView.tsx` + css, `ReplyBox.tsx` + css + test, `registry.ts` + test, `features/artifacts/AttachButton.tsx` + css + test.
- **Do**: xterm theme from tokens: `registry.ts` reads `--color-terminal-bg/-fg/-cursor/-selection` and `--font-mono` with `cssTokenReader` (T2) when a terminal is created, and re-applies (`terminal.options.theme = …`) when `data-theme`/`data-scheme` change (a `MutationObserver` on `document.documentElement` attributes, disconnected on dispose); delete the hex `theme` constant. TerminalTools: every tool an `IconButton` or labelled button (no `title=`); Paste fallback (A21e) → `InlinePanel` "Paste into the terminal" above the terminal with a multiline field, `Cancel`/`Paste`; Terminal text (A21f) → `Drawer width="wide"` "Terminal text" with selectable mono text and `Copy` ("Copied" 1.5 s). Detached → `EmptyState` "Not attached" + `Attach`; offline → `DisabledReason`. ReplyBox: Send disabled only while empty (placeholder says what to type), `loading` while sending, failure → inline error under the box (not a toast), "Enter to send · Shift+Enter for a new line" hint visible on desktop and "Enter adds a line" on phone; sets `--composer-height` on `document.documentElement` while mounted (removes on unmount) so toasts sit above it (feedback.md). AttachButton: `IconButton` (AttachIcon "Attach a file"), attachment chips with remove `IconButton`s.
- **Tests**: theme re-applied when `data-theme` changes (mock terminal object); paste InlinePanel appears when clipboard read rejects and Paste writes the text; Terminal text drawer Copy shows "Copied"; ReplyBox disabled/loading/error states and `--composer-height` set/unset; tool buttons have names.

## T19. New agent and new shell drawers

- **Depends on**: T14 · **Group**: G · **Size**: normal
- **Mockups**: `create.html#create-agent`, `#create-agent-errors`, `#create-agent-busy`, `#create-agent-failed`, `#create-agent-prefilled`, `#create-agent-offline-env`, `#create-shell`, `#create-shell-failed`, `#create-discard`. Audit: A21a, A21b, A22, A23, A26, A46, A80, A89, A99.
- **Files (owned)**: `features/create/NewAgentDialog.tsx` + test, `NewShellDialog.tsx` + test, `NewDialog.module.css`, `EnvironmentField.tsx` + test, `ScopeField.tsx` + test, `RepoSpecsField.tsx`, `RunnerModelFields.tsx` + css + test.
- **Do**: both dialogs → `Drawer` (default width) keeping their component names and every field; footer `Cancel` + `Start agent` / `Start shell` (renames: "New shell workspace" → "New shell", "Open shell" → "Start shell"); submit enabled; validation on submit focuses the first invalid field; `loading` while starting with `busy` (Esc/scrim ignored); server error → inline `Alert` above the footer, input kept; New shell waits for the result before closing (A21b); `dirty` guard → "Discard changes?"; draft kept when closed by accident (keep values in component state that survives close: lift to a `useRef` in the drawer host or keep the drawer mounted with `keepMounted`); phone full screen with `primary` in the header. Environment select: offline envs are disabled options with a reason line ("offline since …") (A89); ScopeField shows offline envs as unavailable with words. Repo specs: `ChipButton` with `onRemove`. "waiting for you" text in NewAgentDialog → "need input".
- **Tests**: `getByRole("dialog", { name: "New agent" })` still works; busy blocks Escape; error alert keeps values; dirty close asks and Keep editing keeps the drawer; prefilled specs from Repos; offline option disabled with its reason; renamed button texts. Update the existing tests' button names.

## T20. Reviews list, top bar and Watched repos

- **Depends on**: T14 · **Group**: G · **Size**: normal
- **Mockups**: `reviews.html#reviews-list`, `#reviews-watched`, `#reviews-empty`, `#reviews-errors`. Audit: A12, A36, A38, A66, A67, A80, A81, A87.
- **Files (owned)**: `features/reviews/ReviewsList.tsx` + css + test, `ReviewsActions.tsx` + css, `WatchedReposDialog.tsx` + css (+ its test in `dialogs.test.tsx` if that file only covers it; otherwise edit only its cases), `PrDot.tsx` + css, `groups.ts`, `reviewsSlice.ts` + test.
- **Do**: top bar: "Checked {n} min ago" status text (Meta), `Check now` (text, `loading` while checking), `⋯` with `Watched repos…` (navigation.md). List: `SearchField` (replaces `.search`), the three filters as MUI selects with visible labels, groups To review / Reviewing / Reviewed as `List` groups, Dismissed as `Disclosure level="group" remember id="reviews-dismissed"` with count, rows `ListRow` (PrDot → `StatusDot` with the state word, title, `owner/repo#n`, author, age, merge `Tag`); out-of-date and list warnings → `Banner`. Empty: not set up → "Watch a repo to see its pull requests" + `Watched repos…`; filtered → "No pull requests match" + `Clear filters`; list error → `ErrorState` + Retry. Watched repos → `Drawer` (A21l) with switches updating optimistically and `SaveStatus` per row; failure reverts with inline error.
- **Tests**: Check now loading; Watched repos via ⋯ opens the drawer; switch optimistic + revert on failure; Dismissed disclosure persists; empty states; ↑/↓ keyboard still selects the next PR (existing behaviour).

## T21. Pull request pane and review agents

- **Depends on**: T14 · **Group**: G · **Size**: normal
- **Mockups**: `reviews.html#reviews-pr`, `#reviews-pr-reviewing`, `#reviews-out-of-date`, `#reviews-older-menu`, `#reviews-start`, `#reviews-remove-agent`; `states.html#states-nothing-selected` ("Select a pull request"; no action: Reviews has no create action). Audit: A15, A20, A21i, A21m, A25, A49, A66, A81, A103, A105.
- **Files (owned)**: `features/reviews/ReviewsPane.tsx` + css + test, `ReviewCard.tsx` + css, `MergeBadge.tsx` + css, `StartReviewDialog.tsx` + css, `actionsSlice.ts` + test, create `features/reviews/undo.ts`.
- **Do**: `PaneHeader`: primary `Review` / `Review again`, `Ask Claude`, `Open on {forge}` ("Open on GitHub" only for GitHub, "Open on Forgejo" for Forgejo/Gitea; also in `actionsSlice.ts`), overflow `Review with options…`, `Dismiss`/`Restore`, `Open agent`; older reviews → `MenuButton` ("{sha} · {age} · {workspace}"); hand-rolled tabs → MUI `Tabs` Findings / Description / Review agent (A15); MergeBadge reason visible text (A81); GhAlert and out-of-date strip → `Banner` with plain words and the command in a Details disclosure (A106) and `Review again`. `Review` disabled while a review runs, with `DisabledReason` (A49). Start review → `Drawer` (A21i) with every field, `busy`. ReviewCard → `Card` + `Disclosure` body; remove → `ConfirmDialog` "Remove review agent {name}?" (A21m). Dismiss → toast "Dismissed {repo}#{n}" with `undo: { kind: "restorePr", target }` (handler in `features/reviews/undo.ts`).
- **Tests**: header priority (one contained button; overflow items); "Open on Forgejo" for a Forgejo PR; Tabs roles; Start review drawer blocks Esc while starting; remove confirm; Dismiss toast Undo restores; disabled reason while reviewing. Update ReviewsPane/ActionDialogs tests touched by the renames (only the ReviewsPane/actions cases).

## T22. Findings report

- **Depends on**: T14 · **Group**: G · **Size**: large (Report.module.css is 548 lines)
- **Mockups**: `report.html#report-findings`, `#report-finding-open`, `#report-loading`, `#report-error`, `#report-disabled`, `#report-empty`. Audit: A12, A13, A16, A20, A49, A65, A66, A83, A87.
- **Files (owned)**: `features/reviews/ReportView.tsx` + test, `FindingRow.tsx`, `Report.module.css`, `report.ts`, `reportsSlice.ts` + test, `useReports.ts`.
- **Do**: filter chips → `ChipButton pressed` (priorities, profile tiles); `Show superseded` a toggle chip (replaces the one-item "More filters" menu, A111/navigation rule 5); bands Must fix / Should fix / Optional (`Disclosure level="group"`, Optional collapsed); finding rows `Disclosure level="row"` with priority `Tag`, title, file:line, profile, decision `SegmentedControl` Comment / Fix / Skip (A66), decided state; focused row shows `Kbd` hints C F S; "Act again" is a `Button` (not a menu); sticky footer tally "{n} to comment · {m} to fix" with `Comment…` / `Fix…` (open T23's drawers through the existing actions), disabled with `DisabledReason` ("Decide at least one finding first" / "The review is still running", A49). First load `ListSkeleton`; refresh after a decision: 2px indeterminate `LinearProgress` over kept content; error `ErrorState` "Couldn't load the report" + Retry; empty "No findings" and "No findings match the filters" + `Clear filters`. Phone: one column, no 44px indents, rows wrap (A87). Keep every keyboard shortcut (c/f/s, 1–9, Backspace) and register them in the `?` panel table only if missing (they are listed by T14).
- **Tests**: keep all existing ReportView keyboard tests; add: Show superseded toggle `aria-pressed`, segmented decision `aria-pressed`, footer disabled reason, loading/refresh/error/empty states.

## T23. Post a review and Fix drawers

- **Depends on**: T14 · **Group**: G · **Size**: small
- **Mockups**: `report.html#report-post`, `#report-post-busy`, `#report-fix`. Audit: A17, A21j, A21k, A23, A46, A103.
- **Files (owned)**: `features/reviews/CommentDialog.tsx`, `FixDialog.tsx`, `ActionDialogs.module.css`, `ActionDialogs.test.tsx` (only the CommentDialog/FixDialog cases).
- **Do**: both → `Drawer width="wide"` (findings stay visible behind on wide); "Event" → "Verdict" (Comment, Approve, Request changes); Mod+Enter posts/sends (A17) with a `Kbd` hint; `Post review` / `Start fix` `loading` + `busy`; failure inline `Alert`; "Open on GitHub" link text → "Open on {forge}"; every field kept.
- **Tests**: Verdict label; Mod+Enter submits (Ctrl on a Linux stub); busy blocks Escape; failure alert keeps the body text.

## T24. Loops list, detail and form

- **Depends on**: T14 · **Group**: G · **Size**: large
- **Mockups**: `loops.html#loops-list`, `#loops-detail`, `#loops-form`, `#loops-form-errors`, `#loops-allow-script`, `#loops-confirms` (Delete loop), `#loops-empty` (No loops yet), `#loops-states` (list loading, env offline). Audit: A22e, A22f, A25, A45, A55, A70, A88, A105.
- **Files (owned)**: `features/loops/LoopsList.tsx` + css + test, `LoopGroup.tsx` + css, `LoopsActions.tsx`, `LoopsPane.tsx` + css + test, `LoopForm.tsx` + test, `VarsEditor.tsx` + test, `AmountInput.tsx`, `Card.tsx` (replace its body with the `ui/Card` or re-export it), `ConfirmRemoteCodeDialog.tsx` + css + test, `loopsSlice.ts` + test, create `features/loops/undo.ts`.
- **Do**: list grouped by environment (`Disclosure level="group"`, env `StatusDot` with words, offline group with its reason); rows status dot, name, every/next run, paused `Tag`, attention `Tag`. Pane: `PaneHeader` primary `Run now`, `Pause`/`Resume`, `Edit`, overflow divider + `Delete…` → `ConfirmDialog` "Delete loop {name}?" staying open until the result (A22e). Pause → toast "Paused {name}" with `undo: { kind: "resumeLoop" }`. Cards → `ui/Card` with every fact (Every, Next run, Last run, Last check, Runs, Keep, Timeout, Runner, Model, Endpoint, Permission mode, Prompt, Gate script, Repos, Variables / "No variables"). Form (pane view): every field, sticky footer `Cancel`/`Save`, validation on submit + server error `Alert` above the footer, dirty guard on Cancel/section change; VarsEditor remove → `IconButton` "Remove variable {name}". Remote code confirm (A22f, A105): title "Save and allow this script to run on {env}?", button "Save and allow". Empty "No loops yet" + `New loop…`; list `ListSkeleton`; env offline `Banner`.
- **Tests**: renamed confirm texts (update ConfirmRemoteCodeDialog/LoopForm tests); delete confirm busy/failure; pause Undo; header priority; empty and skeleton; VarsEditor remove names.

## T25. Loop history and memory

- **Depends on**: T14 · **Group**: G · **Size**: normal
- **Mockups**: `loops.html#loops-history`, `#loops-memory`, `#loops-confirms` (Clear history, Clear memory), `#loops-empty` (No runs yet, Nothing remembered yet), `#loops-states` (ErrorState). Audit: A22g–A22j, A39, A41, A71.
- **Files (owned)**: `features/loops/HistoryCard.tsx` + css + test, `RunDialog.tsx`, `MemoryCard.tsx` + css + test, `MemoryDialog.tsx`, `history.ts`, `loopDataSlice.ts` + test.
- **Do**: History → `DataTable` (status with words, started, duration, agent link, result) with `Run details` per row opening a `Drawer` (A22g, from RunDialog with every fact); `Clear history…` → `ConfirmDialog` (A22i). Memory → `DataTable` key/value with `InlineEditor` per row (A22h replaces MemoryDialog; keep MemoryDialog's validation), `Add memory…` → an inline new row; delete key → toast with `undo: { kind: "restoreMemory", target: key, value }` (handler: re-set the value); `Clear memory…` → `ConfirmDialog` (A22j). Load errors → `ErrorState` + Retry (was muted text, A41; "Reload" → "Retry"); empty "No runs yet" + `Run now`, "Nothing remembered yet" / "Runs write here." + `Add memory…`.
- **Tests**: run details drawer has every fact; memory inline edit save/Esc/error; delete Undo restores the value; clear confirms; Retry renamed (update MemoryCard test); empty states.

## T26. Repos

- **Depends on**: T14 · **Group**: G · **Size**: normal
- **Mockups**: `repos.html#repos-list`, `#repos-detail`, `#repos-tabs`, `#repos-add`, `#repos-add-error`, `#repos-remove`, `#repos-fetch`, `#repos-empty`. Audit: A15, A21g, A21h, A25, A36, A47, A49, A66, A74, A81, A84.
- **Files (owned)**: `features/repos/ReposList.tsx` + css + test, `SearchBox.tsx` + css (replace with `SearchField`; delete SearchBox when unused), `ReposActions.tsx` + css, `ReposPane.tsx` + css + test, `RefsTable.tsx` + css, `AddRepoDialog.tsx` + test (becomes the InlinePanel; keep the file name or rename to `AddRepoPanel.tsx` and update App.tsx's import — App.tsx edit allowed for that one line), `RemoveRepoDialog.tsx`, `RepoDialogs.module.css`, `reposSlice.ts` + test, `features/reviews/RepoReviewsCard.tsx` + css + test, `features/reviews/RepoSlots.tsx` + css + test.
- **Do**: top bar summary ("{n} repos · {size}"), `Fetch all` (toast with count), `Add repo…` → `InlinePanel` at the top of the list (A21g) with URL field, preview line, determinate `LinearProgress` while cloning, field error and clone failure inline. List: `SearchField`, host/owner groups, rows (name, last fetched, size). Pane: `PaneHeader` primary `New agent…`, `New shell…`, `Fetch` (`loading`), overflow `Copy cache path`, divider, `Remove…` → `ConfirmDialog` "Remove repo {owner/name} from the cache?" (A21h, busy). Facts (url, cache path + Copy, default branch, size, last fetch). Tabs Branches / Tags / Workspaces (MUI Tabs, A15); `RefsTable` → `DataTable` with always-visible row actions (A84); workspace chips `ChipButton`. RepoReviewsCard: auto-review `Switch` with reason when disabled (A49). Empty "No cached repos yet" + `Add repo…`; search no results + Clear. Fetch failure → error toast with `Retry` action.
- **Tests**: add panel Enter submits, invalid URL error, clone progress; remove confirm busy; Fetch loading + toast; Tabs roles; row actions visible without hover; empty states.

## T27. Artifacts list and pane

- **Depends on**: T14 · **Group**: G · **Size**: normal
- **Mockups**: `artifacts.html#artifacts-list`, `#artifacts-upload`, `#artifacts-delete`, `#artifacts-empty-error`. Audit: A21x, A41, A47, A52, A54, A65, A67, A73, A98.
- **Files (owned)**: `features/artifacts/ArtifactsList.tsx` + css + test, `ArtifactsActions.tsx` + css, `ArtifactsPane.tsx` + css + test, `upload.ts` + test, `useArtifactDetail.ts`, `artifactsSlice.ts` + test.
- **Do**: kind filter `ChipButton pressed` with Image/Document/Text icons + words; `SearchField` (replaces the native search); rows kind icon, name, rev, open threads, age; drop zone (dashed `--color-border-strong`, active state `--color-accent-subtle`) and paste hint scoped to the list (A98); upload progress determinate, failure `Alert`. Pane: `PaneHeader` primary `Comment on the whole artifact`, `Copy reference` ("Copied"), overflow divider + `Delete…` → `ConfirmDialog` "Delete artifact {name}?" busy/failed (A21x); revision select as MUI select with label. "Loading..." → `Spinner`/`ListSkeleton`; sticky error → `ErrorState` + Retry ("Reload" → "Retry"); empty "No artifacts yet" + `Upload…`.
- **Tests**: kind chips `aria-pressed`; delete confirm; Copy reference "Copied"; loading/empty/error states (update ArtifactsList "Loading..." test).

## T28. Artifact viewers and comments

- **Depends on**: T14 · **Group**: G · **Size**: large
- **Mockups**: `artifacts.html#artifacts-markdown`, `#artifacts-image`, `#artifacts-text`, `#artifacts-comment-new`, `#artifacts-thread`, `#artifacts-conversations`; `dialogs.html#dialogs-popover`. Audit: A21y, A31, A66, A85, A105.
- **Files (owned)**: `features/artifacts/MarkdownViewer.tsx` + css + test, `ImageViewer.tsx` + css + test, `TextViewer.tsx` + css, `ThreadList.tsx` + css + test, `CommentPopover.tsx` + css + test, `CommentComposer.tsx`, `ConversationsSection.tsx` + css + test, `popoverPosition.ts`, create `features/artifacts/undo.ts`.
- **Do**: content ↔ comment margin `SplitPane id="artifactMarginWidth" orientation="vertical" defaultSize={300} min={240} max="50%" label="Resize comments"` on wide with `primarySide="end"` (the margin is the primary, on the right); compact/phone: the margin stacks below behind a "Comments ({n})" button. Highlighted anchors `--color-highlight`. ImageViewer Fit / 100% → `SegmentedControl` (A66). Threads → `Card` with Resolved in a `Disclosure`; Resolve → toast with `undo: { kind: "reopenThread" }`. New comment (A21y) → MUI `Popover` (`--z-modal`) on desktop, `BottomSheet` on phone; focus moves in and returns to the selection; selection also via `selectionchange` (touch, A85); "Comment on the whole artifact" stays as the alternative. ConversationsSection → `Disclosure`.
- **Tests**: splitter present on wide and persisted; Fit/100% `aria-pressed`; popover focus in/out; bottom sheet on phone stub; resolve Undo reopens; `selectionchange` opens the comment affordance.

## T29. Wiki list, tree, search, graph and check

- **Depends on**: T14 · **Group**: G · **Size**: large
- **Mockups**: `wiki.html#wiki-tree`, `#wiki-search`, `#wiki-graph`, `#wiki-check`, `#wiki-states`. Audit: A43, A66, A67, A73, A76, A90, A91, A97.
- **Files (owned)**: `features/wiki/WikiList.tsx` + css + test, `WorkspacePicker.tsx` + css + test, `WikiTree.tsx` + css + test, `WikiActions.tsx` + css + test, `WikiPane.tsx` + css + test, `WikiSearch.tsx` + css + test, `WikiGraph.tsx` + css + test, `WikiCheck.tsx` + css + test, `wikiSlice.ts` + test.
- **Do**: workspace picker → MUI select with label (no native select); scope chips → `ChipButton` with Repo/Project/Local/Global icons + words, stale/unreachable `Tag`s; tree → `Tree` (ChevronRight carets, keyboard). Top bar: primary `New page`, `Search`, `Sync` (global scope only, `loading`), overflow `Graph`, `Check`. WikiPane phone ModeSwitcher → MUI `Tabs`. Search: `SearchField`, scope chips, results with `<mark>`; search syntax → `Popover` (bottom sheet on phone). Graph: nodes with scope shape + label (not colour only, A91), legend, a "Pages linked from here" text list alternative (A97), page filter as MUI select. Check results as a `DataTable`. States: global unreachable `Banner` + cached tree; write warnings `Banner` (A43); sync toasts (running/failed with Retry); tree `ListSkeleton`; page load `ErrorState`; "No pages in this scope yet" + `New page…`; "Loading..." → Spinner.
- **Tests**: tree keyboard; scope chip `aria-pressed`; Sync only in global; search syntax popover; graph text alternative lists the links; banners; update the existing Loading text tests.

## T30. Wiki page and editor

- **Depends on**: T14 · **Group**: G · **Size**: large
- **Mockups**: `wiki.html#wiki-page`, `#wiki-editor`, `#wiki-new-page`, `#wiki-conflict`, `#wiki-discard`, `#wiki-move`, `#wiki-delete`, `#wiki-project`; `dialogs.html#dialogs-blocking` (conflict). Audit: A21z, A22a–A22d, A26, A27, A39.
- **Files (owned)**: `features/wiki/WikiPageView.tsx` + css + test, `WikiMarkdown.tsx` + css + test, `MermaidDiagram.tsx` + css, `BacklinksPanel.tsx` + css + test, `WikiConversations.tsx` + css + test, `ProjectTag.tsx` + css + test, `WikiEditor.tsx` + css + test, `MovePageDialog.tsx` + test, `DeletePageDialog.tsx` + test, `WikiDialog.module.css`.
- **Do**: page `PaneHeader` primary `Edit`, `Graph`, overflow `Move…`, divider, `Delete…`. Mermaid: `theme: "dark"` when `data-theme="dark"` else `"default"`, re-render on change, transparent background, `alt`/caption from the first line + "Show source" `Disclosure` (A97). ProjectTag → `InlineEditor` (A22c). Move → `InlinePanel` under the header (A22a) with error. Delete → `ConfirmDialog` "Delete page {title}?" with busy (A21z). Editor: wide `SplitPane id="wikiEditorSplit" orientation="vertical" defaultSize="50%" min="30%" max="70%" label="Resize preview"`, phone MUI `Tabs` Edit / Preview; Save `loading` → `SaveStatus` "Saved"; Save disabled with reason for a new page without a name; Mod+Enter saves; conflict `Dialog` (blocking) with `Keep editing`, `Reload`, `Overwrite` (danger) (A27); `window.confirm` → `ConfirmDialog` "Discard changes?" `Keep editing` / `Discard`, also on section/mode change (A22d, A26).
- **Tests**: update WikiEditor tests (no `window.confirm`; ConfirmDialog instead); conflict Keep editing keeps the draft; Mod+Enter saves; move panel error; delete busy; project inline edit; mermaid theme follows `data-theme`.

## T31. Stats and status bar

- **Depends on**: T14 · **Group**: G · **Size**: normal
- **Mockups**: `stats.html#stats-overview`, `#stats-window`, `#stats-loading`, `#stats-error`, `#stats-empty`; status bar in `shell.html#shell-wide`. Audit: A42, A45, A68, A69, A71, A81.
- **Files (owned)**: `features/stats/StatsList.tsx` + css, `StatsPane.tsx` + css + test, `Cards.module.css`, `SystemCard.tsx`, `UsageCard.tsx`, `ModelsCard.tsx`, `TokenKindsCard.tsx`, `LanguagesCard.tsx`, `ProductivityCard.tsx`, `Meter.tsx`, `StatsBar.tsx` + css + test (keep T14's `useStatusValues` export), `statsSlice.ts`, `useStatsPolling.ts`.
- **Do**: windows list → `List`; cards → `Card`; tables → `DataTable` (stacked on phone); meters and the token-kinds bar use only `--color-accent`, `--status-*`, `--color-*` and every value is also text (A81: language %, cost "Estimated at API rates" visible text, not `title=`); "Updated {hh:mm}" Meta; first load skeleton cards; no data → `ErrorState`; poll failing 3 times → `Banner` "Couldn't refresh since {time}. Retrying." + `Retry now` (A42); "No usage yet" empty. StatsBar: "Open Stats" → "Open stats"; "{a} / {t} workspaces" → "{a} / {t} agents"; cost tooltip → visible "(est.)" with the explanation in Stats.
- **Tests**: renamed button; visible cost note; banner after 3 failed polls (fake timers); empty and skeleton; `useStatusValues` returns the values.

## T32. Settings (1): list, pane, Repos, Reviews, Forges, Notifications, Workspaces

- **Depends on**: T14 · **Group**: G · **Size**: large
- **Mockups**: `settings-1.html#settings-repos`, `#settings-reviews`, `#settings-profile-editor`, `#settings-profile-confirm`, `#settings-forges`, `#settings-notifications`, `#settings-workspaces`, `#settings-save-failed`, `#settings-loading`. Audit: A21s, A21t, A21u, A25, A38, A39, A40, A49, A63, A71, A88, A96, A106, A109.
- **Files (owned)**: `features/settings/SettingsList.tsx` + css (→ `List`, keep Appearance first; `aria-current="true"` → `aria-selected`, A19), `SettingsPane.tsx` + css + test, `Row.tsx`, `RepoGroup.tsx` + css + test, `ReviewerProfiles.tsx` + css + test, `ProfileEditor.tsx` + css + test, `RemoveProfileDialog.tsx`, `ForgesGroup.tsx` + css + test, `ConfigSource.tsx`, `settingsSlice.ts` + test, `web/BrowserPushRow.tsx` + test, create `features/settings/undo.ts`.
- **Do**: `Row` uses a real `<label>`/`FormLabel` (A96) and a `SaveStatus` slot; every autosaved control shows `SaveStatus` (A39), failure reverts + "Couldn't save" + Retry. Owners/hosts lists → `ChipButton onRemove` with toast `undo: { kind: "restoreOwner" | "restoreHost" }`. Reviewer profiles → `DataTable` (description visible), `Add profile…`, `Reset to defaults` with reason when disabled; ProfileEditor → pane view (A21t) with MUI Tabs, sticky footer, dirty guard, Mod+Enter; Delete/Reset profile → `ConfirmDialog` (A21u). Forges: hosts `DataTable`; Set token → `InlineEditor` in the row (A21s); Remove token → `ConfirmDialog`; add host `InlinePanel`; errors shown once inline (A38); `gh` help in plain words with the command in Details (A106). Notifications + web push row in plain words. Group loading `Spinner label="Loading settings"`.
- **Tests**: Row label association (`getByLabelText`); SaveStatus saved/failed/Retry; owner remove Undo; Set token inline editor; profile editor dirty guard and Mod+Enter; confirms.

## T33. Settings (2): Models

- **Depends on**: T14 · **Group**: G · **Size**: large (ModelsGroup.tsx is 1036 lines; touch only what the spec needs)
- **Mockups**: `settings-2.html#settings-models`, `#settings-models-edit`, `#settings-roles-confirm` (Remove endpoint / Remove model). Audit: A21q, A21r, A70, A88, A104, A107.
- **Files (owned)**: `features/settings/ModelsGroup.tsx` + `.module.css` + test.
- **Do**: Endpoints and Models tables → `DataTable` (stacked on phone, A88); health dots → `StatusDot` with words (A70); Add/Edit endpoint → `InlinePanel` in the Endpoints table with field-level errors (A21q); Add model → `InlinePanel` (A21r); Remove endpoint / model → `ConfirmDialog` (danger); "Roles" → "Model roles"; "Restart" → "Restart daemon" (`loading`); empty "No endpoints yet" / "No models yet" + `Add …`.
- **Tests**: update the ModelsGroup tests for the panels and renames; endpoint field error; remove confirm busy; StatusDot words.

## T34. Settings (3): Agent roles, Environments, About

- **Depends on**: T14 · **Group**: G · **Size**: large
- **Mockups**: `settings-2.html#settings-roles`, `#settings-role-editor`, `#settings-roles-confirm`, `#settings-environments`, `#settings-env-add`, `#settings-env-remove`, `#settings-about`; `dialogs.html#dialogs-blocking` (enrolment code). Audit: A21n, A21o, A21p, A21v, A21w, A24, A28, A40, A49, A100, A109.
- **Files (owned)**: `features/settings/RolesGroup.tsx` + css + test, `RoleEditor.tsx` + test, `EnvironmentsGroup.tsx` + css + test, `EnvironmentSettingsCard.tsx` + test, `AddEnvironmentDialog.tsx` + test, `EnrollmentCode.tsx` + css, `RemoveEnvironmentDialog.tsx` + test, `CaCard.tsx` + test, `AboutGroup.tsx` + test.
- **Do**: roles `DataTable`, `Add role…`; RoleEditor → pane view with sticky footer and dirty guard (A21v); Remove/Reset role → `ConfirmDialog` (A21w). Environments: list with `StatusDot` online/offline/stale + words; settings card; "Restart" → "Restart daemon"; Add/rotate environment stays a blocking `Dialog` (A21n): Esc and backdrop ignored while the code is shown, only `Done` after `Copy` closes (A28); Remove/cancel environment → `ConfirmDialog` with `Cancel` (not "Keep", A100) and a danger verb (A21o); Rotate the CA → `ConfirmDialog tone="danger"` (A21p, A24). About: version, paths with Copy ("Copied", A40), `Keyboard shortcuts…` (opens T14's panel), web `Log out`.
- **Tests**: enrolment dialog ignores Escape while the code is shown; Remove environment "Cancel" text; Rotate CA danger; Copy "Copied"; Keyboard shortcuts opens the panel; role editor dirty guard.

## T35. Cleanup: aliases, dead CSS and the literal guard

- **Depends on**: T15–T34 · **Group**: H · **Size**: normal
- **Files**: `docs/ui/tokens.css` and `desktop/src/styles/tokens.css` (delete the "Legacy aliases" block from both, byte-identical; run `node docs/ui/contrast.mjs`), `docs/ui/tokens.md` rule 5 (say the aliases are gone), any `.module.css` still using an alias or dead class, `desktop/src/ShellBackBar.tsx` + its use in `App.tsx` (delete once every pane renders `PaneHeader`: check with `grep -rL PaneHeader desktop/src/features/*/*Pane.tsx`), `features/agents/StatusDot.tsx` + css (delete when unused), `ui/ToastHost.tsx` (swap `<details>` for `Disclosure`, `T7`), create `desktop/src/styles/noLiterals.test.ts`.
- **noLiterals.test.ts**: load every module with `import.meta.glob("../**/*.module.css", { query: "?raw", import: "default", eager: true })` (if Vitest returns transformed CSS instead of raw text, declare `readdirSync` in `nodeFs.d.ts` and walk `src/` instead); fail with the file and line for any match of `#[0-9a-fA-F]{3,8}\b`, `rgba?\(`, `hsla?\(`, `z-index:\s*-?\d`, `\d+ms\b`, or `var\(--(bg|panel|panel-raised|border|text|text-muted|accent|selected|danger)\)`; an `ALLOWLIST: Record<string, readonly string[]>` (file → exact line text) with a reason comment per entry; start it empty and justify each entry you need. Also assert `index.css` and `App.module.css`.
- **Acceptance**: `grep -rn 'var(--\(bg\|panel\|border\|text\|accent\|selected\|danger\))' desktop/src` prints nothing; the guard passes; moved-removed.md has every planned row at `done`.
- **Tests**: the guard (mutation: add `color: #fff;` to one module → it fails with that file name).
- **Verify**: `cd desktop && npm run typecheck && npx vitest run --maxWorkers=2 --testTimeout=60000 && npm run build && node ../docs/ui/contrast.mjs`

## T36. Screenshots and layout checks

- **Depends on**: T35 · **Group**: I · **Size**: — (Sonnet, spawned by the orchestrator, not Haiku)
- **Read**: constraints.md › Screenshots; checklist.md › Screenshots; accessibility.md › Tap targets.
- **Do**: with Vite + Playwright (constraints.md), desktop mock and web mock, `reducedMotion: "reduce"`, shoot every section (Agents list + detail, conversation, terminal, New agent drawer, Reviews list + PR + report + Post drawer, Loops list + detail + form, Repos, Artifacts list + markdown viewer, Wiki page + editor, Stats, Settings › Appearance/Models/Environments, the More sheet, the shortcuts panel, a toast stack, a confirm dialog) at **1440×900** and **390×844** (`deviceScaleFactor: 3, isMobile: true, hasTouch: true`), in **light and dark**, plus one in High contrast and one in Graphite. Named `<screen>-<state>-<theme>-<width>.png`, saved under `docs/design/ui-ux/img/impl/`.
- **Checks (report each with numbers)**: every visible interactive element at 390 has a bounding box ≥40×40 (target 44; list offenders with selector and size); `document.documentElement.scrollWidth <= innerWidth` at 390 on every screen; no two interactive elements' boxes overlap; toasts don't cover the bottom nav or reply box; contrast spot checks with `getComputedStyle` on 10 text elements per theme against their background (≥4.5:1); a cold load with `ws.theme=light` shows no dark first frame (screenshot right after `domcontentloaded`); `tauri-mock: unhandled command` warnings (list them).
- **Regenerate** the `desktop/docs/*.png` files that `desktop/README.md` links (`grep -o 'docs/[a-z0-9-]*\.png' desktop/README.md | sort -u` gives the list; keep the same names and sizes they have today: phone ones at 390 wide, others at 1440×900 unless the file is clearly a crop), in dark theme.
- **Report**: the shot list, the check results, layout findings as fix tasks (file, selector, what's wrong, which mockup id it breaks).


## T37. Living mockups path

- **Depends on**: T35 · **Group**: I · **Size**: small
- **Why**: the repo owner asked that the mockups be living documentation, updated with features, so they do not belong under `docs/design/`. PR 2 moved them out of the `mockups/` folder under `docs/design/ui-ux/` to `docs/ui/mockups/` (`index.html`, `kit.css`, `kit.js`, the per-area pages, `shoot.mjs`, `README.md` gallery, `img/`), and PR 1 added the rules: any PR that changes the UI updates the matching mockup screen and its screenshots in the same PR. `docs/design/ui-ux/` keeps only the overhaul plan (`README.md`, `tasks-mockups.md`, `tasks-impl.md`, `constraints.md`, `moved-removed.md`).
- **Do**: merge `origin/docs/ui-mockups` into this branch; repoint every reference to the old location (including `mockups/…` links relative to `docs/design/ui-ux/`) in `tasks-impl.md`, `moved-removed.md`, and the "Ported from" comments in `desktop/src/ui/{SplitPane,blocks,chips,ToastHost}.module.css`; add top rule 14.
- **Acceptance**: `git grep -n 'ui-ux/mocku[p]s'` prints nothing; every relative link in the touched Markdown resolves; tests read `docs/ui/tokens.css` only; typecheck, tests and build pass.
- **Verify**: `cd desktop && npm ci && npm run typecheck && npx vitest run --maxWorkers=4 --testTimeout=60000 --reporter=dot && npm run build`

---

## Mockup coverage

Every screen id in [mockups/index.html](../../ui/mockups/index.html) is named by
exactly one task above (shell ids by T2, T3, T5–T10, T13, T14; area ids by
T15–T34; `dialogs-*` by T7, T8 and the area tasks that own each dialog;
`states-*` by T10 and the area tasks). `dialogs.html#dialogs-map` is the
checklist the reviewer of each area task uses for its dialogs.

## T38. Layout fixes and living mockups in step with the app
Depends on T36. Read docs/design/ui-ux/impl-check.md (T36's check results and Deviations table) and docs/ui/mockups.md.
(1) Fix every layout check failure in impl-check.md (tap targets < 40px at 390 wide, horizontal scroll, overlapping interactive elements, toasts covering the bottom nav or reply box, contrast below 4.5:1, a dark first frame) in desktop/src, with tests where jsdom can express them; keep features. (2) For every deviation marked "the app should change" that is small and in-scope (layout, spacing, labels, missing state), change the app; list any larger one as not done. (3) For every deviation marked "the mockup should change" (the app is right), update the mockup screen in docs/ui/mockups/*.html so the living docs match the app, and regenerate that page's screenshots with docs/ui/mockups/shoot.mjs (PW_DIR; Playwright outside the repo). (4) Re-run docs/ui/screenshots/shoot-app.mjs for the screens you changed and re-run the checks; update impl-check.md with the after numbers. (5) node docs/ui/mockups/shoot.mjs --check passes.

Verify: cd desktop && npm run typecheck && npx vitest run --maxWorkers=4 --testTimeout=60000 --reporter=dot && npm run build (Node 20's default vitest reporter crashes on failures). Commit (conventional, ending with the line 'Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>', the user's explicit instruction for this run) and git push -u origin feat/ui-ux-update-t38 after each logical step. Never wait with a loop on pgrep -f; no background job left running (no Vite left running); never wait on a permission prompt (list under ## Not run here). Write ../report.md and finish with ws machine result PASS --file ../report.md, or FAIL.

## T39. ws review fixes

`ws review` of PR 3 (profiles architecture, claims, deslop, security, tests, typescript) found no must-fix or should-fix items, only worth-fixing ones. T39 fixes them on `feat/ui-ux-update-t39`, one logical step per commit.

| Finding | Decision |
|---|---|
| architecture:layering-1 | `desktop/src/ui/` takes props and imports no store, api or `features/*`. `ToastHost` takes the queue and callbacks; `features/ui/ToastHostContainer.tsx` wires it to the store. `PaneHeader`'s Back reads `ui/PaneBack.ts` (a context); `features/ui/PaneBackProvider.tsx`, mounted in `App`, supplies `narrowBack`, so the 19 panes that use `PaneHeader` do not change. The notice and undo types move to `desktop/src/notice.ts` (no imports), so `ui/` and `features/ui/uiSlice` no longer import each other. `ui/layering.test.ts` fails if a non-test file in `ui/` imports anything above it other than `../styles/` and `../notice` (confirmed by mutation: an added `../api` import and a multi-line `../features/...` import both fail it). |
| architecture:undo-registry-1 | Decision changed from "one module that registers handlers" to a stricter form: no registry at all. `features/undoHandlers.ts` is a `Record<UndoKind, UndoHandler>`, so a kind without a handler (or the reverse) is a type error, nothing depends on import order, and there is no shared mutable map to reset in tests. `registerUndo`, the bare `import './undo'` lines and the unused `hide` kind are gone. `features/undoHandlers.test.ts` asserts every kind has a handler. |
| tests:untested-undo-1 | Test the `restorePr` handler: the restore dispatch and the PR-gone branch. |
| tests:untested-helper-1, typescript:duplicate-helper-1 | One `asError(caught, fallback)` in `desktop/src/errors.ts` handles Error, `{message: string}`, string, `SerializedError` and a fallback, and never produces `[object Object]`. It replaces the helpers in `loops/history.ts` and `agents/RemoveDialog.tsx`, `unwrapSave` in `settings/Row.tsx` and `deleteFailureText` in `ArtifactsPane`. Every branch is unit-tested; the `memory_conflict` code path is kept and tested. |
| typescript:stale-state-1 | `CopyButton` clears "Copied" after the same 2 s `ArtifactsPane` uses, and when `text` changes; a failed copy clears it and calls `onFailed`. Tested with fake timers. |
| claims:stale-claim-1 | impl-check.md's "T36 changed no app code" paragraph is rewritten in the past tense and points to the T38 section. |
| claims:stale-count-1 | The shot counts are reconciled with the committed files (counted, not assumed). |
| CI | The `ui-docs` job also runs the desktop typecheck and vitest. `make desktop-test` also runs the Rust suites, which need a toolchain, so CI runs the Node half directly. constraints.md and the docs that say CI runs no desktop tests are updated. |

Verify: `cd desktop && npm run typecheck && npx vitest run --maxWorkers=4 --testTimeout=60000 --reporter=dot && npm run build`; `node docs/ui/contrast.mjs --check`; `node docs/ui/mockups/shoot.mjs --check`.
