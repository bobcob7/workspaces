# Components

The primitives every screen is built from. PR 3 puts new ones in
`desktop/src/ui/` (one file per component, a `.module.css` next to it, a
Vitest test next to it, named exports only). Feature folders use these and
stop hand-rolling buttons, chips, tabs, menus and disclosures (audit
A65–A74).

**Status**: *exists* = use the existing component, themed; *PR 3* = PR 3
creates it.

| Primitive | Status | File |
|---|---|---|
| [Button](#button) | exists (MUI), themed | MUI `Button` |
| [IconButton](#iconbutton) | PR 3 | `ui/IconButton.tsx` |
| [OverflowMenu and MenuButton](#overflowmenu-and-menubutton) | PR 3 | `ui/OverflowMenu.tsx` |
| [Toast](#toast) | PR 3 | `ui/ToastHost.tsx` |
| [Disclosure](#disclosure) | PR 3 | `ui/Disclosure.tsx` |
| [InlinePanel and InlineEditor](#inlinepanel-and-inlineeditor) | PR 3 | `ui/InlinePanel.tsx`, `ui/InlineEditor.tsx` |
| [Drawer](#drawer) | PR 3 (wraps MUI `Drawer`) | `ui/Drawer.tsx` |
| [Dialog and ConfirmDialog](#dialog-and-confirmdialog) | Dialog exists (MUI); ConfirmDialog PR 3 | `ui/ConfirmDialog.tsx` |
| [SplitPane](#splitpane) | PR 3 | `ui/SplitPane.tsx` |
| [EmptyState](#emptystate) | PR 3 | `ui/EmptyState.tsx` |
| [Spinner and Skeleton](#spinner-and-skeleton) | PR 3 (wrap MUI) | `ui/Spinner.tsx`, `ui/ListSkeleton.tsx` |
| [ProgressBar](#progressbar) | new | `ui/ProgressBar.tsx` |
| [ErrorState and Banner](#errorstate-and-banner) | PR 3 (wrap MUI `Alert`) | `ui/ErrorState.tsx`, `ui/Banner.tsx` |
| [Tag, ChipButton and CountBadge](#tag-chipbutton-and-countbadge) | PR 3 | `ui/Tag.tsx`, `ui/ChipButton.tsx`, `ui/CountBadge.tsx` |
| [Tabs and SegmentedControl](#tabs-and-segmentedcontrol) | exists (MUI), themed; SegmentedControl PR 3 | `ui/SegmentedControl.tsx` |
| [FormField and SearchField](#formfield-and-searchfield) | FormField exists (MUI `TextField`); SearchField PR 3 | `ui/SearchField.tsx` |
| [Tooltip](#tooltip) | exists (MUI), themed | MUI `Tooltip` |
| [StatusDot](#statusdot) | exists, moves and grows | `features/agents/StatusDot.tsx` → `ui/StatusDot.tsx` |
| [PaneHeader](#paneheader) | PR 3 | `ui/PaneHeader.tsx` |
| [List and Tree](#list-and-tree) | PR 3 | `ui/List.tsx`, `ui/Tree.tsx` |
| [DataTable](#datatable) | PR 3 | `ui/DataTable.tsx` |
| [Card](#card) | PR 3 | `ui/Card.tsx` |
| [DisabledReason, SaveStatus, Kbd](#small-helpers) | PR 3 | `ui/DisabledReason.tsx`, `ui/SaveStatus.tsx`, `ui/Kbd.tsx` |
| [BottomNav](#bottomnav) | PR 3 (from `Rail`) | `features/rail/` |

## Button

MUI `Button` with theme defaults; no wrapper.

| Variant | Use | Don't |
|---|---|---|
| `contained` | The one primary action of a pane, top bar, dialog or drawer | More than one per area; destructive except inside a confirm |
| `contained color="error"` | The confirm button of a destructive ConfirmDialog | Anywhere else |
| `outlined` | A secondary action that must stand out from text buttons (e.g. `New shell…` next to `New agent…`) | Lists of equal actions |
| `text` | Every other action | |
| `text color="error"` | Only inside menus: destructive item | Visible destructive buttons (move them to `⋯`) |

| Prop / state | Rule |
|---|---|
| `size` | `small` (28px desktop / 40px touch) by default; `medium` (32 / 44) in dialog and drawer footers and the phone pane header |
| `loading` | While its action runs: 16px spinner, label kept, `aria-busy` |
| `disabled` | With a visible reason ([feedback](feedback.md#disabled-states)) |
| `startIcon` | Only icons from `ui/icons.tsx`, 16px |
| Label | Sentence case, verb first, `…` when it opens a form ([terminology](terminology.md#writing-rules)) |

Replaces: agent `Stop` text vs runner `Stop` outlined (A75), the 40px patches
(A82), "Starting…" labels (A46).

## IconButton

`<IconButton label="Dismiss" icon={<CloseIcon />} onClick={…} />`

| | |
|---|---|
| Use | An action whose icon is universally understood: close, more, back, copy, refresh, disclosure, zoom, attach. A lone icon action belongs **inline** with the control it serves (the paperclip sits in the composer row, before the box and in line with Send), never on a row of its own |
| Don't | Any action a word would explain better; primary actions |
| Props | `label` (required: becomes `aria-label` and the tooltip), `icon`, `size: "sm" \| "md"` (28/32px desktop, 44px touch), `tone: "default" \| "danger"`, `pressed?` (adds `aria-pressed`), `disabled`, `disabledReason?` |
| States | rest, hover (`--color-surface-hover`), pressed, focus-visible ring, disabled |
| Replaces | ▴/▾ details toggle and phone `Details`/`⋯` (EntryPane.tsx:337-377), `×`/`✕` buttons (AttachButton.tsx:57, VarsEditor.tsx:41, ForgesGroup.tsx:223, RepoGroup.tsx:127), Snackbar close, SidebarToggle (SidebarToggle.tsx:34) |

## OverflowMenu and MenuButton

```tsx
<OverflowMenu items={[
  { label: "Rename…", onSelect: rename },
  { label: "Hide", onSelect: hide },
  { divider: true },
  { label: "Remove…", onSelect: remove, danger: true, disabledReason: offlineReason },
]} />
<MenuButton label="Open" items={[…]} />   // text button with ChevronDown
```

| | |
|---|---|
| Use | Secondary, rare and destructive actions ([navigation](navigation.md#where-an-action-goes)); a choice among related "Open" targets |
| Don't | One item (use a button); frequent actions on wide screens; navigation between sections |
| Props | `items` (`label`, `icon?`, `onSelect`, `danger?`, `disabledReason?`, `divider?`, `checked?`), `label` (trigger name, default "More actions") |
| Behaviour | MUI `Menu`; trigger is an `IconButton` (`More` icon) with `aria-haspopup="menu"`, `aria-expanded`; arrow keys move; Esc closes and refocuses the trigger; items 32px desktop, 48px touch; disabled items show the reason as a second line; empty items list → the trigger is not rendered (A111) |
| Replaces | EntryPane phone menu and `Open...` (EntryPane.tsx:367-432), ReportView ⋯ (ReportView.tsx:128, becomes a button), FindingRow "Act again" (becomes a button), ReviewsPane older reviews (MenuButton) |

## Toast

`ToastHost` is mounted once in `App.tsx` and reads `ui.toasts`. Features
keep dispatching `noticeShown(…)`. Spec: [feedback › toasts](feedback.md#toasts).

| | |
|---|---|
| Props of a toast | `severity`, `message`, `action?`, `undo?`, `key?` |
| States | entering, visible (timer running), paused (hover, focus, hidden page), leaving |
| Replaces | `Snackbar` + filled `Alert` (App.tsx:251-265), `notice` single slot (uiSlice.ts) |

## Disclosure

`<Disclosure id="agent-details" title="Details" count={3} defaultOpen remember>…</Disclosure>`

| | |
|---|---|
| Use | Optional facts, long text, advanced options, collapsed groups ([disclosure](disclosure.md)) |
| Don't | Content the user must act on now; a single line |
| Props | `id`, `title`, `count?`, `meta?` (right-aligned Meta text), `defaultOpen`, `remember` (stores `ws.disclosure.<id>`), `level: "row" \| "card" \| "group"` |
| Behaviour | Whole header is a `<button aria-expanded aria-controls>`; `ChevronRight` rotates 90°; body animates `grid-template-rows` over `--duration-base`; header min-height `--row-height` |
| Replaces | EntryPane details, ChildrenCard, ReviewCard, Dismissed group, Optional band, `<details>` Task, Thinking, tool rows, Conversations, Resolved, TokenHelp (audit A29) |

## InlinePanel and InlineEditor

| | InlinePanel | InlineEditor |
|---|---|---|
| Use | Short form (≤3 fields) opened under its trigger | Edit one value in place (title, token, table row) |
| Props | `open`, `title`, `onSubmit`, `onCancel`, `busy`, `error`, children | `value`, `onSave(value) => Promise`, `label`, `validate?`, `multiline?` |
| Behaviour | Bordered `--color-surface-raised` block, `--radius-lg`, `--space-3` padding; footer `Cancel` + primary; Enter submits single-line forms; Esc cancels | Enter saves, Esc reverts, blur saves; stays in edit mode with `helperText` error on failure; `SaveStatus` after |
| Replaces | Add repo, Endpoint, Add model, Move page, Paste fallback (A21g, q, r, A22a, A21e) | Rename (A21c), Set token (A21s), Wiki project (A22c), Memory (A22h) |

## Drawer

`<Drawer open title="New agent" width="default" onClose={…} footer={…} dirty={dirty}>`

| | |
|---|---|
| Use | Create flows and decisions that need the page visible ([disclosure](disclosure.md#the-patterns)) |
| Don't | Confirmations; anything that must block |
| Props | `open`, `title`, `width: "default" (480px) \| "wide" (640px)`, `onClose`, `footer`, `dirty` (closing asks "Discard changes?"), `busy` (Esc and scrim ignored) |
| Behaviour | MUI `Drawer anchor="right"`, under the top bar, `--z-drawer`; header with title and Close `IconButton`; scrollable body; sticky footer; on phone full screen with Close left and primary right in the header; focus moves to the first field, returns to the trigger |
| Replaces | New agent, New shell, Start review, Post a review, Fix, Watched repos, Terminal text, Run details |

Also `BottomSheet` (`Drawer anchor="bottom"`) for the phone "More" sheet and
phone popovers.

## Dialog and ConfirmDialog

`<ConfirmDialog open title="Remove agent fix-login?" confirmLabel="Remove" onConfirm={() => dispatch(remove(…)).unwrap()} onClose={…}>Body</ConfirmDialog>`

| | |
|---|---|
| Use | Destructive confirmations; the two blocking flows (enrolment code, edit conflict) use MUI `Dialog` with the same styles |
| Don't | Forms, read-only content, settings |
| Props | `title`, `children` (body), `confirmLabel`, `onConfirm: () => Promise<void>`, `onClose`, `tone: "danger" \| "default"`, `extra?` (checkbox) |
| Behaviour | Initial focus Cancel; while `onConfirm` runs: confirm button `loading`, Esc and scrim ignored; on rejection the dialog stays open with an inline error; on success it closes and the caller shows a toast |
| Look | `maxWidth="xs"`, `--radius-xl`, `--shadow-3`, `--color-overlay` scrim |
| Replaces | 14 confirms ([mapping](disclosure.md#mapping-every-dialog)), `window.confirm` (WikiEditor.tsx:171) |

## SplitPane

`<SplitPane id="listWidth" orientation="vertical" defaultSize={300} min={220} max={520} label="Resize list" primary={<List/>} secondary={<Pane/>} />`

| | |
|---|---|
| Use | The resizable splits in [layout](layout.md#resizable-panels) |
| Don't | Phone; anything where the user gains nothing from resizing |
| Props | `id` (storage key suffix: `ws.layout.<id>`), `orientation`, `defaultSize`, `min`, `max` (px or `"50%"`), `collapsible`, `collapsed` / `onCollapsedChange`, `label` |
| Behaviour | Window splitter pattern: `role="separator"`, `aria-valuenow/min/max`, `aria-controls`, arrows 16px (Shift 64px), Home/End, Enter collapses/restores, double-click resets; persisted |
| Replaces | Fixed 300/220px sidebar (App.module.css:46), 40vh details cap (EntryPane.module.css:115), 300px artifact margin, 50/50 wiki editor |

## EmptyState

`<EmptyState title="No agents yet" action={<Button variant="contained">New agent…</Button>}>Start an agent or a shell in a new workspace.</EmptyState>`

| | |
|---|---|
| Use | A list, pane or region with nothing to show ([feedback](feedback.md#empty-states)) |
| Don't | While loading; for errors |
| Props | `title`, `children` (one sentence), `action?`, `secondary?`, `icon?` (20px) |
| Replaces | Every bare "No … yet." `<p>` and `.empty` div (audit A47) |

## Spinner and Skeleton

| | Spinner | ListSkeleton |
|---|---|---|
| Use | Small region or dialog body loading; inside buttons use `loading` instead | First load of a list or pane |
| Props | `label` (required accessible name), `size: 16 \| 24`, `delay` (default 400ms) | `rows` (3–8), `lines: 1 \| 2` |
| Behaviour | Renders nothing until `delay`, then shows for at least 500ms | Static `--color-surface-hover` blocks at `--row-height`; MUI `Skeleton animation={false}` |
| Replaces | 12/14/18/20/40px spinners, "Loading..." texts, the polling spinner (audit A45) | Blank lists before first load |

## ProgressBar

`<ProgressBar label="fix-login progress" value={3} max={12} size="sm" tone="accent" />`

| | |
|---|---|
| Use | A determinate bar of steps or bytes: agent progress in rows, cards and the root summary, the bulk bar, uploads (ADR 0092 D5). A bar with no known end is not this; use an indeterminate `LinearProgress` or a `Spinner` |
| Props | `label` (accessible name), `value`, `max` (nothing is drawn unless finite and above 0), `valueText` (aria-valuetext), `caption` (default `{value} of {max} steps`; `null` hides it), `tone` (`accent` or `danger`, for a failing verdict), `size` (`sm` 4px in rows and cards, `md` 6px in the root summary and the bulk bar) |
| Look | Track `--color-surface-sunken`, fill `--color-accent-solid` or `--color-danger-solid`, `--radius-xs`; the fill is drawn with `transform: scaleX()` and eases with `--duration-base` (durations are 0 under reduced motion); caption `--font-size-2xs`, muted, tabular numbers. The caption always sits beside the bar, so the count never depends on colour |
| A11y | `role="progressbar"` with `aria-label`, `aria-valuemin`, `aria-valuemax`, `aria-valuenow` and `aria-valuetext` (`{value} of {max} steps, {pct}%`, with `, failed` for the danger tone); not focusable, not a target |
| Placement | In list rows, below the secondary line across the text column (`ListRow` `footer` slot), never in `trailing` |
| Replaces | `StepProgress` and the determinate MUI `LinearProgress` in BulkBar and uploads (audit notes) |

The root summary (`features/agents/RootProgress.tsx`) is an `md` ProgressBar. When removed agents' steps are kept in its rollup, a line `Includes {n} steps from removed agents` (`1 step` for one) and a small **Forget** button follow it (ADR 0092 D5). Forget runs `reset_progress` and is local only: for an agent on another machine it is disabled with the `DisabledReason` "Only for agents on this machine". The button is `--hit-target-min` tall (44px on phones).

## ErrorState and Banner

| | ErrorState | Banner |
|---|---|---|
| Use | A region failed to load | A lasting condition of a section or pane (offline, disconnected, `gh` missing, out of date, warnings) |
| Props | `title` ("Couldn't load the report"), `detail?` (raw message, in a Details disclosure), `onRetry?` | `severity`, `children`, `action?`, `dismissible?` (only for informational banners; dismissal remembered per message for the session) |
| Look | Centred in the region; `Error` icon 20px `--color-danger`; `role="alert"` | Full width of the pane, `--color-*-subtle` background, severity icon, Body text `--color-text`, radius 0 at the pane edge |
| Replaces | Error divs and muted error text in WikiPane, MemoryCard, HistoryCard, ArtifactsList, LoopsList, StatsPane; the App warnings `Alert` (App.tsx:141), the out-of-date strip and list warnings (ReviewsPane.tsx:189, ReviewsList.tsx:131) |

Inline form and section messages keep MUI `Alert` (standard variant, themed
to the `-subtle` colours).

## Tag, ChipButton and CountBadge

| | Tag | ChipButton | CountBadge |
|---|---|---|---|
| Use | A static label: environment, kind, "hidden", "auto", scope, priority | A clickable chip (opens something) or a filter toggle (`pressed`) | A number on a rail item, tab or group header |
| Props | `tone: "neutral" \| "accent" \| "success" \| "warning" \| "danger" \| status name`, `icon?`, `children` | `onClick`, `pressed?` (toggle; adds `aria-pressed` and a `Check` icon when pressed), `icon?`, `onRemove?` (adds a remove `IconButton`) | `count`, `tone`, `label` (accessible: "3 need input") |
| Look | Height 20px, `--radius-sm`, `--font-size-sm`, `--space-1-5` padding; tone text on tone `-subtle` background | Height 24px desktop, `--hit-target-min` hit area on touch; `--color-border-strong` outline; pressed = `--color-accent-subtle` fill + accent text | 16px, `--radius-full`, `--font-size-2xs` 700 |
| Replaces | EnvBadge, ChildrenCard `.chip`, ReviewsPane `.chip/.warnChip`, ReviewCard `.auto`, profile `.badge`, wiki `.tag/.scope`, MUI `Chip` for static labels | EnvFilter pills, artifact kind chips, wiki scope chips, WikiSearch scope chips, ReportView FilterChip and profile tiles, ConversationArtifacts and ConversationWiki chips, parent/reviewing/link chips | App `.badge`, Rail `.badge`, group counts |

## Tabs and SegmentedControl

| | Tabs | SegmentedControl |
|---|---|---|
| Use | Switch between views of the same item (Conversation / Terminal / Shell; Findings / Description / Review agent; Branches / Tags / Workspaces; Edit / Preview) | Pick one of 2–4 values that change how something is shown or what is decided (Fit / 100%; Comment / Fix / Skip; theme System / Light / Dark) |
| Don't | Navigation between sections | More than 4 options (use a select) |
| Component | MUI `Tabs` + `Tab`, `variant="scrollable"`, min-height 32px desktop / 44px touch, indicator `--color-accent` | `ToggleButtonGroup exclusive` themed: 28px / 44px, `--radius-md`, selected = `--color-accent-subtle` + `--color-accent` text |
| A11y | `tablist`/`tab`/`tabpanel`, arrows | `aria-pressed`, group `aria-label` |
| Replaces | ReviewsPane and ReposPane hand-rolled tabs, EntryPane `ToggleButtonGroup` view switch, WikiPane ModeSwitcher, WikiEditor Edit/Preview, ProfileEditor tabs (audit A15, A66) | FindingRow decision buttons, ImageViewer Fit/100% |

## FormField and SearchField

| | FormField | SearchField |
|---|---|---|
| Use | Every text, number and select input | Filtering a list |
| Component | MUI `TextField` (`size="small"`, label always set, `helperText` for help and errors), `select` with `MenuItem` | MUI `TextField type="search"` with `Search` icon and a clear `IconButton`; Esc clears; `/` focuses it |
| Rules | Visible label; "Required" in helper text; error replaces help; `--font-size-input`; no native `<select>` / `<input>` | Debounce 150ms; result count announced in `role="status"` |
| Replaces | Native selects (FilterBar.tsx:49, ArtifactsPane.tsx:201, WorkspacePicker.tsx:26, WikiGraph.tsx:62), Settings `Row` `<span>` labels | ReviewsList `.search`, repos `SearchBox`, artifacts native search, FilterBar search (audit A67) |

## Tooltip

MUI `Tooltip`, themed: `--color-surface-raised`, `--color-text`,
`--font-size-sm`, `--radius-lg`, `--shadow-2`, `enterDelay` 400ms,
`--z-tooltip`.

| | |
|---|---|
| Use | Name of an icon button (automatic through `IconButton`); full text of a truncated name; a shortcut hint (`Kbd`) |
| Don't | The only copy of anything: status explanations, disabled reasons, merge reasons, share percentages (audit A81) |
| Replaces | Every `title=` attribute (none remain except on `<abbr>` and `<iframe>`) |

## StatusDot

`<StatusDot status="working" label="Working" showLabel />`

| | |
|---|---|
| Use | Agent, run, environment, PR and model health status |
| Props | `status` (agent statuses, plus `online`, `offline`, `stale` for environments and PR states), `label`, `showLabel` |
| Look | 8px circle in `--status-*`; `working` and `starting` pulse (stops under reduced motion); offline = hollow ring, stale = dashed ring, so shape and colour both carry state |
| A11y | `role="img"` + `aria-label` when the label is hidden; `aria-hidden` when shown |
| Replaces | PrDot, ModelsGroup dot, `●○◌` glyphs in EnvFilter, EnvironmentsGroup and LoopGroup (audit A70) |

## PaneHeader

`<PaneHeader title="fix-login" status={…} tags={[…]} primary={…} actions={[…]} overflow={[…]} onBack={phone ? back : undefined} />`

Sticky header of every detail pane ([layout](layout.md#pane-anatomy)). Takes
the action priority list from [navigation](navigation.md#action-priority-per-pane)
and moves actions into `⋯` as width shrinks. Phone: Back, title, primary, `⋯`.

## List and Tree

| | List | Tree |
|---|---|---|
| Use | Every list column (repos, PRs, loops, artifacts, settings groups, stats windows) | Agents (parents and children), wiki pages |
| A11y | `role="listbox"` with `aria-activedescendant` or roving `tabIndex`; `aria-selected` | `role="tree"`, `treeitem`, `aria-expanded`, `aria-level` |
| Keys | ↑ ↓ Home End, Enter | plus ← → |
| Multi-select | — | Tree only: `aria-multiselectable="true"` on the tree, `aria-selected` on each row, a decorative check box (`aria-hidden`, before the chevron), and the row is the control: no second focusable checkbox, so the roving tab stop stays one per tree. A plain click, Space or Enter toggles the row and its descendants; a checked row with descendants shows muted `{k} of {m} children selected` (also its accessible description); Ctrl/⌘-click and Shift-click extend the selection (see [navigation](navigation.md#selection-mode)) |
| Row | `ListRow`: leading slot (StatusDot), primary text, meta, trailing slot (tags, age); `--row-height`; selected `--color-surface-selected`; hover `--color-surface-hover` |
| Replaces | Sidebar TreeList, WikiTree, ReviewsList, ReposList, LoopGroup lists, ArtifactsList, SettingsList and StatsList (copy-pasted, audit A68) |

## BulkBar

The bar for the selection in the Agents list (design.md §5, [ADR 0090](../adrs/0090-bulk-agent-actions.md)). A `region` named `Bulk actions`, sticky at the bottom of the list column; shown while selection mode is on or a run is unfinished.

| State | Content |
|---|---|
| Nothing selected | `Resume` and `Remove…` disabled, with the DisabledReason `Select agents to resume or remove them.` (linked with `aria-describedby`) |
| Selected | The count `{N} selected`, or `{N} selected ({M} not shown)`; a closed `Selected agents` Disclosure (level `row`, count N) that lists every selected agent in tree order with a checked checkbox named for the agent, muted `under {parent}` and `not shown`, each item ≥44px on a phone, the list scrolling inside the bar; then `Resume {r}` (text button) and `Remove {t}…` (outlined, danger), where r counts the resumable items and t the removals including the agents they started. A count of 0 disables its button with its own DisabledReason. Below, two closed Disclosures (level `row`) list the skipped agents: `Can't be resumed` and `Can't be removed`, each `{name} — {reason}` |
| Running | `Resuming… {settled} of {n} · {name}` (the agent being resumed) or `Removing… {settled} of {n}` with a `ProgressBar` (`aria-label` `Bulk progress`, no caption) and `Stop`. `Stop` disables itself once pressed; queued items then settle `not started`. The action buttons are hidden |

Confirmation for removal is a `ConfirmDialog` with the removed tree and the workspace paths; for a partly deselected subtree it adds `Kept as top-level: {names}` under the agent and the summary `{n} unselected children are kept and become top-level agents.`, opened from `Remove…`; progress and results stay in the bar and the toast, not in the dialog.

## DataTable

Native `<table>` styled once: Group-label headers, Body cells,
`--space-1-5` × `--space-2` padding, row hover, and the phone stacked layout
([typography](typography-spacing.md#lists-and-tables)). Row actions are always
visible (never hover-only, audit A84). Replaces the three header styles and
five paddings in settings and stats (audit A71), RefsTable, MemoryCard and
HistoryCard tables.

## Card

`<Card title="Schedule" actions={…}>`: `--color-surface`, 1px
`--color-border`, `--radius-lg`, `--space-3` padding, Section-title heading.
Collapsible cards use `Disclosure level="card"`. Replaces ChildrenCard,
RunCard, stats `.card`, environment `.card`, loops `Card`, review `.card`
(audit A69).

## Small helpers

| Helper | What |
|---|---|
| `DisabledReason` | One line: `Info` icon + Meta muted text; has an `id` for `aria-describedby` |
| `SaveStatus` | "Saving…" → "Saved" (2 s) → nothing; or "Couldn't save" + `Retry`; `role="status"` |
| `Kbd` | Renders a shortcut with platform symbols (⌘ on macOS, Ctrl elsewhere), `--font-mono`, `--radius-sm`, 1px border |

## BottomNav

The phone form of `Rail`: five slots (Inbox, Agents, Reviews, Loops, More),
icon + 11px label + `CountBadge`, `--bottom-nav-height` + safe area, "More"
opens a `BottomSheet` ([layout](layout.md#phone-720px-and-below)). Built in
`features/rail/` next to `Rail`, sharing its icons, labels and badges.
