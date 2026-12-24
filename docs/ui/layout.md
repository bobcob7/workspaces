# Layout

The app shell, resizable panels, breakpoints and the phone layout. Fixes
audit A1–A9.

## Breakpoints

Three widths, plus a pointer query. CSS media queries can't read custom
properties, so the numbers live in one TypeScript module,
`desktop/src/styles/breakpoints.ts` (PR 3), and in CSS as the literal
queries below. No other breakpoint values are allowed (899px and 480px go,
audit A2).

| Name | Query | Layout |
|---|---|---|
| Phone | `(max-width: 720px)` | One column: list **or** detail. Bottom navigation. No splitters |
| Compact | `(min-width: 721px) and (max-width: 1099px)` | Rail + list + detail. List default 260px. Side panels inside the detail pane (artifact comments, wiki preview) stack below instead of beside |
| Wide | `(min-width: 1100px)` | Rail + list + detail. List default 300px. Side panels beside the content |
| Touch | `(pointer: coarse)` | Any width: 44px targets via the density tokens; splitters get a 24px hit area |

```ts
// desktop/src/styles/breakpoints.ts
export const PHONE_QUERY = "(max-width: 720px)";
export const COMPACT_QUERY = "(min-width: 721px) and (max-width: 1099px)";
export const WIDE_QUERY = "(min-width: 1100px)";
export const COARSE_QUERY = "(pointer: coarse)";
```

Every `useMediaQuery` call imports these constants (6 copies of the phone
string today).

## App shell

```
Wide and compact                                 Phone (detail)
┌────┬──────────────┬──────────────────────────┐  ┌──────────────────────┐
│    │ Top bar: brand · status · section actions│  │ ← Title       [P] ⋯ │ pane header
│Rail├──────────────┬┬─────────────────────────┤  ├──────────────────────┤
│72px│ List column  ││ Detail pane             │  │ Detail content       │
│    │ (resizable)  ││  pane header            │  │                      │
│    │              ││  details (collapsible)  │  │                      │
│    │              ││  content                │  │                      │
│    │              ││                         │  ├──────────────────────┤
│    │              ││                         │  │ Reply box            │
│    ├──────────────┴┴─────────────────────────┤  ├──────────────────────┤
│    │ Status bar (StatsBar)                    │  │ Bottom navigation    │
└────┴──────────────────────────────────────────┘  └──────────────────────┘
```

| Region | Wide / compact | Phone |
|---|---|---|
| Top bar | 48px. Sidebar toggle, brand, attention badge, connection status (web), section actions right-aligned. Overflow `⋯` when the section has more than 3 actions | Shown on list screens only. In detail the pane header replaces it |
| Rail | 72px, icon + label, badges | Becomes the bottom navigation |
| List column | Resizable (below); collapsible with Ctrl/⌘+B | Full screen on list screens |
| Detail pane | Rest of the width, min 360px | Full screen on detail screens |
| Pane header | Page title, status, primary action, secondary actions, `⋯` | Back, title (one line, ellipsis), primary action, `⋯` |
| Status bar | 24px, `--font-size-sm` | Not shown; its values move to the top of the "More" sheet |
| Toasts | Bottom-right | Bottom-centre above the bottom navigation ([feedback](feedback.md#toasts)) |
| Warnings banner | Under the top bar, dismissible per message | Under the pane header |

## Resizable panels

Every split that today has a fixed size becomes a `SplitPane` (PR 3,
[components](components.md#splitpane)).

| Split | Orientation | Default | Min | Max | Storage key | Collapses to |
|---|---|---|---|---|---|---|
| List column ↔ detail (every section) | vertical | 300px wide, 260px compact | 220px | min(520px, 50vw) | `ws.layout.listWidth` (one width for every section) | 0 (sidebar hidden; existing `ws.sidebarCollapsed`) |
| Agent details ↔ conversation | horizontal | 40% of pane height | 96px | 70% | `ws.layout.agentDetailsHeight` | header row only (existing `ws.agentDetailsExpanded`) |
| Artifact content ↔ comment margin | vertical | 300px margin | 240px | 50% | `ws.layout.artifactMarginWidth` | margin hidden; a "Comments (n)" button shows it |
| Wiki editor ↔ preview | vertical | 50% | 30% | 70% | `ws.layout.wikiEditorSplit` | preview hidden |

The list column keeps **one width for every section**. Switching sections swaps the list and the detail inside the same
split; the split is not rebuilt, so the width never resets.

### Behaviour

Follows the WAI-ARIA window splitter pattern[^apg].

| Aspect | Rule |
|---|---|
| Element | A focusable `<div role="separator">` between the panes, `tabIndex=0` |
| Orientation | `aria-orientation="vertical"` for a left/right split, `"horizontal"` for top/bottom |
| Value | `aria-valuenow` = size of the primary pane in px; `aria-valuemin` / `aria-valuemax` = its min and max in px |
| Name | `aria-label` ("Resize list", "Resize details", "Resize comments", "Resize preview"); `aria-controls` = id of the primary pane |
| Look | 1px `--color-border` line centred in an 8px hit area (`--splitter-size`); 24px with a coarse pointer. Hover and focus: 2px `--color-accent` line and `cursor: col-resize` / `row-resize`. Focus also shows the focus ring |
| Pointer | Pointer events with `setPointerCapture`; live resize; no transition while dragging |
| Keys | Left/Right (vertical) or Up/Down (horizontal) arrow: 16px. With Shift: 64px. Home: min. End: max. Enter: collapse if open, else restore the previous size. Double-click: reset to default |
| Clamp | Always within min/max; on window resize, clamp again; the detail pane never goes under 360px (the list shrinks first, then collapses) |
| Persist | Write `localStorage` on pointer up and 300ms after the last key press, inside `try/catch`. Read once at start; invalid or missing values give the default |
| Fill | The split fills its parent in both directions. It never shrinks to its content: a short pane keeps the full width, and the limits above are measured against the real container |
| Phone | No splitters. Panes stack or switch |

## Phone (720px and below)

### Navigation model

List and detail are two screens, as today (`ui.narrowPane`). Selecting a row
opens the detail; Back returns to the list with the row still selected and
scrolled into view.

| Element | Rule |
|---|---|
| Pane header | 48px + `env(safe-area-inset-top)`. Back button (`ArrowLeft` icon + "Back", 44 × 44 min), title, the pane's primary action as an icon or short text button, `⋯` overflow holding every other header action and the section actions (New agent, Add repo, …) |
| Bottom navigation | Yes. 56px + `env(safe-area-inset-bottom)`, `--z-app-bar`. Five slots, each icon + 11px label + badge: **Inbox, Agents, Reviews, Loops, More**. "More" opens a bottom sheet with Repos, Artifacts, Wiki, Stats and Settings (with their badges) and the three status-bar values. The current section is highlighted; if it lives in "More", the More slot is highlighted and shows its icon. Visible on list and detail screens |
| Bottom sheet | MUI `Drawer anchor="bottom"`, radius `--radius-xl` on top corners, rows 48px, closes on selection, Esc, swipe down or backdrop |
| Reply box | Sits above the bottom navigation; adds no safe-area padding of its own (the navigation already has it) |
| Dialogs | Full screen (`fullScreen` on MUI `Dialog`) with a header bar: Close (left), title, primary action (right). Confirmations stay small centred dialogs |
| Tables | Stacked rows ([typography](typography-spacing.md#lists-and-tables)) |
| Detail facts | Collapsed by default behind a `Details` disclosure in the pane header; never dropped (audit A86) |
| Gestures | No gesture is the only way to do anything. Swipe-to-go-back is the browser's/OS's own |

### Safe areas

`viewport-fit=cover` is already set in `index.html`. Pad the top of the top
bar and pane header with `env(safe-area-inset-top)`, the bottom navigation
with `env(safe-area-inset-bottom)`, and the left/right of full-width bars
with `env(safe-area-inset-left/right)` for landscape.

### Viewport height

Use `100dvh` with a `100vh` fallback on the app root. When the on-screen
keyboard opens, the reply box stays visible above it (no `position: fixed`
bottom elements inside scrolling content).

## Pane anatomy

Every detail pane, in every section, is built the same way:

1. **Pane header** (`PaneHeader` primitive): title (Page title role), status dot and label, chips (max 3 visible, rest in details), actions. Sticky at `--z-sticky`. It runs edge to edge at the top of the pane: a pane that pads its content gives the header a negative inline margin, so it never shows as a bordered box inside the padding.
2. **Details** (`Disclosure`): facts as a two-column `<dl>` (label in Meta muted, value in Body) on wide screens, one column on phone. Remembered per section.
3. **Content**: conversation, report, editor, cards. Reading content has `max-width: var(--content-max-width)` and is centred; tables and graphs use the full width. Content that depends on width (a setting's label and control, a card grid) adapts to the **pane's** width with a container query, not the window's, because the list column can take most of a narrow window. A table wider than its card scrolls sideways inside the card; nothing is clipped.
4. **Sticky footer** (optional): action bars such as the findings tally. `--z-sticky`, `--color-surface` background, top border.

## Inbox

A section like the others: a list (`Waiting for you`, then `Earlier`) and a
detail pane with one card. A long body, or a long list of options, scrolls
inside the card; the answer field and `Send` stay visible, on a phone too.

## References

[^apg]: W3C WAI, "Window Splitter Pattern," ARIA Authoring Practices Guide. <https://www.w3.org/WAI/ARIA/apg/patterns/windowsplitter/> (accessed 2026-12-02). "A window splitter is a moveable separator between two sections, or panes, of a window that enables users to change the relative size of the panes." Keyboard: "Enter: If the primary pane is not collapsed, collapses the pane." "Enter: If the pane is collapsed, restores the splitter to its previous position." Roles: "The element that serves as the focusable splitter has role separator." "The separator element has the aria-valuenow property set to a decimal value representing the current position of the separator." "The separator element has aria-controls referring to the primary pane."
