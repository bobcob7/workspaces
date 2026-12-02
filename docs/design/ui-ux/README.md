# UI/UX overhaul

Make the desktop app and Workspace Online consistent, dense but
expandable, and pleasant on desktops and phones, without changing what the
app can do. Decided in [ADR 0089](../../adrs/0089-ui-design-system.md); the
rules are in [docs/ui](../../ui/README.md).

## Three PRs

| PR | Content | Input | Output |
|---|---|---|---|
| 1. Guidelines | Documentation only: [audit](../../ui/audit.md), guidelines, [tokens.css](../../ui/tokens.css), [contrast check](../../ui/contrast.mjs), ADR 0089 | The code at `705dc9a` | `docs/ui/` |
| 2. Mockups | Static HTML mockups in `docs/ui/mockups/` (added by PR 2) that link `../tokens.css` and use only its tokens. Every screen and state from the audit inventory, viewable in dark and light (and one screen in each scheme) at 1440 × 900 and 390 × 844, with a curated set of committed screenshots. Each mockup names the audit ids it resolves | PR 1 (guidelines and `tokens.css`) | Mockups and a reviewed screen list. Lands in PR 2 (#161), not PR 1 |
| 3. Implementation | Copy `tokens.css` to `desktop/src/styles/` with the byte-identical test; `theme-init.js`; MUI theme from tokens; Settings › Appearance; primitives in `desktop/src/ui/`; screens moved onto them section by section; terminology renames | PR 1 and PR 2 | Code, tests, screenshots per the [checklist](../../ui/checklist.md) |

Each PR stacks on the previous one.

The mockups are not part of this one-off plan: they live in
`docs/ui/mockups/` (from PR 2) as living documentation,
and every later UI PR keeps them current
([how](../../ui/mockups.md)). This folder keeps only the overhaul plan.

## Decisions

Taken on 2026-12-02 for PR 2, replacing PR 1's open questions. PR 2's
mockups and PR 3 follow them.

1. **Phone bottom navigation**: Agents, Reviews, Loops, Wiki, More. The More sheet holds Repos, Artifacts, Stats, Settings and the status-bar values. Accepted as proposed ([mockup](../../ui/mockups/shell.html#shell-more-sheet)).
2. **Section shortcuts**: no new `g` + letter chords. Mod+1–8 stays (Ctrl on Windows and Linux, ⌘ on macOS), and the `?` shortcuts panel lists them. Browser-reserved conflicts in a browser tab are documented in the panel, not worked around ([mockup](../../ui/mockups/shell.html#shell-shortcuts)).
3. **Density**: no user density setting. Density follows the pointer and the width.
4. **Webview support**: PR 3 provides fallbacks for, or avoids, `color-mix()` and `dvh` where WebKitGTK may lack them. `tokens.css` keeps precomputed colour values (no `color-mix()`); every `dvh` height has a `vh` line before it as the fallback. The mockups do the same.
5. **MUI `Button` `loading`**: PR 3 verifies it exists in the installed MUI; if not, a small wrapper gives the same behaviour.
6. **Schemes**: no third scheme now (Default, High contrast, Graphite only).
7. **Shells filter**: no "Shells" filter chip in the Agents list now.

## PR 2: mockups

The kit, the worked example and the index are in [mockups/](../../ui/mockups/index.html);
the remaining pages are split into tasks in [tasks-mockups.md](tasks-mockups.md).

## PR 3 plan

Branch `feat/ui-ux-update`, cut from `docs/ui-mockups`.

- [constraints.md](constraints.md): proven environment facts (Node 20 in the pod, Node 22 in the image, desktop typecheck and unit tests in the `ui-docs` CI job (the Rust half of `make desktop-test` is not in CI), CSP and `theme-init.js`, jsdom limits, Playwright screenshots, tests that pin renamed strings).
- [tasks-impl.md](tasks-impl.md): 37 tasks in nine groups: tokens and theme (T1–T3), primitives in `desktop/src/ui/` (T4–T12), the shell (T13–T14), one or two tasks per area (T15–T34, all parallel), cleanup (T35) and screenshots (T36).
- [moved-removed.md](moved-removed.md): every control that moves (to `⋯`, a drawer, an inline editor, the More sheet) and every decoration removed, with the task that does it. No feature is removed.
