# PR 3: what moves and what is removed

Principle 1 of [docs/ui](../../ui/principles.md) is "no feature loss".
Every row here is an input, output or control that PR 3 moves to another
place, or a decoration it removes, with the reason and where it is now.
Nothing that does something is removed. Each task of
[tasks-impl.md](tasks-impl.md) sets **Status** to `done` for its rows (and
adds a row for anything it moves that is not listed). Ids are
[audit](../../ui/audit.md) findings; screen ids are in
[mockups/index.html](../../ui/mockups/index.html).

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
| Section actions on phone (New agent, Add repo, …) | Top bar | Top bar on list screens; pane header `⋯` on detail screens | navigation.md › Sections | T5, T13 | done |
| Rail shortcut hint | `title="Agents (⌘1)"` | Tooltip with `Kbd` (⌘ on macOS, Ctrl elsewhere) and the `?` shortcuts panel | iconography.md › Rules 2; A10–A13 | T14 | done |
| Sidebar toggle shortcut hint | `title` "(⌘B)" | IconButton tooltip with `Kbd` | same | T14 | done |
| Agent: `Detach`, `Rename…`, `Hide`/`Unhide`, `Stop runner`, `Remove…` | Visible buttons / phone menu (disagreeing, A20) | Pane header `⋯` (Remove last after a divider) | navigation.md › Action priority per pane | T16 | done (T16 Part A) |
| Agent: Open in editor / Open folder / Open terminal | "Open..." text menu with a hand-drawn chevron | `Open ▾` MenuButton, visible on wide | navigation.md; terminology renames | T16 | done (T16 Part A) |
| Agent details facts | ▴/▾ toggle (desktop) and a `Details` button (phone) | `Details` disclosure (remembered, `ws.agentDetailsExpanded`), resizable against the conversation | disclosure.md › Collapsibles that already exist; A29, A86 | T16 | done (T16 Part B: `ui/SplitPane`, horizontal splitter `ws.layout.agentDetailsHeight`; phone expands with no splitter) |
| "old environment" explanation | Chip `title` tooltip | Chip text "Started before the daemon" + the explanation in the Details facts | Tooltips never hold the only copy (A81) | T16 | done (chip text T16 Part A; the explanation is visible text in the Details facts, T16 Part B) |
| Agent view switch | ToggleButtonGroup | `Tabs` (Conversation, Terminal, Shell) | A15 | T16 | done (T16 Part A) |
| Rename agent | Dialog | Inline editor on the pane title (`Rename…` in `⋯`) | disclosure.md mapping A21c | T16 | done (T16 Part A) |
| Remove agent | Dialog | ConfirmDialog (stays open until the result) | A21d, A22 | T16 | done (T16 Part A) |
| Agent header model text | Title-row span with a `title` tooltip (endpoint, alias) | `Tag` in the header tags, tooltip on the Tag | A81 | T16 | done (T16 Part A) |
| Agent project tag | Facts under Details | Header tags (ProjectTag) | navigation.md › Action priority per pane | T16 | done (T16 Part A) |
| Rename helper "The directory stays …" | Dialog helper text | Caption under the inline editor | A21c | T16 | done (T16 Part A) |
| Stop and Hide success toasts | Emitted inside the `stopAgent` and `setEntryHidden` thunks | Emitted by the pane, so Stop carries Resume and Hide carries Undo; errors stay in the thunks | A22 | T16 | done (T16 Part A) |
| Remove dialog wording | "Remove … workspaces it started?", "Remove 4 workspaces" | "Remove … agents it started?", "Remove 4 agents" | terminology.md | T16 | done (T16 Part A) |
| Runner Stop button | "Stop" in the header | "Stop runner" in `⋯` (disabled with its reason) | A20, A48 | T16 | done (T16 Part A) |
| Disabled reasons on agent actions | `title` attribute | Visible reason in the tooltip and `aria-describedby`; one DisabledReason line for offline environments | A48 | T16 | done (T16 Part A) |
| Phone agent status label | Hidden on phones | Status word always shown | A86 | T16 | done (T16 Part A) |
| Paste into the terminal (fallback) | Dialog | Inline panel above the terminal (its submit is `Send`, not `Paste`: the toolbar already has a `Paste` button, so the two would share a name) | A21e | T18 | done |
| Terminal text | Dialog | Drawer (wide) | A21f | T18 | done |
| New agent, New shell | Dialogs | Drawers (draft kept, dirty guard) | A21a, A21b | T19 | done |
| "Starting…" on the Start agent button | Text | Button `loading` spinner; label stays "Start agent" | A21b | T19 | done |
| Reviews ↓ from the last active row into an open Dismissed group | ReviewsList.tsx arrow keys (one list) | Active and Dismissed are two separate lists, each with its own ↑/↓ navigation; Tab moves between them. Dismissed rows are reached by Tab or click | A12 (keyboard hint kept) | T20 | done, deviation accepted by the orchestrator (shared List primitive unchanged) |
| Watched repos | Top-bar button + dialog | Reviews top bar `⋯` › `Watched repos…` → Drawer | navigation.md (Reviews top bar); A21l | T20 | done |
| Reviews `Dismissed` group (open or collapsed) | Session state only (`dismissedOpen`) | `Disclosure` `reviews-dismissed`, remembered in `ws.disclosure.reviews-dismissed` | Disclosure (disclosure.md) | T20 | done |
| Reply send failure | Error toast (`noticeShown`) | Inline `Alert` under the reply box; the typed text is kept | A92; feedback.md › Toasts | T18 | done |
| Attach (reply box and new agent prompt) | Text button "Attach" | Icon button "Attach a file"; chip removal is an icon button | iconography.md; components.md › IconButton | T18 | done |
| Terminal colours | Fixed hex theme in `registry.ts` | `--color-terminal-*` and `--font-mono` tokens, re-applied on theme change | A58 | T18 | done |
| Reply box hint | Only in the placeholder | Visible hint: "Enter to send · Shift+Enter for a new line" (desktop), "Enter adds a line" (phone) | A86 | T18 | done |
| Terminal tab when not attached | Placeholder text, no action ("The agent is stopped. Resume attaches to it…") | `EmptyState` "Not attached" with `Attach` (`Resume` when stopped); offline reason linked to it with `aria-describedby` | A21, A30, A48; conversation.html#terminal-detached | T18 | done |
| PR: `Review with options…`, `Dismiss`/`Restore`, `Open agent` | Visible header buttons | Pane header `⋯` | navigation.md › Action priority | T21 | done |
| Start review (edit before starting) | Dialog | Drawer | A21i | T21 | done |
| Remove review agent | Dialog | ConfirmDialog | A21m | T21 | done |
| Review tabs (Findings / Description / Review agent) | Hand-rolled tabs | MUI `Tabs` | A15 | T21 | done |
| GhAlert, out-of-date strip | Inline alerts/strip | Banners, command in a Details disclosure; strip has `Review again` | A106 | T21 | done |
| Review agent card toggle | Hand-rolled `⌄` button beside the name | `Disclosure` (level card) for the result and reply; Open agent and Remove stay in the card header | disclosure.md | T21 | done |
| Older reviews menu | Text link button | `MenuButton` "older reviews (n)" | A66 | T21 | done |
| Dismiss a pull request | No toast, no undo | Toast "Dismissed {repo}#{n}" with Undo (restores the PR) | A25 | T21 | done |
| Review, while a review runs | Button hidden | Disabled `Review` with its reason shown under the header | A49 | T21 | done |
| Remove review agent, while it is busy | Disabled, no reason | Disabled with the reason under the card header | A49 | T21 | done |
| "Ask Claude" explanation | `title` tooltip on the button | Visible sentence under the header tags | A81 | T21 | done |
| Pull request URL on the `owner/repo#n` chip | `title` tooltip | Chip still opens the PR; the URL is in the forge link | A81 | T21 | done |
| Merge reasons and checks summary | `title` on the MergeBadge | Visible text beside the badge | A81 | T21 | done |
| "agent removed after finishing" explanation | `title` tooltip | Visible sentence under the card header | A81 | T21 | done |
| Full head SHA on the Start review repo chip | `title` tooltip | Removed: the chip shows the short SHA only (the full SHA was tooltip-only) | A81 | T21 | done |
| "Open {requester} in Agents" hint on the Requested-by chip | `title` tooltip | Removed: the chip still opens the requester's agent; its label names them | A81 | T21 | done |
| "View on GitHub" (posted review link) | Fixed label | "Open on GitHub" or "Open on Forgejo", by the PR's forge | A103 | T21 | done |
| New-commits chip | Title row | Tags row, under the merge badge | layout (header) | T21 | done |
| "Show superseded" filter | One-item `⋯` "More filters" menu | Toggle chip in the filter row | navigation.md rule 5 (a menu with one item is not a menu); A111 | T22 | done |
| Finding "Act again" | One-item menu | Button | same | T22 | done |
| Finding decision | Three buttons | SegmentedControl Comment / Fix / Skip | A66 | T22 | done |
| Post a review, Fix N findings | Dialogs | Drawers (wide); findings stay visible | A21j, A21k | T23 | done |
| Findings: ⋯ overflow on the filter row | One-item `⋯` menu next to Hide decided | Removed: the only item (Show superseded) is its own toggle chip | navigation.md rule 5; A20 | T22 | done |
| Findings: decided state | `✓ Fix sent to …` as a button that opens a one-item menu | Plain status text; Act again is a `Button` beside it | navigation.md rule 5; A20 | T22 | done |
| Findings: Optional band | Hand-rolled toggle button with `aria-expanded` | `Disclosure level="group"`, collapsed by default; its rows mount only when open | disclosure.md; A29 | T22 | done |
| Findings: row keyboard stop | Roving `tabIndex` on each row’s toggle (only the focused row is a tab stop) | Each row header is a tab stop; ↑/↓ move focus between rows as before | `Disclosure` takes no `tabIndex`; keyboard list kept (A16) | T22 | done |
| Findings: loading | Bare `CircularProgress` (no text) | `ListSkeleton` labelled "Loading the report" | feedback.md › Loading; decoration removed | T22 | done |
| Findings: load error | Alert "code: message" | `ErrorState` "Couldn’t load the report" with Retry; code and message under Details | feedback.md › Errors; A37 | T22 | done |
| Findings: empty | Success Alert "No findings from N profiles." | `EmptyState` "No findings" with the same sentence; "No findings match the filters" with Clear filters | feedback.md › Empty states | T22 | done |
| Findings: refresh after a decision | No signal that a decision is being saved | Thin indeterminate `LinearProgress` over the kept findings | feedback.md › Progress | T22 | done |
| Findings: why Comment… / Fix… are disabled | Disabled with no reason | `DisabledReason` line on the footer; both buttons describe it | A49 | T22 | done |
| Loop `Delete…` | Visible button | Pane header `⋯` after a divider | navigation.md | T24 | done |
| Loop form | (pane view already) | Pane view with a sticky footer and a dirty guard | disclosure.md | T24 | done |
| Run details | Dialog | Drawer | A22g | T25 | done |
| Add / edit memory | Dialog | Inline editor in the Memory table | A22h | T25 | done |
| Memory edit Save / Cancel buttons | Dialog buttons | Inline: Ctrl+Enter or leaving the field saves, Esc cancels; Add memory… opens a row at the top | A22h | T25 | done |
| Clear history, Clear memory | Dialogs (plain Dialog, no busy state) | ConfirmDialog: busy while it runs, failure text inside it | A22i, A22j | T25 | done |
| Memory delete | Deleted at once, silently | Toast "Deleted {key}" with Undo (none for a redacted value) | A25, A39 | T25 | done |
| Run details footer Close | Footer button next to the header Close | Header Close only (the Drawer's) | duplicate control | T25 | done |
| History and memory load failures | Muted text | ErrorState with Retry | A41 | T25 | done |
| Run list rows (button with facts inline) | Stacked buttons | DataTable: Run, Status, Started, Duration, Result, Agent | A71, A88 | T25 | done |
| Offline loop group dimmed (`opacity: 0.55` on its rows) | Dimmed rows | Banner with the reason; the status dot is hollow and labelled "Offline" | A70 (decoration) | T24 | done |
| Loop header tag for the ID and environment | `muted` span and EnvBadge | Tag in the header tags | A70 | T24 | done |
| Repo: `Copy cache path`, `Remove…` | Visible buttons | Pane header `⋯` | navigation.md | T26 | done |
| Add repo | Dialog | Inline panel at the top of the Repos list | A21g | T26 | done |
| Remove repo | Dialog | ConfirmDialog | A21h | T26 | done |
| Repo row actions (New agent here, …) | Shown on row hover | Always visible in the table row | A84 | T26 | done |
| Repo tabs (Branches / Tags / Workspaces) | Hand-rolled tabs | MUI `Tabs` | A15 | T26 | done |
| Artifact `Delete…` | Visible button | Pane header `⋯` after a divider | navigation.md | T27 | done |
| Delete artifact | Dialog | ConfirmDialog (busy; failure stays in the dialog) | A21x | T27 | done |
| Comment on the whole artifact | Button in the viewer's margin (or below it on image and text) | Pane header primary action (only on the latest revision) | navigation.md › Action priority per pane | T27 | done |
| Copy reference | Button in the pane | Pane header action; says "Copied" for 2 s | navigation.md › Action priority per pane | T27 | done |
| Revision picker | Native `<select>` | MUI select with the label "Revision", in the pane header | FormField rule (A67) | T27 | done |
| Artifact search | Native `<input type="search">` | `ui/SearchField` (debounced, `/` focuses it) | A67 | T27 | done |
| Kind filter chips | Hand-rolled `<button aria-pressed>` chips | `ui/ChipButton pressed` with kind icons | A65 | T27 | done |
| Artifact rows | Hand-rolled `<button>` rows | `ui/List` rows (listbox, arrow keys) with the kind icon | List and Tree; A68 | T27 | done |
| Paste to upload an image | Window-wide `paste` listener, any screen | Only while focus is inside the artifact list | A98 | T27 | done |
| Upload failure | Toast only | Inline `Alert` above the list (the toast stays) | A41 | T27 | done |
| List load failure | Inline text with `role=status` | `ErrorState` with Retry; raw message in Details | A41, A93 | T27 | done |
| Empty artifact list | Plain text | `EmptyState` "No artifacts yet" with `Upload…`; "No artifacts match" | A47 | T27 | done |
| Repo: `New agent…`, `New shell…`, `Fetch` on a phone | Visible buttons | Pane header `⋯` (primary `New agent…` stays visible) | navigation.md › Action priority per pane | T26 | done |
| Repo: `Fetch all` on a phone | Top bar button | Top bar `⋯` | navigation.md (Reviews and Repos top bars) | T26 | done |
| Repo URL click (copies the cache path, hint in `title`) | Upstream text button | Visible URL text; the cache path has a visible `Copy` and `⋯` › `Copy cache path` | A81 | T26 | done |
| Artifact comments margin on compact/phone | Beside the content (squeezed) | Below the content behind a "Comments (n)" button | layout.md › Breakpoints (Compact) | T28 | done |
| Agents: `Restore stopped agents`, `New shell…` on a phone | Second row of visible buttons | Top bar `⋯` (primary `New agent…` stays visible) | layout.md › Phone (one header row); navigation.md | T38 | done |
| Agents: filter bar | Between the Needs input group and All agents | Above Needs input (a filter applies to the whole list) | disclosure.md | T38 | done |
| Reviews list row: merge tags, checks, age | Right of the title (`trailing`, `meta`) | Second line of the row, after the title (the title never disappears in a narrow column) | typography-spacing.md › Lists | T38 | done |
| Post review: `Ctrl Enter` hint on a phone or touch screen | Key caps inside the button | Hidden on a coarse pointer (kept on desktop) | accessibility.md | T38 | done |
| New comment on a selection | Custom `role=dialog` | Popover (desktop), bottom sheet (phone) | A21y | T28 | done |
| Image Fit / 100% | Two buttons | SegmentedControl | A66 | T28 | done |
| Wiki top bar `Graph`, `Check` | Visible buttons | Top bar `⋯` | navigation.md › Action priority (Wiki top bar) | T29 | done |
| Wiki phone mode switcher | Custom switcher | MUI `Tabs` (phone only, `fullWidth`) | A15 | T29 | done |
| Wiki search syntax help | Popover | Popover (desktop), bottom sheet (phone) | disclosure.md › Rules 8 | T29 | done |
| Wiki scope glyphs `◆ ▣ ⌂ ◎` (WikiList) | Text glyphs before each scope name | Kit icons (`RepoIcon` and the others) with the kind word | A91 | T29 | done |
| Wiki scope status text (`stale`, `unreachable`) | Plain text after the name | `Tag` (warning and danger tones) | A91 | T29 | done |
| Wiki workspace picker | Native `<select>` | MUI `TextField select` labelled "Workspace" | FormField rule | T29 | done |
| Wiki search input | Plain text field | MUI `TextField type="search"`, not `SearchField` (its debounce drops keys typed fast before a submit) | FormField rule | T29 | done |
| Wiki search "Searching..." and graph/check/tree/page "Loading..." texts | Text | `Spinner` or `ListSkeleton` | A45 | T29 | done |
| Wiki tree `▸ ▾` toggle buttons | Separate toggle buttons | Tree chevron (`Tree` primitive); folders open and close on ← → and the chevron | components.md › List and Tree | T29 | done |
| Wiki graph depth native `<select>` | Native select | MUI `TextField select` labelled "Depth" | FormField rule | T29 | done |
| Wiki graph `Graph of` (whole wiki or page) | Not present as a control | MUI select; choosing "Whole wiki" clears the root | wiki.html#wiki-graph (added) | T29 | done |
| Wiki graph node shape by scope | Colour only | Circle, square, triangle, diamond; missing dashed | A91 | T29 | done |
| Wiki graph page list | Not present | Text list of pages with scope and link count (added) | A97 | T29 | done |
| Wiki check results | Two plain lists | `DataTable` per result | components.md › DataTable | T29 | done |
| Wiki page `Move…`, `Delete…` | Visible buttons | Pane header `⋯` | navigation.md | T30 | done |
| Move wiki page | Dialog | Inline panel under the page header | A22a | T30 | done |
| Delete wiki page | Dialog | ConfirmDialog with a busy state | A21z | T30 | done |
| Wiki project | Dialog | Inline editor on the project chip | A22c | T30 | done |
| Discard unsaved wiki edits | `window.confirm` | ConfirmDialog "Discard changes?" on Cancel, and on a section, mode, scope or page change (the store guard holds it) | A22d, A26 | T30 | done |
| Wiki editor preview (phone) | Side by side / toggle | Tabs Edit / Preview | layout.md | T30 | done |
| Stats cost explanation | `title` "Estimated at API rates" | Status bar cost reads "$17.70 (est.)"; the note "Estimated at API rates." is visible under the Usage card | A81 | T31 | done |
| Language and share percentages | Tooltips (`title` on the share bar) | The percentage is visible text beside the share bar | A81 | T31 | done |
| Wiki project name suggestions | Autocomplete in the dialog | "Use {name}" choices in the inline editor | A22c | T30 | done |
| Wiki edit conflict dialog | Reload or Overwrite, no way out | Blocking dialog with Keep editing (default focus), Reload, Overwrite | A22b, A27 | T30 | done |
| Wiki save result | Silent: the view left edit mode | SaveStatus "Saved" on the Save line; Save shows loading | A39 | T30 | done |
| Wiki open-disabled reason | `title` tooltip on Open | Visible DisabledReason line under the row | feedback.md › Disabled states | T30 | done |
| Mermaid diagram text | `alt` "Diagram" | `alt` from the first line, caption, Show source disclosure | A97 | T30 | done |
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
| Add / edit endpoint, Add model | Dialogs | Inline panels in their tables | A21q, A21r | T33 | done |
| Remove endpoint, Remove model | Removed at once, no confirm | ConfirmDialog (danger `Remove`, `Cancel`); stays open with ws's error | A25 | T33 | done |
| Agent role editor | Dialog | Pane view in Settings › Agent roles | A21v | T34 | done |
| New role; Add environment (renamed to `Add role…`, `Add environment…`; the role editor's Cancel asks before discarding edits) | Buttons "New role", "Add environment" | `Add role…` in the pane header; `Add environment…` under the list | terminology.md (…), A21v | T34 | done |
| Remove / reset role | Dialog | ConfirmDialog | A21w | T34 | done |
| Remove / cancel environment, Rotate the CA | Dialogs ("Keep" button; CA in primary style) | ConfirmDialogs (`Cancel`; danger verb) | A21o, A21p, A24, A100 | T34 | done |
| Keyboard shortcuts help | (none; review shortcuts undiscoverable) | `?` panel and Settings › About › `Keyboard shortcuts…` | A12, A13 | T14, T34 | done |
| List column width | Fixed 300/220px | Resizable (`ws.layout.listWidth`, one width for every section), still collapsible with Mod+B | layout.md › Resizable panels | T13 | done |
| Pane header tags on phone | Tags row under the title in the pane header | Hidden in the phone `PaneHeader` (one line: Back, title, primary, ⋯); the pane's `Details` disclosure keeps the tags | layout.md › Pane anatomy; kit `.pane-header__sub` hidden at 720px; navigation.md rule 4 | T5 | done |
| Needs-input "Waiting for you." `Alert` with Terminal, at the end of the column | `ConversationView.tsx` (last item of the column) | Top `Banner` "{name} needs input." with `Attach` (opens the terminal); the permission-prompt sentence stays in the banner | conversation-needs-input; A86 | T17 | done |
| Read error `Alert`, at the top of the column | `ConversationView.tsx` | `ErrorState` "Couldn't load the conversation" with Retry and Details; Terminal stays in its body. With rows shown, a `Banner` with Terminal | conversation-states; A20 | T17 | done |
| Loading `CircularProgress` (20 px) | `ConversationView.tsx` | `Spinner` "Loading conversation" (the one spinner size for loading) | A45 | T17 | done |
| Tool row and Thinking `<details>` | `ConversationView.tsx` rows | `Disclosure level="row"` (keyboard operable, `aria-expanded`), not remembered | A29 | T17 | done |
| "+n more" `Button` in the artifacts and wiki strips | `ConversationArtifacts.tsx`, `ConversationWiki.tsx` | `ChipButton` that expands the strip in place (every chip stays reachable on phone) | A86; chips in conversation-view | T17 | done |
| Artifact chip tooltip (`title=` attribute) | `ConversationArtifacts.tsx`, `ConversationWiki.tsx` | MUI `Tooltip` on the chip (artifacts and wiki pages: what the conversation did, revisions) | no `title=` (Top rule 4) | T17 | done |
| Artifact and wiki chips as links and buttons with text glyphs (`▣ ▤ ▢`) | `ConversationArtifacts.tsx`, `ArtifactRef.tsx`, `WikiRef.tsx`, `ConversationWiki.tsx` | `ChipButton` with the kit kind and wiki icons; the accessible name is "Open artifact {name}" | A78 | T17 | done |
| Unresolved artifact reference shows its raw `@artifact:<id>` text | `ArtifactRef.tsx` | "Artifact not found" (the chip still refetches the list and opens the artifact) | A94 (no ids in names); the id is not a name anyone reads | T17 | done |
| Wiki chip named by its raw `@wiki:` reference (`@wiki:wp-<id>` or `@wiki:<scope>/<path>`) | `WikiRef.tsx` | Chip named "Open wiki page {title}" from the page the store has read; an unknown reference shows "Wiki page not found" (the chip still opens the page) | A94 (no ids in names); chip names are human (tasks-impl T17) | T17 | done |

## Removed (decorations and duplicates only)

| What | Where | Why it can go | Where the information is now | Task | Status |
|---|---|---|---|---|---|
| Checking spinner next to the Reviews status | ReviewsActions.tsx (CircularProgress beside the status text) | The spinner is the Check now button's `loading` state, and the status reads "Checking…" | Check now (busy, disabled) and the status text | T20 | done |
| "Refreshing" spinner next to the Agents actions | AgentsActions.tsx:14 | Background polling (every 4 s) shows nothing (feedback.md › Loading; A45) | The list itself updates; polling failures show a banner | T15 | done |
| Row dimming by opacity (`li[data-hidden]`, `.item[data-dimmed]`) | Sidebar.module.css | Hidden, offline and stale agents are muted text with a `hidden`, `offline` or `stale` tag (A57) | The same rows, with the state in words | T15 | done |
| Show hidden switch (MUI `Switch`) and the native Status select | FilterBar.tsx | Same toggle as a pressed chip, `Show hidden (n)`; Status is a MUI select (not native) | Same controls | T15 | done |
| Environment dots `●` `○` `◌` and the `↳` glyph in agent rows | EnvFilter.tsx, EntryRow.tsx | `StatusDot` with the status word; "Started by …" with `ArrowReturnIcon` | Same information, with words | T15 | done |
| Text glyphs used as icons (▸ ▾ ▴ ⋯ ● ○ ◌ ✕ × ↳ ◆ ▣ ⌂ ◎ ▤ ▢) | many | Replaced by `ui/icons.tsx` components with words next to them (A77–A79) | Same controls, with icons and text | T4, T15–T34 | done |
| Hand-drawn SVG chevron and the MUI `SvgIcon` back arrow | EntryPane.tsx:89, App.tsx:48 | Replaced by `ChevronDownIcon`, `ArrowLeftIcon` | Same buttons | T13, T16 | done |
| `title=` tooltips (72) | many | Tooltips never hold the only copy (A81); names move to `aria-label` + Tooltip or to visible text | Visible text, `IconButton` labels | T15–T34 | done |
| Legacy colour aliases (`--bg`, `--panel`, …) and `src/theme.ts` hard-coded palette | tokens.css alias block, theme.ts | Replaced by the semantic tokens and the MUI theme built from them | `tokens.css`, `styles/muiTheme.ts` | T2, T35 | done |
| The shell's fallback back bar | App.tsx / ShellBackBar.tsx | Every pane has a `PaneHeader` with Back on phone | Pane header | T35 | done |
| Plain section titles (`h1`) in Settings groups, the Stats window title and updated line, and the Wiki view title | `h1` per group, Stats' header block, Wiki's title row | `PaneHeader` in every detail pane (Back on phone); Stats' updated line is its status | Pane header | T35 | done |
| `features/agents/StatusDot.tsx` | agents | Moved to `ui/StatusDot.tsx` (grows online/offline/stale) | `ui/StatusDot.tsx` | T11, T35 | done |
| `features/repos/SearchBox.tsx` | repos | Replaced by `ui/SearchField.tsx` | `ui/SearchField.tsx` | T26 | done |
| Stats `title` tooltips on the token-kind segments, the disk path and the status bar cost | StatsPane cards, StatsBar.tsx | Each value is already visible text: the token list gives every kind's count and share, the disk path is shown, the cost reads "(est.)" | Token kinds list, card text, status bar (A81) | T31 | done |
| Stats "Loading…" line on first load | StatsPane.tsx | First load shows a skeleton in each card (feedback.md › Loading; A45) | Skeleton cards, then the values | T31 | done |

## Renamed (no move)

The renames table in [terminology.md](../../ui/terminology.md#renames-this-implies)
applies in full. The owning tasks: "All workspaces"/"No workspaces yet"/
"Waiting" → T15; "Nothing in the conversation yet." → "No messages yet" and the conversation's "Waiting for you." → "{name} needs input." → T17; "Rename workspace", "Open...", "Open in Editor", "old
environment" → T16; "New shell workspace"/"Open shell" → T19; "Restore
stopped (this machine)" → T15; "N waiting for you" → T13; "Event" → T23;
"Open on GitHub" → T21, T23; "Restart" → T33, T34; Models › "Roles" → T33;
"Keep" → T34; "Run code on {env}?" → T24; "Reload"/"Refresh" after errors
→ T25, T27; "Loading..." → T27, T29; "Open Stats" → T31; Artifacts "Upload" → "Upload…", "det." → "detached" → T27.
