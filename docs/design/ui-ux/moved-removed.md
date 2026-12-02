# PR 3: what moves and what is removed

Principle 1 of [docs/ui](../../ui/principles.md) is "no feature loss".
Every row here is an input, output or control that PR 3 moves to another
place, or a decoration it removes, with the reason and where it is now.
Nothing that does something is removed. Each task of
[tasks-impl.md](tasks-impl.md) sets **Status** to `done` for its rows (and
adds a row for anything it moves that is not listed). Ids are
[audit](../../ui/audit.md) findings; screen ids are in
[mockups/index.html](mockups/index.html).

Status: `planned` (by the designer) · `done` (by the task, in the same commit).

## Moved

| What | From | To | Why | Task | Status |
|---|---|---|---|---|---|
| Toasts | One `Snackbar` at the bottom-left, one at a time | Toast stack bottom-right (3 at most) on desktop; bottom-centre above the bottom nav and reply box on phone | feedback.md › Toasts (A32–A38); stack because agents finish in parallel | T6 | done |
| Errors after an action | Auto-hiding error toast (8 s) | Error toast that stays until dismissed, raw text in its Details | Errors never rely on an auto-hiding toast (A37) | T6 | done |
| App warnings | One `Alert` joining every warning with " · " | One `Banner` per warning under the top bar (phone: under the pane header) | feedback.md › Errors (lasting condition) | T13 | done |
| Phone "N waiting" badge | Back bar | Agents slot of the bottom navigation (`CountBadge` "N need input") | layout.md › Phone; rename A101 | T13, T14 | done (T13: removed from the back bar); done (T14: bottom navigation) |
| Section rail on phone | Rail (hidden or squeezed) | Bottom navigation: Agents, Reviews, Loops, Wiki, More | Decision 1 (README) | T14 | done |
| Repos, Artifacts, Stats, Settings on phone | Rail | More sheet (bottom sheet) with their badges | Decision 1 | T14 | done |
| Status bar values on phone | Bottom status bar | Top of the More sheet | layout.md › App shell (status bar not shown on phone) | T14 | done |
| Section actions on phone (New agent, Add repo, …) | Top bar | Top bar on list screens; pane header `⋯` on detail screens | navigation.md › Sections | T5, T13 | planned |
| Rail shortcut hint | `title="Agents (⌘1)"` | Tooltip with `Kbd` (⌘ on macOS, Ctrl elsewhere) and the `?` shortcuts panel | iconography.md › Rules 2; A10–A13 | T14 | done |
| Sidebar toggle shortcut hint | `title` "(⌘B)" | IconButton tooltip with `Kbd` | same | T14 | done |
| Agent: `Detach`, `Rename…`, `Hide`/`Unhide`, `Stop runner`, `Remove…` | Visible buttons / phone menu (disagreeing, A20) | Pane header `⋯` (Remove last after a divider) | navigation.md › Action priority per pane | T16 | planned |
| Agent: Open in editor / Open folder / Open terminal | "Open..." text menu with a hand-drawn chevron | `Open ▾` MenuButton, visible on wide | navigation.md; terminology renames | T16 | planned |
| Agent details facts | ▴/▾ toggle (desktop) and a `Details` button (phone) | `Details` disclosure (remembered, `ws.agentDetailsExpanded`), resizable against the conversation | disclosure.md › Collapsibles that already exist; A29, A86 | T16 | planned |
| "old environment" explanation | Chip `title` tooltip | Chip text "Started before the daemon" + the explanation in the Details facts | Tooltips never hold the only copy (A81) | T16 | planned |
| Agent view switch | ToggleButtonGroup | `Tabs` (Conversation, Terminal, Shell) | A15 | T16 | planned |
| Rename agent | Dialog | Inline editor on the pane title (`Rename…` in `⋯`) | disclosure.md mapping A21c | T16 | planned |
| Remove agent | Dialog | ConfirmDialog (stays open until the result) | A21d, A22 | T16 | planned |
| Paste into the terminal (fallback) | Dialog | Inline panel above the terminal | A21e | T18 | planned |
| Terminal text | Dialog | Drawer (wide) | A21f | T18 | planned |
| New agent, New shell | Dialogs | Drawers (draft kept, dirty guard) | A21a, A21b | T19 | planned |
| Watched repos | Top-bar button + dialog | Reviews top bar `⋯` › `Watched repos…` → Drawer | navigation.md (Reviews top bar); A21l | T20 | planned |
| PR: `Review with options…`, `Dismiss`/`Restore`, `Open agent` | Visible header buttons | Pane header `⋯` | navigation.md › Action priority | T21 | planned |
| Start review (edit before starting) | Dialog | Drawer | A21i | T21 | planned |
| Remove review agent | Dialog | ConfirmDialog | A21m | T21 | planned |
| Review tabs (Findings / Description / Review agent) | Hand-rolled tabs | MUI `Tabs` | A15 | T21 | planned |
| GhAlert, out-of-date strip | Inline alerts/strip | Banners, command in a Details disclosure | A106 | T21 | planned |
| "Show superseded" filter | One-item `⋯` "More filters" menu | Toggle chip in the filter row | navigation.md rule 5 (a menu with one item is not a menu); A111 | T22 | planned |
| Finding "Act again" | One-item menu | Button | same | T22 | planned |
| Finding decision | Three buttons | SegmentedControl Comment / Fix / Skip | A66 | T22 | planned |
| Post a review, Fix N findings | Dialogs | Drawers (wide); findings stay visible | A21j, A21k | T23 | planned |
| Loop `Delete…` | Visible button | Pane header `⋯` after a divider | navigation.md | T24 | planned |
| Loop form | (pane view already) | Pane view with a sticky footer and a dirty guard | disclosure.md | T24 | planned |
| Run details | Dialog | Drawer | A22g | T25 | planned |
| Add / edit memory | Dialog | Inline editor in the Memory table | A22h | T25 | planned |
| Repo: `Copy cache path`, `Remove…` | Visible buttons | Pane header `⋯` | navigation.md | T26 | planned |
| Add repo | Dialog | Inline panel at the top of the Repos list | A21g | T26 | planned |
| Remove repo | Dialog | ConfirmDialog | A21h | T26 | planned |
| Repo row actions (New agent here, …) | Shown on row hover | Always visible in the table row | A84 | T26 | planned |
| Repo tabs (Branches / Tags / Workspaces) | Hand-rolled tabs | MUI `Tabs` | A15 | T26 | planned |
| Artifact `Delete…` | Visible button | Pane header `⋯` after a divider | navigation.md | T27 | planned |
| Delete artifact | Dialog | ConfirmDialog | A21x | T27 | planned |
| Artifact comments margin on compact/phone | Beside the content (squeezed) | Below the content behind a "Comments (n)" button | layout.md › Breakpoints (Compact) | T28 | planned |
| New comment on a selection | Custom `role=dialog` | Popover (desktop), bottom sheet (phone) | A21y | T28 | planned |
| Image Fit / 100% | Two buttons | SegmentedControl | A66 | T28 | planned |
| Wiki top bar `Graph`, `Check` | Visible buttons | Top bar `⋯` | navigation.md › Action priority (Wiki top bar) | T29 | planned |
| Wiki phone mode switcher | Custom switcher | MUI `Tabs` | A15 | T29 | planned |
| Wiki search syntax help | Popover | Popover (desktop), bottom sheet (phone) | disclosure.md › Rules 8 | T29 | planned |
| Wiki page `Move…`, `Delete…` | Visible buttons | Pane header `⋯` | navigation.md | T30 | planned |
| Move wiki page | Dialog | Inline panel under the page header | A22a | T30 | planned |
| Delete wiki page | Dialog | ConfirmDialog with a busy state | A21z | T30 | planned |
| Wiki project | Dialog | Inline editor on the project chip | A22c | T30 | planned |
| Discard unsaved wiki edits | `window.confirm` | ConfirmDialog "Discard changes?" (also on section and mode change) | A22d, A26 | T30 | planned |
| Wiki editor preview (phone) | Side by side / toggle | Tabs Edit / Preview | layout.md | T30 | planned |
| Stats cost explanation | `title` "Estimated at API rates" | Visible text | A81 | T31 | planned |
| Language and share percentages | Tooltips | Visible text | A81 | T31 | planned |
| Settings › Appearance | (new) | First settings group | color-and-theming.md | T3 | done |
| Reviewer profile editor | Dialog | Pane view in Settings › Reviews | A21t | T32 | done |
| Delete / reset profile | Dialog | ConfirmDialog | A21u | T32 | done |
| Set token | Dialog | Inline editor in the host row | A21s | T32 | done |
| Default owners: remove (×) | Icon button beside each owner | Chip with × on each owner; the toast after a removal has Undo (`restoreOwner`) | Owners and hosts lists are chips that can be removed and undone (tasks-impl T32) | T32 | done |
| Remove a host (×) | Icon button only | Same icon button; the toast after a removal has Undo (`restoreHost`), and the host comes back with its forge | Removing a host is reversible from the toast (tasks-impl T32) | T32 | done |
| Remove a saved token | Immediate | `ConfirmDialog` with a danger verb; Cancel keeps the token | A destructive action asks first (tasks-impl T32) | T32 | done |
| Add host form | Fields always open under the table | `Add host…` opens an `InlinePanel`; Enter submits, Esc cancels | A form opens from a button ending in `…` (terminology.md) | T32 | done |
| New reviewer profile button | `New profile` | `Add profile…` | Verb-first, `…` when it opens a form (terminology.md) | T32 | done |
| Reset to defaults (disabled) | Disabled with no reason | Disabled with a visible reason (`DisabledReason`) | Disabled controls say why (components.md) | T32 | done |
| Reviewer profile description | `title` tooltip on the name | Description visible under the name in the table | Tooltips never hold the only copy of a fact (tasks-impl T32) | T32 | done |
| Settings group marking | `aria-current` on a button | `aria-selected` on an option of a `List` | Selection is `aria-selected` in lists (A19) | T32 | done |
| Gh sign-in command (GitHub help) | Command inline in the paragraph | Plain sentence; the command sits in a `Details` disclosure | Plain words, command in Details (A106) | T32 | done |
| Config file path (Reviews, Repos help) | `title` tooltip on "from config.toml" | Path shown as visible monospace text after "from config.toml" | Tooltips never hold the only copy (A81); touch and keyboard users read it | T32 | done |
| Add / edit endpoint, Add model | Dialogs | Inline panels in their tables | A21q, A21r | T33 | planned |
| Agent role editor | Dialog | Pane view in Settings › Agent roles | A21v | T34 | planned |
| Remove / reset role | Dialog | ConfirmDialog | A21w | T34 | planned |
| Remove / cancel environment, Rotate the CA | Dialogs ("Keep" button; CA in primary style) | ConfirmDialogs (`Cancel`; danger verb) | A21o, A21p, A24, A100 | T34 | planned |
| Keyboard shortcuts help | (none; review shortcuts undiscoverable) | `?` panel and Settings › About › `Keyboard shortcuts…` | A12, A13 | T14, T34 | done (T14: `?` panel); planned (T34: Settings › About entry) |
| List column width | Fixed 300/220px | Resizable (`ws.layout.listWidth.<section>`), still collapsible with Mod+B | layout.md › Resizable panels | T13 | planned |
| Pane header tags on phone | Tags row under the title in the pane header | Hidden in the phone `PaneHeader` (one line: Back, title, primary, ⋯); the pane's `Details` disclosure keeps the tags | layout.md › Pane anatomy; kit `.pane-header__sub` hidden at 720px; navigation.md rule 4 | T5 | done |

## Removed (decorations and duplicates only)

| What | Where | Why it can go | Where the information is now | Task | Status |
|---|---|---|---|---|---|
| "Refreshing" spinner next to the Agents actions | AgentsActions.tsx:14 | Background polling (every 4 s) shows nothing (feedback.md › Loading; A45) | The list itself updates; polling failures show a banner | T15 | planned |
| Text glyphs used as icons (▸ ▾ ▴ ⋯ ● ○ ◌ ✕ × ↳ ◆ ▣ ⌂ ◎ ▤ ▢) | many | Replaced by `ui/icons.tsx` components with words next to them (A77–A79) | Same controls, with icons and text | T4, T15–T34 | planned |
| Hand-drawn SVG chevron and the MUI `SvgIcon` back arrow | EntryPane.tsx:89, App.tsx:48 | Replaced by `ChevronDownIcon`, `ArrowLeftIcon` | Same buttons | T13, T16 | planned |
| `title=` tooltips (72) | many | Tooltips never hold the only copy (A81); names move to `aria-label` + Tooltip or to visible text | Visible text, `IconButton` labels | T15–T34 | planned |
| Legacy colour aliases (`--bg`, `--panel`, …) and `src/theme.ts` hard-coded palette | tokens.css alias block, theme.ts | Replaced by the semantic tokens and the MUI theme built from them | `tokens.css`, `styles/muiTheme.ts` | T2, T35 | planned |
| The shell's fallback back bar | App.tsx / ShellBackBar.tsx | Every pane has a `PaneHeader` with Back on phone | Pane header | T35 | planned |
| `features/agents/StatusDot.tsx` | agents | Moved to `ui/StatusDot.tsx` (grows online/offline/stale) | `ui/StatusDot.tsx` | T11, T35 | planned |
| `features/repos/SearchBox.tsx` | repos | Replaced by `ui/SearchField.tsx` | `ui/SearchField.tsx` | T26 | planned |

## Renamed (no move)

The renames table in [terminology.md](../../ui/terminology.md#renames-this-implies)
applies in full. The owning tasks: "All workspaces"/"No workspaces yet"/
"Waiting" → T15; "Rename workspace", "Open...", "Open in Editor", "old
environment" → T16; "New shell workspace"/"Open shell" → T19; "Restore
stopped (this machine)" → T15; "N waiting for you" → T13; "Event" → T23;
"Open on GitHub" → T21, T23; "Restart" → T33, T34; Models › "Roles" → T33;
"Keep" → T34; "Run code on {env}?" → T24; "Reload"/"Refresh" after errors
→ T25, T27; "Loading..." → T27, T29; "Open Stats" → T31.
