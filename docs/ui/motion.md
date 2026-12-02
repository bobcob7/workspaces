# Motion

Motion explains a change of state; it never decorates. Today there are no
motion tokens, two ad hoc durations and no reduced-motion handling (audit
A114–A116).

## Tokens

| Token | Value | Use |
|---|---|---|
| `--duration-fast` | 100ms | Hover and pressed colours, focus ring appearing, chevron rotation |
| `--duration-base` | 150ms | Disclosure expand and collapse, tab indicator, menu and tooltip fade |
| `--duration-moderate` | 200ms | Toast enter, drawer and bottom sheet, dialog enter |
| `--duration-slow` | 300ms | Pane slide on phone (list → detail), first appearance of a skeleton fade |
| `--ease-standard` | `cubic-bezier(0.2, 0, 0, 1)` | Anything that moves and stays on screen |
| `--ease-enter` | `cubic-bezier(0, 0, 0, 1)` | Things entering: toasts, menus, drawers |
| `--ease-exit` | `cubic-bezier(0.3, 0, 1, 1)` | Things leaving. Exit duration is the enter duration minus 50ms |

## What animates

| Element | Property | Duration | Easing |
|---|---|---|---|
| Button, row, chip hover/press | `background-color`, `color`, `border-color` | fast | standard |
| Disclosure chevron | `transform: rotate(90deg)` | fast | standard |
| Disclosure body | `grid-template-rows: 0fr → 1fr` (no height measuring) | base | standard |
| Tabs and segmented control | indicator `transform` | base | standard |
| Menu, popover, tooltip | `opacity` + 4px `translateY` | base | enter / exit |
| Toast | `opacity` + 8px `translateY` from the bottom | moderate | enter / exit |
| Drawer, bottom sheet | `transform: translate` | moderate | enter / exit |
| Dialog | `opacity` + `scale(0.98 → 1)` | moderate | enter / exit |
| Phone list → detail | detail `translateX(16px) → 0` + `opacity` | slow | standard |
| Sidebar collapse (desktop) | `width` | base | standard |
| Splitter drag | none: follows the pointer |  |  |
| Status pulse (working, starting) | `opacity 1 → 0.4`, 1.4s, infinite | — | `ease-in-out` |
| Skeleton shimmer | none: a static `--color-surface-hover` block; it fades in after the delay in [feedback](feedback.md#loading) | slow | standard |
| "Jump to latest" scroll | `scrollTo({ behavior })` | — | — |

Never animate: list reorders on poll, counters, layout of the detail pane
when data arrives, text colour of status changes.

## Reduced motion

`prefers-reduced-motion: reduce` means the user asked for less non-essential
motion[^mdn-motion].

1. `tokens.css` sets every `--duration-*` to 0ms under the media query; components that use the tokens need nothing else.
2. The MUI theme sets `transitions.create` durations to 0 and `components.MuiButtonBase.defaultProps.disableRipple = true` when the query matches.
3. JavaScript reads `matchMedia("(prefers-reduced-motion: reduce)")` once through `useReducedMotion()` and uses `behavior: "auto"` instead of `"smooth"` for scrolling (ConversationView.tsx:230 today).
4. The status pulse stops; the dot stays solid at full opacity. Status is also in text, so nothing is lost.
5. Opacity-only fades of 100ms or less may stay; nothing moves position.

## Rules

1. Use the tokens, never a literal duration.
2. Animate `opacity` and `transform` only, plus colours for hover. Never `height` (use the grid trick), never `top/left`.
3. Nothing loops except the status pulse and spinners.
4. Motion never delays input: a button works during its hover transition; a closing menu does not block the next click.

## References

[^mdn-motion]: MDN, "prefers-reduced-motion." <https://developer.mozilla.org/en-US/docs/Web/CSS/@media/prefers-reduced-motion> (accessed 2026-12-02). "The prefers-reduced-motion CSS media feature is used to detect if a user has enabled a setting on their device to minimize the amount of non-essential motion."
