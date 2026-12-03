# Audit A: agents, conversation, terminals, create, ui, rail, environments, web, transport, App/main/platform

Paths are relative to `desktop/src/`. Facts only, from reading the code. Line numbers in `file:line` form were checked against the files on 2026-12-02; a bare number in parentheses after a file name may be off for Rail.tsx, TerminalTools.tsx and the features/create files, so search for the quoted text if it does not match.

features/environments has NO .tsx/.css (only environments.ts, environmentsSlice.ts, useEnvironmentsPolling.ts); its UI is in features/settings (out of slice) and EnvFilter/EnvBadge/ScopeBadges/EnvironmentField here.

## 1. Inventory

### 1.1 Screens / panes / lists / cards (shell)
- App shell: App.tsx:218-266. topBar header (App.tsx:220, App.module.css:8) = SidebarToggle + brand "Workspaces" (App.tsx:222) + waiting badge `N waiting for you` (App.tsx:223) + per-section actions. Then Warnings Alert (App.tsx:227), body = Rail + aside.sidebar (list) + main (pane). StatsBar footer (App.tsx:243).
- Phone (<=720px): list/detail "narrow pane" navigation. data-narrow-pane=list|detail (App.tsx:219,228; uiSlice.ts:40). In detail mode topBar is hidden (App.module.css:164) and a backBar with MUI `Back` text button + ArrowBackIcon inline SVG + `N waiting` badge shows (App.tsx:234-239; App.module.css:168-175).
- Rail (features/rail/Rail.tsx:118): `<nav aria-label="Sections">`, 8 hand-rolled `<button>` items (agents, repos, reviews, loops, artifacts, wiki, stats, settings) with inline SVG icons (Rail.tsx:8-81), labels (175-184), badges (Agents = needs-input count; Reviews = to-review count, Rail.tsx:112-116). Left 72px column desktop (Rail.module.css:2); bottom bar on phone with labels hidden (Rail.module.css:88-129). Settings pinned bottom via spacer (Rail.tsx:101,159-160).
- Agents list = Sidebar (features/agents/Sidebar.tsx:148) `<nav aria-label="Workspaces">`:
  - "Needs input" group (Sidebar.tsx:179-198, h2 + count), only when attention.length>0.
  - FilterBar (FilterBar.tsx:24): MUI TextField search, native-select TextField "Status", Switch "Show hidden (N)"; EnvFilter chip row (EnvFilter.tsx:39) only when >=1 enrolled env.
  - "All workspaces" group with count (Sidebar.tsx:214-224): TreeList (Sidebar.tsx:50) of TreeItem (74): hand-rolled disclosure `<button>` with ▸ caret (85-96) + EntryRow `<button>` (EntryRow.tsx:56-100): StatusDot, name, EnvBadge(s) env/offline/stale, age, summary line (parent label "↳ x · " / "from env · "; loop attention prefix "Blocked · "/"Needs attention · "), model label, StepProgress bar.
  - Rows dimmed: hidden 0.78 (Sidebar.module.css:186), context-only (ancestor kept by filter) 0.55 (190), offline/stale 0.6 (210). Depth >5 loses indent (Sidebar.tsx:53, css:181).
- Agents detail = EntryPane (EntryPane.tsx:156) `<section aria-label=name>`: header (title row, h1, model, StatusDot, EnvBadge, "old environment" Chip, action buttons) ; collapsible details panel `.details` (max-height 40vh scroll, EntryPane.module.css:115) containing: facts (path button/mono path, notes, session id, endpoint, Chips for step/usage/repos/parent/loop/hidden/reviewing/attention, ScopeBadges, detail text, `<details>` "Task", result block, link chips), ProjectTag (features/wiki, out of slice, EntryPane.tsx:606), RootProgress, ChildrenCard, RunCard. Then view body: ConversationView+ReplyBox | TerminalView(+ReplyBox) | shell TerminalView | placeholder text (EntryPane.tsx:617-648).
- ChildrenCard (ChildrenCard.tsx:52): collapsible card "Started from this workspace  N · removed with it" (hand-rolled `<button>` toggle with ▾/▸, line 62-67); starts expanded when <=3 children (15,55); rows with StatusDot, name, EnvBadge, status text, "hidden" chip, progress, Open + Remove (error colour) buttons.
- RunCard (RunCard.tsx:12): card "Run" with `<dl>` Runner/Model/Endpoint/Progress/MCP servers/Session/Exit; only for ws-runner children.
- RootProgress (RootProgress.tsx:10): LinearProgress + "done/total steps" + latest note.
- OrphanShell (App.tsx:65-94): shell terminal with no workspace; header h1 + muted text "shell exited; workspace removed" | "shell" + `Close` button when exited.
- Main empty states (App.tsx:71, 116): "Select a workspace." / "Select a workspace, or start a new agent."
- ConversationView (ConversationView.tsx:180): `role="log" aria-label="Conversation"` scroller; rows: user bubble (aria-label="You" on a div), assistant markdown, `<details>` Thinking, tool `<details>` rows (name + summary; running/done/error left border), notice, warning; Working indicator; Needs-input Alert; "Jump to latest" floating Button.
- ConversationArtifacts strip (ConversationArtifacts.tsx:55) `<nav aria-label="Artifacts in this conversation">`: label + hand-rolled chip `<button>`s (glyph ▣ ▤ ▢) + MUI `+N more` Button; 8 chips desktop / 2 phone (290-291); hidden when empty. ConversationWiki (features/wiki, out of slice) rendered under it (ConversationView.tsx:243).
- ReplyBox (ReplyBox.tsx:23): form w/ multiline TextField + `Send` + AttachmentBar (features/artifacts, out of slice).
- TerminalView (TerminalView.tsx:38) = TerminalTools toolbar (`role=toolbar`, Copy / Paste / Select text) + xterm container.
- Login page (web/LoginPage.tsx:13): `<main>` centered card 360px: 56px icon, h1 "Workspaces", Alert on error, Username/Password TextFields, `Log in` contained fullWidth.
- WebRoot loading (web/WebRoot.tsx:39-45): full-screen centered CircularProgress aria-label "Loading".
- BrowserPushRow (web/BrowserPushRow.tsx:21): Settings > Notifications row "This browser" (uses settings/Row).

### 1.2 Dialogs
| Name | file:line | kind | trigger | dismissal |
|---|---|---|---|---|
| New agent | features/create/NewAgentDialog.tsx:95 | MUI Dialog sm, fullWidth, form | top-bar `New agent` (AgentsActions.tsx:21), ui.dialog==="agent" (also opened from Repos with prefilled specs) | Cancel; backdrop/Esc (blocked while creating, line 95 `onClose={creating ? undefined : close}`); auto-closes on success (agentsSlice.ts:94). NOT fullScreen on phone. |
| New shell workspace | features/create/NewShellDialog.tsx:45 | MUI Dialog sm | top-bar `New shell` (AgentsActions.tsx:18) | Cancel; backdrop/Esc; submit closes immediately (196). Not fullScreen on phone |
| Rename workspace | features/agents/EntryPane.tsx:131 | MUI Dialog xs | `Rename` button/menu item | Cancel; backdrop/Esc; submit closes before result known (127-128) |
| Remove confirm | features/agents/RemoveDialog.tsx:56 | MUI Dialog (default width) | `Remove` in EntryPane (489, 414) and ChildrenCard row (43) | Cancel; backdrop/Esc; Remove closes immediately then dispatches (93-96) |
| Paste into the terminal | features/terminals/TerminalTools.tsx:28 | MUI Dialog sm; fullScreen on phone (123) | Paste button when clipboard read fails (248-252) | Cancel; Send; backdrop/Esc |
| Terminal text | TerminalTools.tsx:83 | MUI Dialog md; fullScreen on phone | `Select text` button, or Copy fallback (244-245) | Close; backdrop/Esc |
- Other dialogs rendered in App.tsx:244-250 are outside slice: AddRepoDialog, WatchedReposDialog, StartReviewDialog, CommentDialog, FixDialog.

### 1.3 Menus / popovers / dropdowns
- `Open...` MUI Menu (desktop) EntryPane.tsx:421-432, anchor button with aria-haspopup, hand-drawn ChevronDown SVG (89-103). Items: Open in Editor, Open folder (hidden on web, 266-268), Open terminal (hidden for remote, 292).
- Phone overflow `More actions` Menu EntryPane.tsx:367-417 (⋯ IconButton): same open items + Detach, Stop, Rename, Hide/Unhide, Remove. Closed by item click/backdrop/Esc.
- Select dropdowns: FilterBar Status (NATIVE select, FilterBar.tsx:49-63); Environment (MUI select, EnvironmentField.tsx:69); Runner/Model/Permission mode/Endpoint (MUI selects, RunnerModelFields.tsx:56-140); Repositories Autocomplete freeSolo multiple (RepoSpecsField.tsx:28).
- No custom (hand-rolled) dropdown menu in slice.

### 1.4 Tooltips
- No MUI `<Tooltip>` anywhere in slice (grep). All tooltips are native `title=` attributes (see 5.3).

### 1.5 Drawers / accordions / collapsibles
- No MUI Drawer/Accordion. Collapsibles: sidebar collapse (ctrl/cmd+B, desktop only; App.module.css:58-65 width 0 + visibility hidden); EntryPane details toggle (IconButton ▴/▾, EntryPane.tsx:337-346; desktop, persisted by detailsPreference.ts; phone uses separate `Details` IconButton, 370-377, not persisted); ChildrenCard toggle (62); Sidebar tree disclosure (85); native `<details>`: Task (EntryPane.tsx:583), Thinking (ConversationView.tsx:159), tool rows (129).

### 1.6 Snackbar / Alert / banner
- Global Snackbar App.tsx:251-265, bottom-left, filled Alert, close X, optional action Button (NoticeButton App.tsx:172). 4000ms (8000 error). Single slot: a new notice replaces the old (uiSlice.ts:115).
- Warnings banner App.tsx:141-169: MUI Alert severity warning under top bar, radius 0 (App.module.css:36-38); joined by " · "; not dismissible.
- Main error Alert (App.tsx:109): agents list failure, with `ws_missing` hint line.
- Inline Alerts: ConversationView.tsx:247 (warning, `Terminal` action), 267 (info "Waiting for you." + `Terminal` action); NewAgentDialog.tsx:109 (claude missing, warning), 135 (error + hint), ScopeField.tsx:165,167 (warnings), NewShellDialog.tsx:59 (info); LoginPage.tsx:35 (error); RunnerModelFields helperText.
- Inline `<p className=note>` EntryPane.tsx:616 (conversation reason for remote agents), `.note` spans at 519-526.
- Web OS notifications (web/push.ts:153 `showInPage`, WebRoot.tsx:18) - browser Notification, not in-app.

### 1.7 Empty states
- Sidebar: "No workspaces yet." (Sidebar.tsx:178, bare `<p>`); "Every workspace is hidden." (133); "No workspaces match the filters." + `Clear filters` button (139-142).
- ConversationView: "Nothing in the conversation yet." (255), "N earlier items aren't shown" (252).
- App Main: 71, 116. EntryPane placeholder (641-647): "This shell runs in another terminal." / "ws is still handing this workspace to its session." / "This directory has no ws state; ws never deletes it." / "The agent is stopped. Resume attaches to it and restarts it." / "The agent is starting."
- ConversationArtifacts: renders nothing when empty (328).

### 1.8 Loading states
- WebRoot spinner (WebRoot.tsx:42, CircularProgress default 40px).
- AgentsActions "Refreshing" CircularProgress 14px (AgentsActions.tsx:14) in top bar (appears on every 4s poll? `agents.loading` is true during fetchEntries; flickers).
- ConversationView initial: CircularProgress 20px "Loading conversation" (ConversationView.tsx:236); working row CircularProgress 12px, no aria-label (262).
- StepProgress determinate LinearProgress 4px (StepProgress.module.css:12).
- Text: "Starting…" on New agent button (NewAgentDialog.tsx:150); "Loading default_scope…" helper (ScopeField.tsx:166). No skeletons anywhere in slice.
- Sidebar before first load: renders nothing (no spinner) until `loaded`.
- RunnerModelFields: no loading indicator while settings null.

### 1.9 Error states
- Agents list error (App.tsx:106-114): only when nothing is selected and no entry; otherwise errors for list polling are not visible.
- createAgent error inline in dialog (NewAgentDialog.tsx:134) w/ hints (32-46).
- Conversation read error: Alert warning (ConversationView.tsx:246).
- Login errors (LoginPage.tsx:6-10, 35).
- BrowserPushRow errors via settings Row `errors` prop (BrowserPushRow.tsx:62) + `role=status` text for test result (83).
- Everything else: error toast via noticeShown.

## 2. Action feedback

| Action | file:line | Success | Failure |
|---|---|---|---|
| New agent | NewAgentDialog.tsx:75; agentsSlice.ts:94-98 | toast success `Started agent in <id>`; dialog closes, entry selected | inline Alert in dialog (+hint); dialog stays |
| New shell | NewShellDialog.tsx:20-43 | dialog closes, terminal selected; NO toast | none inline; terminal open failure -> error toast (terminalsSlice.ts:86) + terminal state exited |
| Restore stopped | AgentsActions.tsx:15; agentsSlice.ts:218-229 | info toast `Restored a, b` / `No stopped agents to restore` | error toast. Button label switches to `Restore stopped (this machine)` when envs enrolled (16). No busy/disabled state while running |
| Stop | EntryPane.tsx:445,385,476; agentsSlice.ts:118 | info toast `Stopped <name>` | error toast (raw message). Button disabled while busy |
| Remove | RemoveDialog.tsx:93; agentsSlice.ts:169 | info toast `Removed <name>` | error toast. Dialog already closed; busy disables buttons |
| Rename | EntryPane.tsx:121-129; agentsSlice.ts:188 | success toast `Renamed to <name>` | error toast; dialog already closed (user loses typed text) |
| Hide/Unhide | EntryPane.tsx:465; agentsSlice.ts:207 | info toast `Hid <name>`/`Unhid <name>` | error toast |
| Attach / Resume | EntryPane.tsx:196-216,328 | terminal appears (no toast) | openTerminal failure -> error toast |
| Detach | EntryPane.tsx:436 | terminal view disappears; no toast (closeTerminal swallows errors, terminalsSlice.ts:70) | none |
| Open in Editor / Open folder | EntryPane.tsx:191-194, 269-290; agentsSlice.ts:148 | nothing (item disabled while opening) | error toast `Couldn't open <name>: ...` |
| Path button (open file manager) | EntryPane.tsx:509-516 | nothing | error toast. Not gated on isWeb (menu items are) |
| Open terminal | EntryPane.tsx:224-235 | Shell tab appears | open error -> toast |
| View toggle | EntryPane.tsx:308-325 | view switches | n/a. Conversation button disabled with reason only in `title` (320) |
| Send reply | ReplyBox.tsx:34-62; terminalsSlice.ts:129-137 | input clears; no toast | error toast; text kept |
| Copy (terminal) | TerminalTools.tsx:35 | success toast `Copied` | falls back to Terminal text dialog silently |
| Paste | TerminalTools.tsx:43 | text inserted; no toast | falls back to Paste dialog |
| Copy URL | TerminalTools.tsx:77 | toast `Copied` | silent on failure (180-182: no else) |
| Open external link (link chips, markdown) | EntryPane.tsx:599; ConversationView.tsx:58; TerminalTools.tsx:90 | nothing | `void api.openExternal` - failure unhandled/silent (App.tsx:177 `.catch(() => undefined)`) |
| Open child / parent chip / reviewing chip | ChildrenCard.tsx:40; EntryPane.tsx:546,574 | navigation | n/a |
| Clear filters | Sidebar.tsx:140 | list resets | n/a |
| Log in | LoginPage.tsx:18-29 | page swaps | inline Alert: Wrong username or password. / Too many attempts. Try again later. / Couldn't reach the server. Button disabled while submitting (no spinner) |
| Browser push Turn on/off/Send a test | BrowserPushRow.tsx:43-56 | state help text swaps; test result `role=status` text `Sent to N devices.` | inline error in row (`Couldn't turn on notifications.` etc.) |
| Snackbar action | App.tsx:172-188 | opens link / selects agent | link failure silent |

Disabled buttons whose reason is title-only or absent:
- Attach/Resume disabled: reason only in `title` (EntryPane.tsx:328, remote.ts:28-34).
- Stop/Rename/Hide/Remove disabled for offline env: reason only in `title` (EntryPane.tsx:384,392,401,410,444,454,462,475,486); menu items on phone too (MenuItem title - not available on touch at all).
- Conversation ToggleButton disabled: only title (EntryPane.tsx:320); paragraph at 616 does show reason for remote agents (only then).
- Open in Editor / Open folder disabled: only title (271,282).
- `Stop` for ws runner on remote: disabled w/ title "Stopping a ws runner on X isn't supported yet" (remote.ts:56).
- Remove button disabled while `busy`: no visible reason.
- New agent `Start agent` disabled for claudeMissing (shown as Alert, OK), promptMissing (helperText "Required for the ws runner", OK), scope.pending ("Loading default_scope…" helper OK), scope.tooMany (helper OK), attachments.busy (reason depends on AttachmentBar; not in slice).
- Rename `Rename` disabled when empty trimmed: no message.
- ReplyBox Send disabled when message empty / disabled (terminal not attached / opening): no reason; TextField itself disabled w/o explanation (ReplyBox.tsx:73,94).
- Paste dialog `Send` disabled when empty (147), TerminalTools `Copy` disabled when no selection (258): no reason.
- `Open` in NewShell: never disabled; can be submitted twice quickly (no guard, 176-199).
- Offline env choice in Environment select: disabled option with reason inline in label (EnvironmentField.tsx:49-61) - good pattern.

## 3. MUI vs hand-rolled

MUI imports per file:
- App.tsx: Alert, Button, Snackbar, SvgIcon (ArrowBackIcon hand-made via SvgIcon, 48-52)
- EntryPane.tsx: Button, Chip, Dialog/Actions/Content/Title, IconButton, Menu, MenuItem, TextField, ToggleButton(+Group), useMediaQuery
- RemoveDialog.tsx: Button, Checkbox, Dialog*, DialogContentText, FormControlLabel
- ChildrenCard.tsx: Button. RunCard.tsx: none. RootProgress: none. StepProgress.tsx: LinearProgress
- Sidebar.tsx: Button. FilterBar.tsx: FormControlLabel, Switch, TextField. AgentsActions.tsx: Button, CircularProgress
- ConversationView.tsx: Alert, Button, CircularProgress. ConversationArtifacts.tsx: Button, useMediaQuery
- ReplyBox.tsx: Button, TextField, useMediaQuery. TerminalTools.tsx: Button, Dialog*, Link, TextField, useMediaQuery
- NewAgentDialog.tsx: Alert, Button, Checkbox, Dialog*, FormControlLabel, TextField. NewShellDialog.tsx: Alert, Button, Dialog*, TextField
- EnvironmentField.tsx: MenuItem, TextField. ScopeField.tsx: Alert, Checkbox, FormControl, FormControlLabel, FormGroup, FormHelperText, FormLabel. RunnerModelFields.tsx: MenuItem, TextField. RepoSpecsField.tsx: Autocomplete, Chip, TextField
- web/LoginPage.tsx: Alert, Button, TextField. web/WebRoot.tsx: CircularProgress. web/BrowserPushRow.tsx: Button, Stack, Typography
- No @mui/icons-material anywhere in slice. No MUI Tooltip, Tabs, Badge, List, Card, Paper, Divider, Skeleton, Drawer, Accordion.
- Rail, SidebarToggle, EnvBadge, EnvFilter, StatusDot, ScopeBadges: no MUI.

Hand-rolled elements:
- `<button>`: Rail items (Rail.tsx:136), SidebarToggle (SidebarToggle.tsx:34), Sidebar disclosure (Sidebar.tsx:85), EntryRow (EntryRow.tsx:64), EnvFilter Chip (EnvFilter.tsx:28), ChildrenCard toggle (ChildrenCard.tsx:62), path link (EntryPane.tsx:509), ConversationArtifacts chip (ConversationArtifacts.tsx:76).
- Chips/badges (5 distinct patterns): MUI `Chip` in EntryPane facts (e.g. 360,529-579) and RepoSpecsField; EnvBadge outlined span (EnvBadge.module.css); EnvFilter pill `<button>` (EnvFilter.module.css:10); ChildrenCard `.chip` "hidden" pill (ChildrenCard.module.css:65); ConversationArtifacts chip button (css:334) and ConversationView `.hintChip` (css:312); App `.badge` pill (App.module.css:23); Rail `.badge` (Rail.module.css:62).
- Status dot StatusDot (own) vs. env dots glyph "●○◌" in EnvFilter (EnvFilter.tsx:12-17) vs. Rail/badge counters.
- Toggle/tab: MUI ToggleButtonGroup for Conversation/Terminal/Shell (EntryPane.tsx:309) - acts as tabs but has no tab/tabpanel roles.
- Disclosure: three different patterns (IconButton ▴▾ EntryPane.tsx:337; hand-rolled button ▾▸ ChildrenCard.tsx:62; hand-rolled ▸ rotating caret Sidebar.tsx:93; native `<details>`).
- Section card: ChildrenCard.module.css:1-6 (radius 10, margin 12px 18px) vs RunCard.module.css:1-7 (radius 8, margin 12px 16px 0): near-duplicates.
- Progress: MUI LinearProgress only.
- Menus: MUI Menu only (no hand-rolled). Sheets: MUI Dialog only.
- Mixed `<h1>` per pane (EntryPane 18px 650; OrphanShell 18px; LoginPage 20px 650).
- Duplicated hand-rolled patterns: custom button reset CSS repeated in Sidebar.module.css:46-59 & 148-158, EnvFilter.module.css, ChildrenCard.module.css:14-27, ConversationArtifacts.module.css:17-34, EntryPane.module.css:41-53, SidebarToggle.module.css, Rail.module.css:13-30. Each re-declares background/border/font/cursor/focus.
- Duplicated inline SVG icon wrappers: Rail.tsx:8 `icon()`, SidebarToggle.tsx:42, EntryPane.tsx:71 EyeOff, 89 ChevronDown, App.tsx:48 SvgIcon.
- Duplicated PHONE_QUERY string "(max-width:720px)": EntryPane.tsx:51, TerminalTools.tsx:10, ReplyBox.tsx:25 (literal), ConversationArtifacts.tsx:58 (literal) + ~12 CSS @media blocks.
- Duplicated phone "min-height: 40px" overrides patched per component (see 6).

## 4. Visual values

### 4.1 Hard-coded colours (outside var(--...))
- features/agents/EnvFilter.module.css:15 `var(--mui-palette-divider, #888)` fallback; :25 `var(--mui-palette-action-selected, rgba(128,128,128,0.25))`. Uses MUI CSS vars, not the app tokens (--border).
- features/agents/EnvBadge.module.css:14 `var(--mui-palette-warning-main, #ed6c02)`; :19 `var(--mui-palette-error-main, #d32f2f)`.
- features/conversation/ConversationView.module.css:86 `#14161c` (code block bg); :161 `var(--status-error, #f85149)` and :205 same -- `--status-error` is NOT defined in index.css (grep), so the fallback #f85149 (== --danger) always applies; :191 `#14161c` (tool output).
- features/terminals/TerminalTools.module.css:5 `#14161c`; :348 `rgba(255,255,255,0.08)`; :376 font stack `"SF Mono", Menlo, Monaco, "Cascadia Mono", monospace` (duplicate of --font-mono). TerminalView.module.css:6 (cat line) `#14161c`.
- features/terminals/registry.ts:47-50 xterm theme `#14161c`, `#d8dbe2` (fg/cursor), `#3a4152` (selection); registry.ts:66 font stack again, fontSize 13, scrollback 5000.
- features/rail/Rail.module.css:73 badge `color:#1a1205`; :337 reviews badge `color:#0b1220`.
- web/*: none (all var()).
- `#14161c` appears 5x (terminal surface; not a token). Terminal fg `#d8dbe2` != --text `#e3e6ec`.
- Named/MUI semantic colours via props: Button color="error" (EntryPane.tsx:484, ChildrenCard.tsx:43, RemoveDialog.tsx:91), Chip color="warning"/"primary" (EntryPane.tsx:553,570,594), LinearProgress color primary/error (StepProgress.tsx:27). Rely on theme.ts.
- Token usage: --bg (Rail), --panel (header/sidebar/cards), --panel-raised (hover, chips), --border, --text, --text-muted, --accent (focus, links), --selected, --status-*. `--danger` unused in slice.

### 4.2 color-mix
- App.module.css:26 badge `color-mix(in srgb, var(--status-needs-input) 18%, transparent)`.
- ConversationView.module.css:37 user bubble `color-mix(in srgb, var(--accent) 22%, var(--panel-raised))`.
- Only 2 usages in slice.

### 4.3 Font sizes (px unless noted; body 14px index.css:35)
- 10: Rail badge (Rail.module.css:74). 0.6875rem (=11px @16 root; but body is 14px, rem relative to html default 16): EnvBadge (:7). 11: Rail label (:282), Sidebar heading (:28), age (:95), modelLabel (:119), caret/chevron (ChildrenCard.module.css:32), chip (:69), StepProgress count (:19), ConversationArtifacts .kind (:360). 12: Sidebar .summary (:113), App .badge (:28) and .muted (:104), EntryPane .meta (:38), .path (:47), RemoveDialog muted (:13), ChildrenCard .muted (:61), RunCard rows (:20), RootProgress note (:11), ConversationView .notice (:198), .hintRow (:308), ConversationArtifacts .label/.chip/.more (:331,346,365), StatusDot label (:32), ToggleButtons phone (EntryPane.module.css:156), TerminalTools .mono (:377), phone `.waiting` (ConversationView.module.css:264). 12.5: markdown code (:79), tool (:137). 0.75rem: EnvFilter chip (:20). 0.8125rem (13px@16): ScopeBadges label (:17), EntryPane .note (:199). 13: EntryPane .intent (:74), .titleModel (:192), ChildrenCard heading/name (:10,56), RunCard head (:12), ConversationView thinking (:117), working (:213), table (:98), RemoveDialog tree (:8). 14: select on <=480px (RunnerModelFields.module.css:10), brand 15 (App.module.css:20), markdown h1-h3 15 (:68), phone title 15 (EntryPane.module.css:147). 18: pane h1 (EntryPane.module.css:23; App.module.css:99). 20: login title (LoginPage.module.css:30).
- Mixed units: rem used in EnvFilter/EnvBadge/ScopeBadges/EntryPane .note (rem) vs px elsewhere.
- Fonts: sans stack index.css:34; mono var(--font-mono) (EntryPane .mono/.path/.titleModel, Sidebar modelLabel, RunCard dd, ConversationView code/tool).

### 4.4 Font weights
- 500: Sidebar .count (:37), EntryPane .detail (:66), ChildrenCard .muted (:62). 600: Sidebar heading (:29), .name (:88), Rail item (Rail.module.css:27), App .badge (:29), ChildrenCard heading/name, RunCard head, StatusDot label (:33), ConversationView .toolName (:166). 650: EntryPane .title (:24), LoginPage .title (:31). 700: App .brand (:19), Rail badge (:332).

### 4.5 Line heights
- 1.2 Rail item (:284); 1.5 EnvBadge (:8); 1.55 assistant (ConversationView.module.css:43), 1.45 phone (:244). Elsewhere inherited.

### 4.6 Padding / margin / gap values (distinct list per file)
- App.module.css: topBar gap 10, padding 8 14 (phone 6 10, row-gap 6), min-height 48; badge 2 8; empty padding 24; orphanHeader gap 12 padding 12 18; backBar padding 0 6, gap 8, min-height 36 (button min-height 40 margin -2px 0).
- Sidebar.module.css: root padding 8 0 16; empty 16; group gap 8; heading padding 8 16 4 gap 6; list padding 0 8; item padding 8 10 gap 3; row gap 2 8; summaryLine padding-left 17 gap 8; disclosure 24w (40 phone); children margin-left 12 (8 phone).
- FilterBar: padding 8 16 4 gap 8; status min-width 128. EnvFilter: padding 0 16 4 gap 6; chip padding 2 10 gap 4. EnvBadge padding 0 6. ScopeBadges gap 4.
- EntryPane.module.css: header padding 14 18 12 (compact 6 10); titleRow gap 12 (compact 4 8); meta margin-top 6 gap 8; detail margin 10 0 0; intent margin 8, p 6; result padding 8 10; details padding-bottom 12; facts padding 0 18 (0 10 phone); note padding 4 16; placeholder 24; negative margins -6px 0 on phone controls (:162,:179).
- ChildrenCard: card margin 12 18; toggle padding 10 14 gap 10; row padding 6 14 gap 8; chip 1 6. RunCard: card margin 12 16 0, padding 12 14, grid gap 4 14. RootProgress margin 0 18, padding-top 10. (18 vs 16 horizontal inset inconsistent between cards.)
- ConversationView: column gap 10 (6 phone), padding 18 22 28 (8 8 12 phone), user 8 12 (6 10 phone), tool summary 5 10 (3 8), toolInput 8 10 (6 8), hintChip 2 8, jump bottom 14 (8).
- ConversationArtifacts: strip padding 8 22 (8 12) gap 6; chip padding 3 10 gap 6.
- ReplyBox: padding 10 12 gap 8 (6 8 + safe-area, gap 6 phone). TerminalTools: padding 4 8 gap 4. TerminalView padding 8 0 0 10.
- NewDialog: content gap 16 padding-top 8 !important; RunnerModelFields grid gap 12. LoginPage: root padding 16; card padding 28 24 gap 16.
- Rail: root padding 10 0 gap 4 (phone 2 6); item padding 8 0 7 gap 4 (6 0 phone).
- SidebarToggle: 32x32.
- Two `!important` hacks on MUI: App.module.css:37, ConversationView.module.css:221, ReplyBox.module.css:22-24, NewDialog.module.css:14.

### 4.7 Border radius
- 2 (StepProgress bar, :13), 3 (Rail active marker :304, result border-left), 4 (markdown code, user bubble corner), 6 (disclosure, SidebarToggle, markdown pre, tool, result right corners), 8 (item rows, RunCard, EnvBadge, theme radius 8), 10 (ChildrenCard, Rail item), 12 (EnvFilter chip, hintChip, login card, user bubble 12 12 4 12, login icon), 14 (artifact chip), 999 (badges, ChildrenCard chip, Rail badge), 50% (status dot 9px), 0 (warnings banner). 9 distinct values; chips use 12 / 14 / 999 / 8 respectively.

### 4.8 Box-shadows
- None authored in slice (only MUI defaults: Dialog, Menu, Snackbar, Alert filled, contained Buttons).

### 4.9 z-index
- None authored. Position stacking: `.jump` position:absolute (ConversationView.module.css:221); Rail badge/marker absolute; parentChip::after hit-area (EntryPane.module.css:208).

### 4.10 Transitions / animations
- StatusDot pulse 1.4s ease-in-out infinite on working & starting (StatusDot.module.css:27,37) - opacity 0.35. NO prefers-reduced-motion in slice (grep for "reduced-motion": none in any file read).
- Sidebar caret transform 120ms (Sidebar.module.css:126), default easing; no reduced-motion handling.
- Sidebar collapse: width 0 + visibility hidden; NO transition (instant).
- Conversation `scrollTo({behavior:"smooth"})` (ConversationView.tsx:230); not reduced-motion aware.
- MUI built-ins: Dialog/Menu/Snackbar/Collapse transitions, CircularProgress spin, LinearProgress. Hover/active colour changes have no transition.

### 4.11 Media queries / breakpoints
- `max-width: 720px` (phone): App.module.css:111, Sidebar.module.css:194, FilterBar.module.css:26, EnvFilter.module.css:29, EntryPane.module.css:128,134,183,203, ChildrenCard.module.css:86, ConversationView.module.css:227, ConversationArtifacts.module.css:52, ReplyBox.module.css:10, TerminalTools.module.css:38, SidebarToggle.module.css:31, Rail.module.css:88. JS: useMediaQuery "(max-width:720px)" (EntryPane.tsx:51, TerminalTools.tsx:10, ReplyBox.tsx:25, ConversationArtifacts.tsx:58).
- `min-width: 721px`: App.module.css:58 (sidebar collapse only >720).
- `max-width: 480px`: RunnerModelFields.module.css:8 (select font 14px).
- No tablet breakpoint; no height/orientation/hover/pointer queries; no prefers-color-scheme / reduced-motion.
- Heights: `100vh` then `100dvh` (App.module.css:4-5), LoginPage min-height 100dvh. Safe-area insets: App.module.css:113 (top), ReplyBox.module.css:13 (bottom). Rail bottom bar on phone does NOT add safe-area-inset-bottom (Rail.module.css:88-97) while ReplyBox does.

### 4.12 Fixed widths / heights
- Rail 72px (item 60px; phone item max-width 72); sidebar 300px (220 stats/settings), collapsed 0; SidebarToggle 32x32 (18px icon); status dot 9x9; StepProgress bar height 4; disclosure 24px (40 phone); summaryLine padding-left 17 (aligns under dot 9+8); login card max 360, icon 56x56; conversation column max-width 860; user bubble max 80% (92% phone); notice max 90%; chip max 260 (200 phone); EntryPane .details max-height 40vh, detail 120px, intent p 160, result 160; ChildrenCard list max 220 (320 phone); tool input/output max 320 (200 phone); status select min-width 128; search flex-basis 160 (100% phone); RunnerModel grid minmax(min(300px,100%),1fr); NewAgent MUI Dialog maxWidth sm (600), shell sm, rename xs (444), paste sm, text md (900); Rail badge min 16x16; terminal tools button min-height 32 (40 phone).

## 5. Buttons & icons

### 5.1 MUI Button variants / sizes
- All Buttons `size="small"` except ReplyBox Send (`medium` desktop, `small` phone, ReplyBox.tsx:91), dialog action buttons (default medium: Rename/Remove/Cancel/Start agent/Open shell/Close/Send in dialogs), LoginPage Log in (medium, fullWidth).
- text (default): top-bar `Restore stopped` (AgentsActions.tsx:15), EntryPane `Open...`, `Detach`, `Stop` (Agent), `Rename`, `Hide/Unhide`, `Attach`? (no: contained), ChildrenCard `Open`, `Remove` (text+error), `+N more`, `Clear filters`, `Back`, `Close` (OrphanShell), `Terminal` (alert actions), TerminalTools `Copy/Paste/Select text`, `Turn off`, `Send a test`, Snackbar NoticeButton (color inherit).
- outlined: top-bar `New shell` (AgentsActions.tsx:18), runner `Stop` (EntryPane.tsx:473).
- contained: `New agent`, `Attach/Resume` (328), `Send` (ReplyBox/Paste dialog), `Jump to latest`, dialog primaries (Rename, Remove [error], Start agent, Open shell), `Log in`, `Turn on`.
- color="error": EntryPane Remove (text, 484), ChildrenCard Remove, RemoveDialog Remove (contained).
- Inconsistency: agent `Stop` is a TEXT button (440) while runner `Stop` is OUTLINED (470); Stop + Remove are visually adjacent but Stop has no danger styling.
- ToggleButtonGroup size small: Conversation / Terminal / Shell (EntryPane.tsx:309-325).
- IconButtons: EntryPane details toggle (337, glyph ▴▾, has aria-label + title), phone `More actions` (⋯, aria-label, no title), phone `Details` (▾▴, aria-label only; label is static "Details" while state in aria-expanded).
- Native buttons (not MUI): see 3.

### 5.2 Icons / glyphs
- Text glyphs: `▸` (Sidebar.tsx:94; ChildrenCard.tsx:64 closed), `▾`/`▴` (EntryPane.tsx:344,376; ChildrenCard.tsx:64 open) - ChildrenCard uses ▾/▸ while EntryPane uses ▴/▾ (open state shown differently), `⋯` (EntryPane.tsx:368), `↳` (EntryRow.tsx:32,34; EntryPane.tsx:540; RemoveDialog.tsx:72), `●○◌` (EnvFilter.tsx:13-16), `▣▤▢` kind icons (ConversationArtifacts.tsx:31), `·` separators everywhere, `…` (NewAgentDialog.tsx:150, ScopeField.tsx:166), `...` ASCII (`Open...`, EntryPane.tsx:428 - inconsistent with `…`), `⌘` in titles (Rail.tsx:142, SidebarToggle.tsx:39), `–`? none.
- Inline SVG: Rail 8 section icons (Rail.tsx:23-81, 1.8 stroke, 20px), SidebarToggle panel icon (SidebarToggle.tsx:42; 18px, 1.8 stroke), EyeOff 14px stroke 2 (EntryPane.tsx:71-87), ChevronDown 10px stroke 2 (89-103), ArrowBack via MUI SvgIcon fill path (App.tsx:48-52; Material path, filled style vs stroke elsewhere).
- No @mui/icons-material import; no icon font; stroke widths 1.8 vs 2 inconsistent.
- Brand image /icons/icon-192.png (LoginPage.tsx:33).

### 5.3 Icon-only controls and aria/tooltips
- Rail items: visible label on desktop; on phone label is `display:none` (Rail.module.css:108) but aria-label present (Rail.tsx:141) and `title` "(⌘N)". Phone has no visible label at all and no tooltip on touch.
- SidebarToggle: aria-label + title, hidden on phone.
- EntryPane details IconButton: aria-label + title. `More actions`: aria-label only. `Details`: aria-label only.
- Disclosure button: aria-label "Collapse/Expand <name>" (Sidebar.tsx:90).
- StatusDot: role=img aria-label + title (StatusDot.tsx:14-17); with label hidden on phone (`withLabel={!phone}`, EntryPane.tsx:353) -> status communicated by colour dot only, plus aria-label.
- Tooltip-only information (native title): EnvBadge titles explaining offline/stale/"Runs on X; started from Y with ws machine spawn --env" (EntryRow.tsx:59-62,77,80); modelTooltip on whole EntryRow (EntryRow.tsx:68) and title model (EntryPane.tsx:349); "old environment" Chip explanation (EntryPane.tsx:360,501); Hidden chip explanation (564); parentChip meaning (541); loop attention (555); repo chip full id (532); path "Open in the file manager" (512); ScopeBadges state explanations (ScopeBadges.tsx:11-24); EnvFilter chip title=status (EnvFilter.tsx:28; this is the ONLY place env status is spelled out, dot is aria-hidden); ConversationArtifacts chip title = what the conversation did with it (chipTitle 296-303); all disabled-action reasons (see section 2). Touch devices can't see any of these.
- Chips clickable but with no aria role issues: MUI `clickable` Chip.

## 6. Tap targets & touch

Phone = max-width 720px. Patches to 40px exist per component; gaps noted.
- 40px enforced: Sidebar disclosure (Sidebar.module.css:199-207, 40x40), Sidebar `.empty button` (Clear filters), FilterBar inputs/selects/switch label (FilterBar.module.css:31-35), EnvFilter chips (EnvFilter.module.css:30), EntryPane MUI Buttons/ToggleButtons/IconButtons in compact title row (EntryPane.module.css:153-180, with negative margins -6px), ChildrenCard `.action` (ChildrenCard.module.css:111), ConversationArtifacts chip/more (:374-381), ReplyBox send (min-height 40; min-width 0, padding 0 12 => may be < 40 wide, ReplyBox.module.css:20-25), TerminalTools buttons (:381-384), Rail items min-height 40 (Rail.module.css:103), backBar Button (App.module.css:177), waiting Alert action (ConversationView.module.css:286).
- Under 40 on phone:
  - Sidebar EntryRow: height ~ 8+~20+3+~16+8 = ~55px OK. Tree rows OK.
  - SidebarToggle 32x32 but hidden on phone.
  - `.item` Rail: 40 tall but width flex (8 items in <=~360px => ~40px each; max 72).
  - ChildrenCard heading toggle: padding 10 14 + line => ~40 OK.
  - Dialog Cancel/primary buttons are MUI default medium (36.5px tall) - not patched; Paste/Text dialogs fullScreen on phone but action buttons stay ~36px.
  - Rename/Remove/New agent dialogs: not fullscreen; actions ~36px; checkbox (ScopeField FormControlLabel rows ~38px; MUI Checkbox 42px with padding 9 => ok).
  - EnvBadge (not interactive). Chip small (24px high) clickable: parent chip gets ::after extended hit area -10px top/bottom (EntryPane.module.css:203-212, only parentChip); `Reviewing...` Chip and link chips (24px) NOT enlarged (EntryPane.tsx:567-578,592-600).
  - `path` button (EntryPane.tsx:509) 12px text, no min-height - tiny tap target (only on local entries).
  - `intent summary` "Task" (EntryPane.module.css:77): ~18px tall, `<details>` summary.
  - Conversation tool `<summary>` rows: padding 3 8 on phone, ~22px tall (ConversationView.module.css:251); `thinking summary` ~17px.
  - ReplyBox AttachmentBar buttons (out of slice).
  - Rail badge etc. non-interactive.
  - `Back` button: 40px.
  - Snackbar close X (MUI default 28px?) and NoticeButton small (~30px).
- Hover-only affordances: `.item:hover` bg (Sidebar.module.css:61), disclosure hover, `.path:hover` colour+underline (EntryPane.module.css:55) is the only cue that the path is a button (otherwise looks like plain muted text), Rail `.item:hover`, SidebarToggle hover, ConversationArtifacts chip hover border (also :focus-visible). No hover-reveal of controls (actions always visible). Title-only info (see 5.3).
- Phone-specific behaviour: navigation via narrowPane (see 1.1); topBar hidden in detail (so SidebarToggle gone, New agent/New shell/Restore buttons only on list); header uses compact mode via useMediaQuery (EntryPane.tsx:175,334): Details & Open items moved to icon menu; StatusDot label hidden; model shown but ellipsized; "old environment" chip moved to details; ConversationArtifacts shows 2 chips; ReplyBox placeholder shortened to "Message" and Enter inserts newline (send only via button) (ReplyBox.tsx:80); `waitingMore` hint hidden (ConversationView.module.css:292) so "A permission prompt or question shows only in the terminal." is lost on phone; waiting Alert message is single-line ellipsized (:274-279) - truncates "Waiting for you."? (message ellipsis nowrap); ChildrenCard rows wrap, progress full row.
- On phone, the body `overflow-x:hidden`, `.main overflow-x:auto` (App.module.css:121,153).
- Detail pane on phone has no top bar => no access to global actions until Back.

## 7. Keyboard & focus

- Shortcuts (window keydown): Cmd+1..8 select sections (Rail.tsx:104-132) - metaKey ONLY, ctrlKey rejected (line 197) => no shortcuts on Windows/Linux web/desktop; not suppressed inside inputs/terminal (no isTyping check, unlike sidebar), may conflict with browser tab switching on macOS web. Title tooltips advertise "(⌘N)" on every platform. Ctrl/Cmd+B toggles sidebar, skipped in input/textarea/select/contenteditable/.xterm (SidebarToggle.tsx:6-28); tooltip says "⌘B" only.
- ReplyBox: Enter sends, Shift+Enter newline (desktop), ignores IME composition (ReplyBox.tsx:79-86); phone: Enter = newline.
- xterm key handler leaves Cmd/Ctrl+V and copy-with-selection to browser (registry.ts:21-45).
- Dialog forms: Enter submits (form onSubmit) in New agent/shell/Rename; Esc closes MUI dialogs (blocked while creating).
- No Esc handler for collapsing details, no arrow-key navigation in tree (each row is a tab stop; no roving tabindex, no role=tree/treeitem) - tree is `<ul>/<li>/<button>`; disclosure has aria-expanded + aria-controls (Sidebar.tsx:88-90).
- Focus-visible styles: Sidebar .item & .disclosure (outline 2px accent, offset -2), Rail .item (same), SidebarToggle (outline 2px accent offset 1), ConversationArtifacts chip (border-color only, no outline reset). NO focus style authored for: EnvFilter chip (relies on browser default), ChildrenCard .toggle, EntryPane .path button, Rail?(has). No `outline: none` in slice. MUI components use MUI focus ripple.
- Autofocus: NewAgentDialog Name (:105), NewShellDialog Name (:211), RenameDialog Name (:141), PasteDialog textarea (:134). Conversation/terminal don't autofocus. Focus return after dialog: MUI default (returns to trigger) - but RemoveDialog from ChildrenCard row/EntryPane remains mounted per row; for rename opened from Menu item, the anchor Menu closes first so focus return target may be lost (menu item unmounted; fromMenu EntryPane.tsx:257-260).
- ARIA: `role=search` (FilterBar.tsx:39), `role=group aria-label=Environment` (EnvFilter.tsx:40) with aria-pressed chips, `nav aria-label` Workspaces/Sections/Artifacts in this conversation, `section aria-label` for panes, `role=log aria-label=Conversation` (ConversationView.tsx:244; implicit aria-live polite, may be chatty), `role=toolbar` (TerminalTools.tsx:155, no arrow-key behaviour), `role=progressbar` with aria-label (StepProgress.tsx:28-32), StatusDot role=img, `aria-current` for rail ("page") and sidebar row ("true"), `aria-haspopup="menu"` + aria-expanded on Open..., ToggleButtonGroup aria-label "View" (not tabs). `div aria-label="You"` on user message without a role (ConversationView.tsx:147; aria-label on generic div is ignored).
- aria-live: only implicit (MUI Snackbar/Alert role=alert; Alert in snackbar always role alert even for success), `role="status"` on push test result (BrowserPushRow.tsx:83). Warnings banner (App.tsx:164) is MUI Alert role=alert. No aria-live for "N waiting" badge, working indicator, or list changes; page title updated with attention count (App.tsx:215-217).
- Skip links: none. Landmarks: `<header>`,`<aside>`,`<main>` present; also nested `<main>` in LoginPage (separate tree).
- Heading structure: h1 in EntryPane/OrphanShell/Login; Sidebar groups h2; ChildrenCard/RunCard h2. TopBar brand is a span, not heading.

## 8. Terminology

Concept words used for the same thing:
- workspace vs agent vs shell vs session vs entry:
  - Sidebar: nav "Workspaces" (Sidebar.tsx:177), group "All workspaces" (215), empty "No workspaces yet." (178) even though items are mostly agents; filter label "Filter workspaces" (FilterBar.tsx:39), "Select a workspace." (App.tsx:71).
  - "New agent" (AgentsActions.tsx:21) vs "New shell" button (AgentsActions.tsx:18) vs dialog title "New shell workspace" (NewShellDialog.tsx:47) vs button "Open shell" (222) vs dialog "New agent" primary "Start agent" (NewAgentDialog.tsx:150). Create-agent toast "Started agent in <id>" (agentsSlice.ts:97) names the workspace id.
  - "Rename workspace" dialog (EntryPane.tsx:133) while pane is an agent; Remove title "Remove <name>?" and button "Remove" / "Remove N workspaces" (RemoveDialog.tsx:98).
  - Placeholder: "The agent is stopped. Resume attaches..." (EntryPane.tsx:645) / "This shell runs in another terminal." / "ws is still handing this workspace to its session." (643) / status label "Handing over" (status.ts pending).
  - ReplyBox "Message the agent" (ReplyBox.tsx:71).
  - Back-end term "session" shown in facts `session <id>` (EntryPane.tsx:527), RunCard "Session" (RunCard.tsx:49), RemoveDialog "Claude Code session" (RemoveDialog.tsx:21).
- remove vs delete vs stop vs hide vs detach vs close:
  - `Remove` button (EntryPane.tsx:489) with dialog text "This stops the agent and deletes <path>, including uncommitted changes..." (RemoveDialog.tsx:22): "remove" label, "delete" in body; toast `Removed <name>`.
  - `Stop` (toast "Stopped <name>"); `Detach` (EntryPane.tsx:437; closes terminal only); `Close` (OrphanShell Close, App.tsx:87; dialog Close); `Hide`/`Unhide` (toasts "Hid"/"Unhid"; chip "Hidden"; row "hidden" lowercase ChildrenCard.tsx:28; Switch "Show hidden (N)").
  - `Restore stopped` (AgentsActions.tsx:16) vs Resume button (EntryPane.tsx:329) vs toast "Restored a, b".
  - RemoveDialog: "Their agents are stopped and deleted, and their workspaces removed with anything not pushed" (RemoveDialog.tsx:64) mixes stopped/deleted/removed.
  - OrphanShell: "shell exited; workspace removed" (App.tsx:77).
  - NewShell alert: "exiting the shell, or quitting this app, removes it" (NewShellDialog.tsx:60).
- environment vs env vs host vs machine:
  - UI says "Environment" (EnvironmentField.tsx:72; EnvFilter aria-label), badge "local"/name; "Restore stopped (this machine)" (AgentsActions.tsx:16) - "machine" vs "local"; EntryPane "Started on X from Y on Z"; ScopeBadges label "Scope" (ScopeBadges.tsx:29) vs dialog legend "May start children on" (ScopeField.tsx:140) vs aria-label "Environments it may start children on" vs help "default_scope" (config key leaked); "old environment" Chip (EntryPane.tsx:360) means stale shell env (Started before the background service) - overloaded term "environment" (process env vs remote host).
  - CLI leakage in user text: `ws machine spawn --env` (EntryRow.tsx:62), `ws env rm` (ScopeBadges.tsx:14), `ws restart` (EntryPane.tsx:360), `make build` (App.tsx:111), `claude --resume` (RemoveDialog.tsx:21), `ws rename` (EntryPane.tsx doc), `config.toml`, `default_scope`, `runner.model` (RunnerModelFields.tsx:47).
  - offline text variants: "offline" badge, "is offline", "(offline since 14:02)", "(offline)", "(the ws daemon isn't running)", "hasn't enrolled yet", "hasn't reported lately"/"stale".
- status words (status.ts:22-32): Working, Needs input, Waiting (idle), Done, Starting, Stopped, Running, Handing over, Unknown; top bar badge "N waiting for you" (App.tsx:223), phone "N waiting", Rail badge count, doc title "N need(s) input" (App.tsx:216), Sidebar group "Needs input", conversation alert "Waiting for you." (ConversationView.tsx:268) - "idle" is labelled "Waiting" but counted under "Needs input".
- run vs tick: slice shows "Run" (RunCard head, RunCard.tsx:21), "Loop <name>" chip (EntryPane.tsx:558), "A run of loop X" tooltip (555), `Runner` row "ws runner" lowercase vs "Claude Code" (RunnerModelFields.tsx:65-67). "tick" not used in slice.
- "Task" label for prompt (NewAgentDialog.tsx:112, EntryPane.tsx:584 summary "Task") vs "prompt" in code; placeholder "What should the agent do?".
- "Scope" / "May start children on" / "Started from this workspace" (children) / "↳ parent" / "Runs on X, like its parent".
- Button casing: all Sentence case ("Restore stopped", "New agent", "Open in Editor" (Title-ish: Editor capital E, EntryPane.tsx:278) vs "Open folder" vs "Open terminal"; "Select text"; "Jump to latest"; "Clear filters"; "Send a test"; "Log in" (LoginPage) vs "Sign in"? n/a). "Open..." uses three periods. Dialog titles Sentence case ("Paste into the terminal", "Terminal text", "Rename workspace", "New shell workspace"). Settings-ish: "This browser".
- Verb style: imperative for actions ("Stop","Rename","Hide"), noun-phrase for nav; Toasts past tense ("Stopped", "Removed", "Hid", "Renamed to X", "Started agent in X", "Restored", "Copied"); error toasts raw backend message (agentsSlice.ts:121 etc.) except open ("Couldn't open X: ...") - inconsistent prefixing.
- Confirmation wording: Remove dialog is the only confirm. Title is a question "Remove X?" / "Remove X and N workspaces it started?"; primary red `Remove` / `Remove N workspaces`; secondary `Cancel`. No confirm for Stop (destructive-ish), Detach, Restore stopped. Rename has no confirm (fine). Ellipsis: "Starting…" true ellipsis; "Open..." ASCII.
- Contractions/tone: "Couldn't", "isn't" (conversational) vs "Install ws (make build in this repo)..." (App.tsx:111, developer tone); "ws refuses a scope from inside a workspace; start the desktop app outside one." (NewAgentDialog.tsx:37).

## 9. Web vs desktop differences

- Platform detect: `isTauri = "__TAURI_INTERNALS__" in window` (transport/transport.ts:2); `isWeb = !isTauri` (platform.ts:4).
- main.tsx:23-25 `registerServiceWorker()` web only; main.tsx:32-38 wraps App in `<WebRoot>` (auth gate + login + loading) for web only; desktop renders App directly.
- WebRoot: subscribes to transport "notify" event -> browser Notification via showInPage when permission granted (WebRoot.tsx:18; push.ts:153). Listens to window event `ws-online:unauthenticated` (dispatched on HTTP 401, transport/web.ts:11-13) to drop back to LoginPage with no message ("session expired" not explained).
- EntryPane.tsx:266-291: `Open in Editor` and `Open folder` menu items hidden on web; but the `Open...` menu button still shows with only `Open terminal` (or nothing for remote: if web+remote the menu would be EMPTY - menu button still rendered, EntryPane.tsx:421-432). Path button "Open in the file manager" (509-516) NOT gated: on web it calls workspaceOpen (server machine), settings says web has no Open buttons (SettingsPane.tsx:414).
- api.ts:1812-1819 `openExternal`: desktop -> Tauri open_external; web -> window.open(_blank, noopener) only for http(s) (others silently ignored). api.ts:1915-1925 reviewOpenReport: web opens blank tab first then sets location (popup-blocker workaround). api.ts:1964-1969 `onTraySelect`: desktop = Tauri "tray-select" event; web = `?agent=` query param + service-worker message (webTraySelect, api.ts:1746-1763).
- Settings: Log out button web only (settings/AboutGroup.tsx:149-155); BrowserPushRow web only (SettingsPane.tsx:355); other isWeb branches SettingsPane.tsx:325, 414.
- Transport: web = HTTP POST `/api/invoke/<cmd>` + WebSocket `/api/ws` (terminal_write/resize use socket while open) (transport/web.ts:21-51; index.ts:8-23). Socket reconnects with 1s..30s exponential backoff (socket.ts:10-11,139-140); pending calls reject `{code:"disconnected", message:"the connection is closed"}` (socket.ts:65). NO connection-lost banner/indicator in UI; terminals just stop (no "reconnecting" state in slice).
- Desktop-only: tray, window title, native clipboard/openers; `document.title` shows attention count on both (App.tsx:215).
- Terminal clipboard: TerminalTools Copy/Paste/Select text built for browser/phone limits (TerminalTools.tsx:21 comment) but rendered on desktop too.
- Shortcuts displayed with ⌘ symbol on both; web users on Windows/Linux get Ctrl+B only.
- Login (web/LoginPage.tsx) has no "forgot", no show-password, no autofocus on username; Enter submits (form).
- LoginPage/WebRoot use `100dvh`; App uses `100vh`+`100dvh`.

## 10. Inconsistencies / UX problems (numbered)

1. Disabled-reason lives in native `title` (EntryPane.tsx:320,328,384-486; remote.ts reasons) - invisible on touch/keyboard; phone `More actions` MenuItems have titles too. Needs inline helper text/tooltip or visible state.
2. Every tooltip is a native `title` (no MUI Tooltip): EnvFilter status (EnvFilter.tsx:28), EnvBadge explanations (EntryRow.tsx:59-80), chip meanings (EntryPane.tsx:360,541,564), Rail shortcuts (Rail.tsx:142). Not accessible on phone; delays/styling inconsistent.
3. Disclosure UI is implemented 4 ways with different glyphs/direction semantics: ▴/▾ IconButton (EntryPane.tsx:344), ▾/▸ text button (ChildrenCard.tsx:64), rotating ▸ (Sidebar.tsx:93, 120ms transition), native `<details>`; `Details` phone toggle (EntryPane.tsx:370) uses different label/persistence than desktop (337).
4. Chips/badges: 8 hand-rolled/MUI pill patterns with radii 8/12/14/999 and different colours (EnvBadge.module.css, EnvFilter.module.css:10-22, ChildrenCard.module.css:65, ConversationArtifacts.module.css:17, App.module.css:23, MUI Chip). Env badge uses `--mui-palette-*` vars, rest use app tokens.
5. Two token systems: app tokens (`--panel`, `--border`) vs MUI CSS vars with fallbacks (`--mui-palette-divider, #888`, EnvFilter.module.css:15,25; EnvBadge.module.css:14,19). `--status-error` referenced but undefined (ConversationView.module.css:161,205) while `--danger` exists unused. Raw `#14161c` x5 + xterm theme (registry.ts:47) + `#1a1205/#0b1220` (Rail.module.css:73,81) are untokenised.
6. Phone dialogs inconsistent: Paste/Text dialogs go fullScreen (TerminalTools.tsx:21,62) but New agent/New shell/Rename/Remove (NewAgentDialog.tsx:95 etc.) do not; at 480px the New agent dialog is cramped (see comment RunnerModelFields.module.css:7 "278px picker").
7. Tap-target patching is per-component with `min-height:40px` + negative margins (EntryPane.module.css:153-180, App.module.css:177-180) and `!important` (ReplyBox.module.css:22-24); missed targets: path button (EntryPane.tsx:509), link/Reviewing chips (EntryPane.tsx:567-600), dialog action buttons, tool `<summary>` rows 22px (ConversationView.module.css:251-253), Snackbar close/action.
8. Rail on phone hides labels (Rail.module.css:108) leaving 8 icon-only targets with title-only labels; no safe-area-inset-bottom on the bottom bar (Rail.module.css:88) though ReplyBox has it (ReplyBox.module.css:13).
9. Keyboard: Cmd+1-8 only with metaKey (Rail.tsx:105) - nothing on Win/Linux; also not guarded when typing/terminal focus; tooltips show ⌘ everywhere; sidebar shortcut accepts Ctrl or Cmd but title says ⌘B (SidebarToggle.tsx:39). No shortcut help.
10. Sidebar tree has no roving tabindex/arrow keys/role=tree: every row and every disclosure is a Tab stop (Sidebar.tsx:85,100); big lists = many tab stops.
11. Focus-visible styling is missing for EnvFilter chips (EnvFilter.module.css), ChildrenCard toggle (ChildrenCard.module.css:14), path button (EntryPane.module.css:41), artifact chip only border colour (ConversationArtifacts.module.css:36).
12. Single global Snackbar (App.tsx:251): rapid actions overwrite each other (uiSlice.ts:115); success toasts use filled Alert role=alert (assertive) for trivial events like "Copied"; error toasts auto-dismiss at 8s though they may be the only error record; toasts at bottom-left collide with the phone bottom Rail/ReplyBox (no offset for the Rail, bottom: default 24px).
13. Toast severity inconsistent for same class of action: Start = success (agentsSlice.ts:97), Rename = success (188), Stop/Remove/Hide/Restore = info (118,169,207,224).
14. Error messages are raw backend text (agentsSlice.ts:121,172,191,210,228, terminalsSlice.ts:86,137) with no action/context ("failed" strings), except Open (`Couldn't open X: ...`, 149) - inconsistent wording; no retry.
15. Dialogs that close before the result: Rename (EntryPane.tsx:127-128), Remove (RemoveDialog.tsx:93-96), New shell (NewShellDialog.tsx:40). Failure surfaces only as toast; typed rename lost. New agent, by contrast, stays open on error with inline Alert (good pattern, inconsistent).
16. Destructive confirmation asymmetry: Remove has a strong confirm; `Stop` (kills live agent), `Restore stopped` (restarts many agents at once, AgentsActions.tsx:15) and runner Stop run immediately; Stop and Remove placed adjacent with Stop unstyled (EntryPane.tsx:440-491). Agent Stop = text button, runner Stop = outlined (EntryPane.tsx:440 vs 470).
17. Header action overload: up to 9 controls in one row on desktop (details toggle, Open..., view toggle, Attach, Detach, Stop, Rename, Hide, Stop(runner), Remove, + status/env badges); wraps unpredictably (titleRow flex-wrap, EntryPane.module.css:14-19). Phone collapses to ⋯ menu - desktop has no overflow menu, and action ORDER differs between the two layouts (Stop appears before Rename on both but runner Stop is last on desktop yet after Detach in the phone menu).
18. `Open...` menu: ASCII "..." (EntryPane.tsx:428) vs "…" elsewhere; on web+remote entry the menu has no items but the button still renders (EntryPane.tsx:266-306,421). Path button not gated on web (509).
19. Phone loses information silently: StatusDot label hidden (EntryPane.tsx:353), `waitingMore` hint hidden (ConversationView.module.css:292), only 2 artifact chips (ConversationArtifacts.tsx:29), Reply placeholder shortened and Enter semantic changed (ReplyBox.tsx:71-85) with no hint.
20. Loading/empty states are plain text or nothing: Sidebar before load is blank; "No workspaces yet." has no CTA to New agent (Sidebar.tsx:178); Refreshing spinner (AgentsActions.tsx:14) pops in on every 4s poll shifting layout; conversation spinner 20px bare, no skeleton; list failure only visible when nothing selected (App.tsx:106-115) and warnings banner not dismissible.
21. Disconnected web socket / offline server: no UI state (socket.ts:65,139); polling errors silent; session expiry silently returns to login (WebRoot.tsx:32-33) with no "signed out" message.
22. Terminology drift: Workspace vs agent vs shell vs entry (Sidebar "Workspaces" list of agents; "Rename workspace" on agent; "New shell workspace"); Remove/delete/stop/stopped/removed mixed in one sentence (RemoveDialog.tsx:22,64); "Waiting" (status idle) counted as "Needs input"; "old environment" overloads environment; CLI/config jargon in user text (`ws machine spawn --env`, `ws env rm`, `ws restart`, `default_scope`, `config.toml`, `make build`).
23. Title/text casing: `Open in Editor` capital E vs `Open folder`/`Open terminal`; "ws runner" lowercase vs "Claude Code"; "Show hidden (N)" vs chip "Hidden" vs row "hidden".
24. Typography drift: root-relative rem values (0.6875/0.75/0.8125rem in EnvBadge/EnvFilter/ScopeBadges/.note) vs px elsewhere with 14px body => rem sizes (16px root) render larger than the intended px scale (0.75rem=12px ok, 0.8125rem=13px, 0.6875rem=11px - coincide numerically only because html root is 16). Sizes in use: 10,11,12,12.5,13,14,15,18,20; weights 500/600/650/700 (650 only for h1); line heights almost never set.
25. Card insets differ: ChildrenCard margin 12px 18px radius 10 (ChildrenCard.module.css:2-4) vs RunCard 12px 16px 0 radius 8 (RunCard.module.css:2-5) vs facts padding 0 18 vs RootProgress margin 0 18.
26. No `prefers-reduced-motion` handling for StatusDot pulse (StatusDot.module.css:27), caret rotate, smooth scroll (ConversationView.tsx:230), MUI transitions; no motion tokens (120ms, 1.4s ad hoc).
27. Status conveyed by colour dot alone in EnvFilter (glyph differs ●/○/◌ but aria-hidden; status only in `title`, EnvFilter.tsx:28-33) and on phone EntryPane (colour + aria-label only).
28. MUI ToggleButtonGroup used as view tabs (EntryPane.tsx:309) without tab semantics; `Conversation` disabled for remote via title only; Shell tab appears/disappears dynamically (324), shifting layout.
29. `div aria-label="You"` (ConversationView.tsx:147) has no role; `role="log"` on whole transcript causes verbose live announcements; working spinner lacks accessible name (262).
30. Login page: no autofocus, no spinner while submitting (disabled only), error Alert pushes layout (LoginPage.tsx:35); title "Workspaces" matches brand but the web app is branded "Workspace Online" elsewhere (not in UI strings of this slice).
31. Fixed `height: 100vh; 100dvh` + `overflow: hidden` on body (index.css:36 ; App.module.css:4-5): on phone detail view the topBar is removed (App.module.css:164) so brand/attention count/new-agent unavailable until Back.
32. Hardcoded `5000` scrollback / font 13px terminal separate from the UI font tokens (registry.ts:66-70); terminal surface colours differ from panel (#14161c vs --panel #161920).
