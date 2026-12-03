# Design tokens

Every colour, size, duration and layer in the app comes from a CSS custom
property defined in [`tokens.css`](tokens.css). Components read tokens; they
never hold a hex value, a pixel font size or a z-index of their own.
How themes work is in [colour and theming](color-and-theming.md).

## Where the file lives

| Copy | Path | Role |
|---|---|---|
| Canonical | `docs/ui/tokens.css` | Exists. Edited first. The mockups link it |
| App copy | `desktop/src/styles/tokens.css` | Created by PR 3 as a byte-identical copy, imported first in `main.tsx` |
| Test | `desktop/src/styles/tokens.test.ts` | PR 3 adds it (Vitest). It (a) fails unless the two files are byte-identical and (b) runs the contrast check |

Until PR 3, no app copy exists and nothing enforces the match.

The `ui-docs` job in `.github/workflows/ci.yml` runs `node docs/ui/contrast.mjs --self-test` and `--check` on every PR: a token below its minimum, a broken script, or a stale [contrast.md](contrast.md) fails CI. The byte-identical copy is enforced by the Vitest test, which #162 runs in its own desktop CI job; until #162 lands there is no copy to drift. The two token files stay separate on purpose ([ADR 0089](../adrs/0089-ui-design-system.md)).

To change a token: edit `docs/ui/tokens.css`, run
`node docs/ui/contrast.mjs` (exit code 0 means every pair passes), copy the
file to `desktop/src/styles/tokens.css` (from PR 3), and regenerate
the table in [contrast.md](contrast.md) with `node docs/ui/contrast.mjs --markdown`;
`--check` (and CI) fails until the committed table matches.

## Rules

1. Use the semantic token, never a raw value: `var(--color-danger)`, not `#ff6b61` and not `--mui-palette-error-main`.
2. Never invent a token in a module (`--muted`, `--surface`, `--highlight` today, audit A52). Add it to `tokens.css` first.
3. No fallback values in `var()`: `var(--color-text-muted)`, not `var(--color-text-muted, #888)`. A missing token must show up in review, not hide behind a fallback.
4. No opacity to dim text (audit A57). Use `--color-text-muted`; for inactive items use `--color-text-disabled` plus a visible word ("offline", "hidden").
5. The legacy names (`--bg`, `--panel`, `--panel-raised`, `--border`, `--text`, `--text-muted`, `--accent`, `--selected`, `--danger`) are gone. PR 3 replaced every use with its `--color-*` name and deleted the alias block; use only the `--color-*` names.
6. The status names (`--status-working` … `--status-unknown`) keep their names from `index.css`.

## Colour tokens

What each colour token is for. The value per theme is in the table below.

| Token | Use for | Never use for |
|---|---|---|
| `--color-bg` | App canvas behind panes; rail background | Text |
| `--color-surface` | Top bar, list column, detail pane, cards | |
| `--color-surface-raised` | Menus, popovers, dialogs, toasts, chips, hovered cards | Large page areas |
| `--color-surface-sunken` | Code blocks, inputs on dark, wells | |
| `--color-surface-hover` | Hover and pressed background of rows and ghost buttons | Selection |
| `--color-surface-selected` | Selected row, current tab background | Hover |
| `--color-border` | Dividers and card outlines (decorative, no contrast need) | Input outlines |
| `--color-border-strong` | Input, select, checkbox and segmented-control outlines (≥3:1) | Dividers |
| `--color-text` | Body text, titles | |
| `--color-text-muted` | Secondary text: meta lines, captions, helper text (≥4.5:1) | Disabled text |
| `--color-text-disabled` | Labels of disabled controls only (exempt from 1.4.3) | Anything that must be read |
| `--color-text-on-accent` | Text and icons on `--color-accent-solid` | |
| `--color-text-on-danger` | Text on `--color-danger-solid` | |
| `--color-accent` | Links, selected-tab text, icons that mean "current" | Fills |
| `--color-accent-solid` / `-hover` | Contained primary button fill | Text |
| `--color-accent-subtle` | Info and selected tints, user message bubble | |
| `--color-success`, `--color-warning`, `--color-danger`, `--color-info` | Text and icons of that severity | Fills behind text |
| `--color-*-subtle` | Background of an inline alert or banner of that severity | |
| `--color-danger-solid` / `-hover` | Contained destructive button fill | |
| `--status-*` | Status dots and status labels (pass 4.5:1 on every surface, including selected rows) | Buttons |
| `--color-focus-ring` | The focus outline, nothing else | |
| `--color-highlight` | Background of `<mark>` (search hits, commented ranges) with `--color-text` | |
| `--color-terminal-*` | xterm theme: `background`, `foreground`, `cursor`, `selectionBackground` | UI chrome |
| `--color-overlay` | Dialog and drawer backdrop | |
| `--shadow-1` / `-2` / `-3` | Card on hover / menus, popovers, toasts / dialogs and drawers | |

### Values per theme

`dark` is also the value of `:root`, so it applies before the attribute is
set and in unit tests. A cell equal to its theme's default is inherited.

| Token | dark | light | dark + contrast | light + contrast | dark + graphite | light + graphite |
|---|---|---|---|---|---|---|
| `--color-bg` | `#0f1115` | `#f6f8fa` | `#010409` | `#ffffff` | `#0f1115` | `#f6f8fa` |
| `--color-surface` | `#161920` | `#ffffff` | `#0a0c10` | `#ffffff` | `#161920` | `#ffffff` |
| `--color-surface-raised` | `#1d212a` | `#ffffff` | `#151a21` | `#ffffff` | `#1d212a` | `#ffffff` |
| `--color-surface-sunken` | `#0b0d10` | `#eff2f5` | `#000000` | `#e7ecf0` | `#0b0d10` | `#eff2f5` |
| `--color-surface-hover` | `#232834` | `#f0f3f6` | `#1f2630` | `#eef2f5` | `#232834` | `#f0f3f6` |
| `--color-surface-selected` | `#233047` | `#e5f0fd` | `#13284a` | `#e6f1ff` | `#2a2f3a` | `#eef1f4` |
| `--color-border` | `#2a2f3a` | `#d1d9e0` | `#7a828e` | `#59636e` | `#2a2f3a` | `#d1d9e0` |
| `--color-border-strong` | `#6b7385` | `#7d8590` | `#b7bdc8` | `#20252c` | `#6b7385` | `#7d8590` |
| `--color-text` | `#e3e6ec` | `#1f2328` | `#ffffff` | `#010409` | `#e3e6ec` | `#1f2328` |
| `--color-text-muted` | `#9aa1ae` | `#59636e` | `#d1d7e0` | `#25292e` | `#9aa1ae` | `#59636e` |
| `--color-text-disabled` | `#6b7280` | `#8c959f` | `#9ea7b3` | `#59636e` | `#6b7280` | `#8c959f` |
| `--color-text-on-accent` | `#0b1220` | `#ffffff` | `#010409` | `#ffffff` | `#0f1115` | `#ffffff` |
| `--color-text-on-danger` | `#ffffff` | `#ffffff` | `#010409` | `#ffffff` | `#ffffff` | `#ffffff` |
| `--color-accent` | `#58a6ff` | `#0969da` | `#91cbff` | `#0349b4` | `#e3e6ec` | `#24292f` |
| `--color-accent-solid` | `#58a6ff` | `#0969da` | `#91cbff` | `#0349b4` | `#d4d8df` | `#24292f` |
| `--color-accent-solid-hover` | `#79b8ff` | `#0757b8` | `#b5dbff` | `#023b95` | `#eef0f3` | `#3d444d` |
| `--color-accent-subtle` | `#17263b` | `#ddf4ff` | `#10243f` | `#dff7ff` | `#232834` | `#eaeef2` |
| `--color-success` | `#56c478` | `#1a7f37` | `#4ae168` | `#055d20` | `#56c478` | `#1a7f37` |
| `--color-success-subtle` | `#12291b` | `#dafbe1` | `#12291b` | `#dafbe1` | `#12291b` | `#dafbe1` |
| `--color-warning` | `#f0a43a` | `#9a6700` | `#fbd669` | `#744500` | `#f0a43a` | `#9a6700` |
| `--color-warning-subtle` | `#2e2210` | `#fff8c5` | `#2e2210` | `#fff8c5` | `#2e2210` | `#fff8c5` |
| `--color-danger` | `#ff6b61` | `#cf222e` | `#ffb1af` | `#a0111f` | `#ff6b61` | `#cf222e` |
| `--color-danger-solid` | `#c9302c` | `#cf222e` | `#ff9492` | `#a0111f` | `#c9302c` | `#cf222e` |
| `--color-danger-solid-hover` | `#b42723` | `#a40e26` | `#ffb1af` | `#86061d` | `#b42723` | `#a40e26` |
| `--color-danger-subtle` | `#3a1614` | `#ffebe9` | `#3a1614` | `#ffebe9` | `#3a1614` | `#ffebe9` |
| `--color-info` | `#58a6ff` | `#0969da` | `#91cbff` | `#0349b4` | `#58a6ff` | `#0969da` |
| `--color-info-subtle` | `#17263b` | `#ddf4ff` | `#17263b` | `#ddf4ff` | `#17263b` | `#ddf4ff` |
| `--status-working` | `#58a6ff` | `#0860c7` | `#91cbff` | `#0349b4` | `#58a6ff` | `#0860c7` |
| `--status-needs-input` | `#f0a43a` | `#a84300` | `#ffb757` | `#873800` | `#f0a43a` | `#a84300` |
| `--status-idle` | `#d8b04c` | `#8a5d00` | `#fbd669` | `#654400` | `#d8b04c` | `#8a5d00` |
| `--status-done` | `#56c478` | `#17733a` | `#4ae168` | `#055d20` | `#56c478` | `#17733a` |
| `--status-starting` | `#7aa2d6` | `#3868a8` | `#a8c8f0` | `#1f4f8a` | `#7aa2d6` | `#3868a8` |
| `--status-stopped` | `#9aa1ae` | `#59636e` | `#b7bdc8` | `#3d444d` | `#9aa1ae` | `#59636e` |
| `--status-running` | `#b48bf9` | `#7340c9` | `#dbb7ff` | `#622cbc` | `#b48bf9` | `#7340c9` |
| `--status-pending` | `#9aa1ae` | `#57606a` | `#b7bdc8` | `#3d444d` | `#9aa1ae` | `#57606a` |
| `--status-unknown` | `#9aa1ae` | `#57606a` | `#b7bdc8` | `#3d444d` | `#9aa1ae` | `#57606a` |
| `--color-highlight` | `#4d3f0f` | `#fff1a8` | `#6b5600` | `#ffe867` | `#4d3f0f` | `#fff1a8` |
| `--color-terminal-bg` | `#12141a` | `#f6f8fa` | `#000000` | `#ffffff` | `#12141a` | `#f6f8fa` |
| `--color-terminal-fg` | `#d8dbe2` | `#1f2328` | `#ffffff` | `#010409` | `#d8dbe2` | `#1f2328` |
| `--color-terminal-cursor` | `#d8dbe2` | `#1f2328` | `#ffffff` | `#010409` | `#d8dbe2` | `#1f2328` |
| `--color-terminal-selection` | `#3a4152` | `#c8d7ea` | `#3d4b63` | `#b6d4fb` | `#3a4152` | `#c8d7ea` |
| `--color-focus-ring` | `#79b8ff` | `#0969da` | `#ffffff` | `#010409` | `#e3e6ec` | `#24292f` |
| `--color-overlay` | `rgb(1 4 9 / 0.6)` | `rgb(31 35 40 / 0.5)` | `rgb(1 4 9 / 0.6)` | `rgb(31 35 40 / 0.5)` | `rgb(1 4 9 / 0.6)` | `rgb(31 35 40 / 0.5)` |
| `--shadow-1` | `0 1px 2px rgb(0 0 0 / 0.4)` | `0 1px 2px rgb(31 35 40 / 0.12)` | `0 1px 2px rgb(0 0 0 / 0.4)` | `0 1px 2px rgb(31 35 40 / 0.12)` | `0 1px 2px rgb(0 0 0 / 0.4)` | `0 1px 2px rgb(31 35 40 / 0.12)` |
| `--shadow-2` | `0 4px 12px rgb(0 0 0 / 0.45)` | `0 4px 12px rgb(31 35 40 / 0.15)` | `0 4px 12px rgb(0 0 0 / 0.45)` | `0 4px 12px rgb(31 35 40 / 0.15)` | `0 4px 12px rgb(0 0 0 / 0.45)` | `0 4px 12px rgb(31 35 40 / 0.15)` |
| `--shadow-3` | `0 12px 32px rgb(0 0 0 / 0.55)` | `0 12px 32px rgb(31 35 40 / 0.2)` | `0 12px 32px rgb(0 0 0 / 0.55)` | `0 12px 32px rgb(31 35 40 / 0.2)` | `0 12px 32px rgb(0 0 0 / 0.55)` | `0 12px 32px rgb(31 35 40 / 0.2)` |

Contrast of every pair the guidelines rely on: [contrast.md](contrast.md).

## Spacing (4 px base)

| Token | Value | Typical use |
|---|---|---|
| `--space-0-5` | 2px | Gap between a dot and its text, chip vertical padding |
| `--space-1` | 4px | Icon-to-label gap, gap inside a button group |
| `--space-1-5` | 6px | Chip horizontal padding, dense row gap |
| `--space-2` | 8px | Row vertical padding, gap between buttons |
| `--space-3` | 12px | Card padding (dense), list item horizontal padding |
| `--space-4` | 16px | Pane padding, card padding, dialog content gap |
| `--space-5` | 20px | Section gap inside a pane |
| `--space-6` | 24px | Dialog padding, empty-state padding |
| `--space-8` | 32px | Gap between major blocks |
| `--space-10` | 40px | Empty-state top margin |
| `--space-12` | 48px | Large empty-state top margin |

Pane inset is `--space-4` (16px) on every pane and `--space-3` (12px) at
≤720px. This replaces 16, 18 and 22 px today (audit A7).

## Radius

| Token | Value | Use |
|---|---|---|
| `--radius-xs` | 2px | Progress bars, focus-ring corner on text links |
| `--radius-sm` | 4px | Chips, tags, badges with text, code spans, kbd |
| `--radius-md` | 6px | Buttons, inputs, selects, segmented controls, list rows |
| `--radius-lg` | 8px | Cards, menus, popovers, toasts, tooltips |
| `--radius-xl` | 12px | Dialogs, drawers, bottom sheet top corners |
| `--radius-full` | 999px | Count badges, status dots, avatar-like pills |

Twelve radii today become six (audit A63).

## Type

Values and roles are in [typography and spacing](typography-spacing.md).

| Token | Value |
|---|---|
| `--font-sans` | `-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif` |
| `--font-mono` | `"SF Mono", Menlo, Monaco, "Cascadia Mono", "DejaVu Sans Mono", Consolas, monospace` |
| `--font-size-2xs` / `--line-height-2xs` | 10px / 14px |
| `--font-size-xs` / `--line-height-xs` | 11px / 16px |
| `--font-size-sm` / `--line-height-sm` | 12px / 16px |
| `--font-size-md` / `--line-height-md` | 13px / 20px |
| `--font-size-base` / `--line-height-base` | 14px / 20px |
| `--font-size-lg` / `--line-height-lg` | 16px / 24px |
| `--font-size-xl` / `--line-height-xl` | 18px / 24px |
| `--font-size-2xl` / `--line-height-2xl` | 22px / 28px |
| `--line-height-prose` | 1.55 (Markdown and conversation text) |
| `--font-size-input` | 13px; 16px at ≤720px or coarse pointer |
| `--font-weight-regular` / `-medium` / `-semibold` / `-bold` | 400 / 500 / 600 / 700 |

## Density and controls

The same tokens change value on phones and touch screens
(`@media (max-width: 720px), (pointer: coarse)` in `tokens.css`).

| Token | Desktop (fine pointer) | Phone or coarse pointer |
|---|---|---|
| `--control-height-sm` | 28px | 40px |
| `--control-height-md` | 32px | 44px |
| `--control-height-lg` | 40px | 48px |
| `--row-height` | 32px | 48px |
| `--row-height-dense` | 28px | 44px |
| `--hit-target-min` | 24px | 44px |
| `--icon-size-sm` / `--icon-size-md` | 16px / 20px | 16px / 20px |

Every interactive element sets `min-height: var(--hit-target-min)` and
`min-width: var(--hit-target-min)` on its hit area (see
[accessibility](accessibility.md#tap-targets)).

## Layout

| Token | Value | Use |
|---|---|---|
| `--rail-width` | 72px | Section rail (≥721px) |
| `--topbar-height` | 48px | Top bar and phone pane header |
| `--bottom-nav-height` | 56px | Phone bottom navigation, plus `env(safe-area-inset-bottom)` |
| `--sidebar-width-default` | 300px | List column when nothing is stored |
| `--sidebar-width-min` / `--sidebar-width-max` | 220px / 520px | Splitter clamp |
| `--splitter-size` | 8px | Splitter hit area |
| `--content-max-width` | 960px | Reading column: conversation, Markdown, forms |

## Focus

| Token | Value |
|---|---|
| `--focus-ring-width` | 2px |
| `--focus-ring-offset` | 2px (inset −2px inside lists and rows) |
| `--color-focus-ring` | per theme |

## Z-index

One scale, the same numbers as MUI's defaults, so MUI and hand-written
layers interleave correctly (audit A31). The MUI theme's `zIndex` is
built from these tokens.

| Token | Value | Layer |
|---|---|---|
| `--z-base` | 0 | Normal flow |
| `--z-raised` | 1 | A hovered card above its neighbours |
| `--z-sticky` | 100 | Sticky pane headers, sticky action bars, "Jump to latest" |
| `--z-splitter` | 200 | Splitter hit areas |
| `--z-app-bar` | 1100 | Top bar, phone bottom navigation |
| `--z-drawer` | 1200 | Drawers and the phone bottom sheet |
| `--z-modal` | 1300 | Dialogs, menus, popovers (MUI `Modal`), the comment popover |
| `--z-toast` | 1400 | Toast stack |
| `--z-tooltip` | 1500 | Tooltips |

## Motion

| Token | Value | Reduced motion |
|---|---|---|
| `--duration-instant` | 0ms | 0ms |
| `--duration-fast` | 100ms | 0ms |
| `--duration-base` | 150ms | 0ms |
| `--duration-moderate` | 200ms | 0ms |
| `--duration-slow` | 300ms | 0ms |
| `--ease-standard` | `cubic-bezier(0.2, 0, 0, 1)` | |
| `--ease-enter` | `cubic-bezier(0, 0, 0, 1)` | |
| `--ease-exit` | `cubic-bezier(0.3, 0, 1, 1)` | |

What moves and when: [motion](motion.md).

## Toasts

| Token | Value |
|---|---|
| `--toast-width` | 360px (desktop); phone uses the viewport width minus 2 × `--space-3` |
| `--toast-max-stack` | 3 (desktop); phone shows 1 |

## Checking contrast

```console
node docs/ui/contrast.mjs                # exit 1 and a FAIL line per pair below its minimum
node docs/ui/contrast.mjs --all          # every pair with its ratio
node docs/ui/contrast.mjs --markdown     # the table in contrast.md
node docs/ui/contrast.mjs --check        # exit 1 unless contrast.md's table matches the tokens
node docs/ui/contrast.mjs --self-test    # runs the script on inline fixtures; exit 1 if it fails to fail
```

The script exits 1, with an `ERROR` line, when an expected theme × scheme block
is missing, a token a pair needs does not resolve, a hex colour token is in no
pair, or a selector it does not understand appears. Text pairs need 4.5:1, and
7:1 in the `contrast` scheme. A new token needs a pair in `contrast.mjs`.
