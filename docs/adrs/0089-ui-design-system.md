# 0089. A UI design system of CSS-variable tokens, light and dark themes with selectable schemes, shared primitives in `desktop/src/ui/`, and guidelines in `docs/ui/`

- Status: Proposed
- Date: 2026-12-02

## Context

### Problem

The desktop app ([0029](0029-desktop-app.md), [0031](0031-desktop-sections-rail.md))
and Workspace Online ([0053](0053-workspace-online.md)) share one React
frontend. Each section was built on its own, so the same idea looks and
behaves differently from screen to screen, the app has only a dark theme,
and the phone layout is patched per component. How should the frontend
define its look and its interaction patterns so that every screen is
consistent, themeable, dense, and usable on a phone, without changing what
the app can do?

### What a solution needs

1. No feature is lost; the change can land screen by screen.
2. One source for colours, sizes and motion, used by both CSS Modules and MUI.
3. Light, dark and system themes plus extra schemes, switchable without a flash on load.
4. WCAG 2.2 AA: contrast, focus, 44px tap targets on phones.
5. No heavy new dependency; works in the Tauri webviews and in browsers.
6. Rules concrete enough for an agent to apply without judgement calls.

### Relevant facts

- The frontend has 128 non-test `.tsx` files and 91 CSS Modules (7,440 lines of CSS); 89 non-test files import `@mui/material`[^measured].
- CSS Modules hold 62 hex colour literals; components carry 72 `title=` tooltips and 33 files render a `Dialog`[^measured]. The [audit](../ui/audit.md) lists 116 findings, among them 8 undefined CSS variables, 12 font sizes, 12 radii and 5 disclosure patterns.
- `index.css` defines 19 dark-only custom properties; `theme.ts` is a dark-only MUI theme with its own hex values.
- The Tauri CSP is `default-src 'self'`, which blocks inline scripts (`desktop/src-tauri/tauri.conf.json`).
- MUI can generate CSS variables and avoid a dark-mode flash[^mui-vars]; its `nativeColor` option lets the palette reference CSS variables but "only works in modern browsers"[^mui-native].
- Primer keeps base colour tokens out of components: they "should never be used directly in code or design"[^primer].
- WCAG 2.2 requires 4.5:1 text contrast[^wcag] and asks for 44 × 44px targets at AAA[^wcag-target].

## Decision

We will adopt a design system made of five parts:

1. **Tokens.** CSS custom properties in one file, canonical at `docs/ui/tokens.css`. PR 3 adds a byte-identical copy at `desktop/src/styles/tokens.css` and a Vitest test that enforces it; until then no copy exists. Semantic names only (`--color-surface`, `--color-text-muted`, `--status-working`, `--space-3`, `--radius-md`, `--z-modal`, `--duration-base`); the existing `--status-*` names stay; the old names become aliases until removed. Values per theme are in [tokens](../ui/tokens.md).
2. **Themes and schemes.** `data-theme` (`light` / `dark`, resolved from the `ws.theme` preference `system` / `light` / `dark`) and `data-scheme` (`default` / `contrast` / `graphite`, from `ws.scheme`) on `<html>`. PR 3 adds `public/theme-init.js`, which sets them before first paint, and the `ws.theme` and `ws.scheme` preferences; none exist yet. A theme or scheme only overrides tokens. PR 3 builds the MUI theme at runtime from the computed token values. Every text pair passes 4.5:1 (7:1 in the contrast scheme); `docs/ui/contrast.mjs` measures and enforces it today, and fails on a missing block or an unknown selector.
3. **Primitives.** PR 3 adds shared components in `desktop/src/ui/` (IconButton, OverflowMenu, ToastHost, Disclosure, Drawer, ConfirmDialog, SplitPane, EmptyState, Spinner, ErrorState, Banner, Tag, ChipButton, SegmentedControl, SearchField, StatusDot, PaneHeader, List, Tree, DataTable, Card, and helpers) on top of MUI, which stays; `desktop/src/ui/` does not exist yet. Inline SVG icons in one module; no icon package.
4. **Guidelines.** `docs/ui/` (principles, layout, navigation, disclosure, feedback, motion, colour, typography, iconography, accessibility, terminology, components, checklist). Modal dialogs only for destructive confirmations and blocking flows; one toast system; resizable, persisted panels following the WAI-ARIA window splitter pattern; breakpoints 720px and 1100px.
5. **Living mockups.** HTML mockups in `docs/ui/mockups/` (arriving with PR 2) show every screen and state in both themes at desktop and phone widths, with rendered screenshots. They are documentation of the UI as it is, not a one-off design: a PR that changes the UI updates the matching mockup screen and its screenshots in the same PR ([how](../ui/mockups.md)).

### Why this option

- **No feature loss (1).** Tokens and aliases let PR 3 migrate one screen at a time; the guidelines (this PR) forbid removing capabilities and map every existing dialog.
- **One source (2).** CSS Modules read tokens directly; MUI reads the same values through `getComputedStyle`. Weak spot: the MUI theme is rebuilt in JavaScript on theme change instead of being pure CSS; acceptable for two attributes that change rarely.
- **Themes (3).** Attribute-scoped token blocks are plain CSS and work in every webview; the pre-paint script is a file to satisfy the CSP.
- **Accessibility (4).** Contrast is measured, not assumed; density tokens give 44px targets on phones and coarse pointers.
- **Dependencies (5).** Nothing new: MUI, CSS Modules and React are already here.
- **Concrete rules (6).** Every rule names a token, value or component. Weak spot: the docs must be kept in step with the code; the checklist and, from PR 3, the byte-identical test make drift visible.

## Alternatives

### MUI theme only

Put every value in `createTheme` and use `sx` or `styled` instead of CSS
variables.

**Pros**

- One mechanism, well documented.

**Cons**

- 91 CSS Modules can't read a JavaScript theme without rewriting them to `sx`/`styled`.
- Without `cssVariables`, a theme switch re-renders the tree; with `nativeColor`, it depends on browser support we don't control in WebKitGTK.
- Hand-written elements (rail, lists, terminal) would still need their own values.

### Tailwind CSS

Replace CSS Modules with utility classes and a Tailwind config holding the tokens.

**Pros**

- Built-in scales and dark mode variants; fast to write new screens.

**Cons**

- A new build dependency and a second styling system next to MUI.
- Rewrites 7,440 lines of CSS across 91 modules: a large, risky diff with no user-visible gain over tokens.
- The project's conventions use CSS Modules for component styling.

### A third-party design system (Primer React, Radix Themes, Carbon)

Adopt a complete component library and its tokens.

**Pros**

- Accessible primitives and themes out of the box, already tested.

**Cons**

- Replaces MUI in 89 files or runs two component libraries side by side.
- A heavy new dependency; its look and density would have to be overridden anyway.
- Its tokens and naming would not match the existing `--status-*` vocabulary.

### Guidelines without tokens or primitives

Write rules only, and let each screen apply them.

**Pros**

- No code to build up front.

**Cons**

- That is how the current drift happened: 62 hex literals and 8 chip patterns, each reasonable on its own.

## Consequences

- Easier: themes and schemes, consistent screens, phone use, adding a screen (compose primitives), agents implementing UI (exact rules).
- Harder: every UI PR goes through the [checklist](../ui/checklist.md); a new visual need starts with a token or a primitive, not a local style.
- Mockups are living documentation: HTML mockups in [`docs/ui/mockups/`](../ui/mockups/index.html), kept in step with the UI. Every UI PR carries the matching mockup and screenshot updates ([how](../ui/mockups.md)), so the mockups cost review effort in each such PR. In return, the design is never a stale one-off, and nothing in CI compares them with the app.
- Tooling: the `ui-docs` job in CI (`.github/workflows/ci.yml`) runs `node docs/ui/contrast.mjs --self-test` and `--check` and the mockup check. PR 3 adds one Vitest test in `desktop/` that (a) keeps `desktop/src/styles/tokens.css` byte-identical to `docs/ui/tokens.css` and (b) runs the contrast check, so `npm test` in `desktop/` guards both. Once PR 3 lands, the same job runs the desktop typecheck and Vitest (`npm ci && npm run typecheck && npx vitest run`), so that test runs in CI too; the Rust half of `make desktop-test` is not run there. Before the desktop step existed, CI ran no desktop or Node tests and contributors ran it by hand.
- How we'll know: from PR 3, `npm test` in `desktop/` fails when the two token files differ or a pair is low-contrast; `node docs/ui/contrast.mjs` fails on any low-contrast pair today; review rejects hex, z-index and duration literals in CSS Modules; the `title=` count goes to 0.
- Still unverified: WebKitGTK support for `color-mix()` and `:focus-visible` in the oldest Linux webview we ship to; MUI 9 `Button` `loading` behaviour in our version; that browsers leave Mod+1–8 to the web app. PR 2 (mockups) and PR 3 (implementation) check these.

## References

[^measured]: Measured 2026-12-02 on the `docs/ui-design-guidelines` branch at `705dc9a`, and re-run at `7e4e5c6`, where `desktop/src` is unchanged (Linux, GNU grep and find): `find desktop/src -name '*.tsx' ! -name '*.test.tsx'` (128), `-name '*.module.css'` (91), `cat` of all `.css` piped to `wc -l` (7,440), `grep -rl '@mui/material' desktop/src | grep -vE '\.test\.tsx?$' | wc -l` (89 files; tests excluded, 92 with them), `grep -oE '#[0-9a-fA-F]{6}\b|#[0-9a-fA-F]{3}\b'` over `.css` (62), `grep -o 'title='` over non-test `.tsx` (72), files containing `<Dialog` (33). Run once each.
[^mui-vars]: MUI, "CSS theme variables: Overview." <https://mui.com/material-ui/customization/css-theme-variables/overview/> (accessed 2026-12-02). "It lets you prevent dark-mode SSR flickering"
[^mui-native]: MUI, "Native color." <https://mui.com/material-ui/customization/css-theme-variables/native-color/> (accessed 2026-12-02). "This feature only works in modern browsers"
[^primer]: GitHub Primer, "Color usage." <https://primer.style/product/getting-started/foundations/color-usage/> (accessed 2026-12-02). "Base color tokens don't respect color modes and should never be used directly in code or design."
[^wcag]: W3C, "Web Content Accessibility Guidelines (WCAG) 2.2," SC 1.4.3. <https://www.w3.org/TR/WCAG22/> (accessed 2026-12-02). "The visual presentation of text and images of text has a contrast ratio of at least 4.5:1, except for the following:"
[^wcag-target]: W3C, "Understanding Success Criterion 2.5.5: Target Size (Enhanced)." <https://www.w3.org/WAI/WCAG22/Understanding/target-size-enhanced> (accessed 2026-12-02). "The size of the target for pointer inputs is at least 44 by 44 CSS pixels except when:"
