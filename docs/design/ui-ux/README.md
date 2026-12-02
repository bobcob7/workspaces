# UI/UX overhaul

Make the desktop app and Workspace Online consistent, dense but
expandable, and pleasant on desktops and phones, without changing what the
app can do. Decided in [ADR 0089](../../adrs/0089-ui-design-system.md); the
rules are in [docs/ui](../../ui/README.md).

## Three PRs

| PR | Content | Input | Output |
|---|---|---|---|
| 1. Guidelines | Documentation only: [audit](../../ui/audit.md), guidelines, [tokens.css](../../ui/tokens.css), [contrast check](../../ui/contrast.mjs), ADR 0089 | The code at `705dc9a` | `docs/ui/` |
| 2. Mockups | Static HTML mockups in `docs/ui/mockups/` (added by PR 2) that link `../tokens.css` and use only its tokens. Every screen and state from the audit inventory, in dark and light (and one screen in each scheme), at 1440 × 900 and 390 × 844. Each mockup names the audit ids it resolves | PR 1 (guidelines and `tokens.css`) | Mockups and a reviewed screen list. Lands in PR 2 (#161), not PR 1 |
| 3. Implementation | Copy `tokens.css` to `desktop/src/styles/` with the byte-identical test; `theme-init.js`; MUI theme from tokens; Settings › Appearance; primitives in `desktop/src/ui/`; screens moved onto them section by section; terminology renames | PR 1 and PR 2 | Code, tests, screenshots per the [checklist](../../ui/checklist.md) |

Each PR stacks on the previous one.

The mockups are not part of this one-off plan: they live in
`docs/ui/mockups/` (from PR 2) as living documentation,
and every later UI PR keeps them current
([how](../../ui/mockups.md)). This folder keeps only the overhaul plan.

## Open questions

1. **Phone bottom navigation slots.** Chosen: Agents, Reviews, Loops, Wiki, More (Repos, Artifacts, Stats, Settings in the sheet). PR 2 should check this against how the app is used from a phone; the slots are one array in `features/rail/`.
2. **Section shortcuts in a browser tab.** Mod+1–8 is often kept by the browser for its own tabs. Should the web app add an alternative (for example `g` then a letter, as GitHub does), or is the installed PWA enough?
3. **User density setting.** Density follows the pointer and width only. Is a Compact / Comfortable choice in Settings › Appearance wanted?
4. **Webview support.** Confirm that the oldest WebKitGTK we ship supports `color-mix()`, `:focus-visible`, `dvh` and `grid-template-rows` transitions; if not, PR 3 needs fallbacks.
5. **MUI 9 `Button` `loading`.** The feedback rules rely on it; PR 3 confirms the installed MUI version has it, else a small wrapper.
6. **More schemes.** Two extra schemes ship (High contrast, Graphite). A colour-blind-safe status palette is the obvious third; not designed yet.
7. **"Agents" list with shells.** The Agents list holds agents and shells; the glossary calls the list "Agents". If shells grow in number, a filter chip "Shells" may be needed.
