# Iconography

One icon approach: **inline SVG React components in one module**,
`desktop/src/ui/icons.tsx` (PR 3). No icon font, no text glyphs as icons, no
new dependency.

Fixes audit A77–A79.

## Why inline SVG

| Option | Bundle | Fit | Verdict |
|---|---|---|---|
| Text glyphs (▸ ⋯ ● ◆ ⌂ ✕) | 0 | Depend on font coverage; render differently per OS; can't be sized or stroked consistently (audit A78) | Rejected |
| `@mui/icons-material` | New dependency (the package ships >2,000 icons; tree-shaken imports add each icon's path) | Filled Material style; the rail already uses stroked outline icons | Rejected: a heavy new dependency for ~35 icons, and a style change |
| Inline SVG components | ~35 icons × ~300 bytes | Matches the existing rail icons (Rail.tsx:8-81); `currentColor`; tree-shaken | **Chosen** |

## The icon component

```tsx
// desktop/src/ui/icons.tsx
export type IconProps = { readonly size?: 16 | 20; readonly title?: string };
export const ChevronRightIcon = ({ size = 16, title }: IconProps): JSX.Element => (…);
```

| Property | Value |
|---|---|
| `viewBox` | `0 0 24 24` |
| Style | Outline: `fill="none"`, `stroke="currentColor"`, `stroke-width="1.8"`, round caps and joins |
| Sizes | 16px (`--icon-size-sm`) in buttons, rows, chips, menus; 20px (`--icon-size-md`) in the rail, bottom navigation and empty states |
| Colour | `currentColor` only. Never a fill colour in the SVG |
| Accessibility | `aria-hidden="true"` by default. With `title`, `role="img"` and `aria-label={title}` (only when the icon alone carries meaning, e.g. a status icon without text) |
| Source | Draw paths ourselves or copy from Lucide (ISC licence); copied paths keep the Lucide ISC notice in the file header |

## The set

PR 3 creates exactly these and replaces every glyph and stray SVG with them.

| Icon | Replaces | Where |
|---|---|---|
| `ChevronRight` (rotates 90° when open) | ▸ ▾ ▴ | All disclosures, tree toggles |
| `ChevronDown` | Hand SVG (EntryPane.tsx:89) | Menu buttons ("Open") |
| `More` (horizontal dots) | ⋯ | Overflow menus |
| `Close` | ✕ × | Toast dismiss, chip remove, dialog close on phone, drawer close |
| `Check` | ✓ | Done states, selected menu items |
| `ArrowLeft` | MUI `SvgIcon` path (App.tsx:48) | Phone Back |
| `ArrowReturn` (↳ meaning "started from") | ↳ | Parent/child markers |
| `Plus`, `Search`, `Filter`, `Refresh`, `Copy`, `ExternalLink`, `Upload`, `Attach`, `Edit`, `Trash`, `Play`, `Pause`, `Stop`, `Terminal`, `Chat`, `EyeOff` (exists), `Bolt` and `Eye` (RepoSlots) | text-only buttons stay text; icons are added only where listed in [components](components.md) | |
| `Sidebar` | SidebarToggle.tsx:42 | Sidebar toggle |
| Section icons ×9 (`Inbox` is new) | Rail.tsx:8-81 (moved, unchanged) | Rail, bottom navigation |
| `Info`, `Success`, `Warning`, `Error` | MUI Alert default icons | Toasts, banners, inline alerts (MUI `Alert` `iconMapping`) |
| `Environment`, `EnvironmentOffline` | ● ○ ◌ | Environment chips and groups, with text |
| Scope kinds `Repo`, `Project`, `Local`, `Global` | ◆ ▣ ⌂ ◎ | Wiki scope chips, with text |
| Artifact kinds `Image`, `Document`, `Text` | ▣ ▤ ▢ | Artifact chips, with text |

Status dots stay a CSS circle (`StatusDot`), not an icon.

## Rules

1. **Every icon-only button has an `aria-label` and a tooltip with the same words.** Use the `IconButton` primitive, which requires a `label` prop and renders both ([components](components.md#iconbutton)).
2. **Tooltips never hold the only copy of information.** Touch screens have no hover, and tooltips "are not normally available on touchscreens"[^nng-tooltip]. Anything a user needs goes in visible text, helper text, the accessible name, or the detail pane.
3. Text beats an icon when the icon is not universally known. Keep text labels for actions such as `Attach`, `Detach`, `Review again`; add an icon only to the nine section items, overflow, close, back, disclosure, copy, external link, refresh and search.
4. In the phone bottom navigation every icon has a visible text label under it (11px).
5. Icons in buttons sit before the label, `--space-1-5` apart; the "external link" icon sits after.
6. Glyphs that are typography, not icons, stay: `·` as a separator, `…` in labels, `→` in prose. Use the real ellipsis `…`, never `...`.

## References

[^nng-tooltip]: Nielsen Norman Group, "Tooltip Guidelines." <https://www.nngroup.com/articles/tooltip-guidelines/> (accessed 2026-12-02). "They are not normally available on touchscreens." "Users shouldn't need to find a tooltip in order to complete their task."
