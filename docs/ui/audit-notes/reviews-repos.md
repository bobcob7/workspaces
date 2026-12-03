# Audit B: features/reviews + features/repos

Paths relative to desktop/src. R = features/reviews, P = features/repos. Every .tsx and .module.css in both folders was read; slices read where they set notices/errors. Note: the two features are coupled. P/reviewsSlot.ts:26 `import.meta.glob("../reviews/*.tsx")` pulls Reviews components into Repos (RepoReviewsCard, RepoReviewsIcons, AddRepoWatchSwitch, RemoveRepoReviewsNote). `Card !== undefined` guards in P/ReposPane.tsx:97 etc. exist for a state that no longer occurs.

Wiring: App.tsx:130-131 `repos: {actions: ReposActions, list: ReposList, pane: ReposPane}`, `reviews: {actions: ReviewsActions, list: ReviewsList, pane: ReviewsPane}`. Dialogs (AddRepoDialog, StartReviewDialog, CommentDialog, FixDialog, WatchedReposDialog) are mounted elsewhere (App-level) and driven by redux state.

---
## 1. Inventory

### 1.1 Screens / panes / lists / cards

| Name | File:line | Kind | Trigger | Dismissal |
|---|---|---|---|---|
| Reviews top-bar actions | R/ReviewsActions.tsx:12 | top-bar strip: status text + spinner + `Check now` + `Watched repos` | Reviews section active | n/a |
| Reviews list (sidebar) | R/ReviewsList.tsx:32 | list pane: search input, 3 MUI select TextFields, `Clear filters`, grouped PR list | Reviews section | n/a |
| PR group (To review / Reviewing / Reviewed / Dismissed) | R/ReviewsList.tsx:144 | `<section>` with `<h2>` heading (Dismissed = toggle `<button>` aria-expanded) | always; Dismissed collapsed by default (`dismissedOpen:false`, R/reviewsSlice.ts:~60) | click heading (Dismissed only) |
| PR row | R/ReviewsList.tsx:168 | `<button>` list item: PrDot, `#n title`, age, MergeBadge compact, summary line | click or ArrowUp/Down | n/a (selection) |
| PR detail (ReviewsPane) | R/ReviewsPane.tsx:320 PrDetail | main pane | select PR | select another |
| PR header | R/ReviewsPane.tsx:74 PrHeader | header: h1 title, PrDot+label, warn chip, 5 buttons, meta row w/ chips | PR selected | n/a |
| Description card | R/ReviewsPane.tsx:177 | card (`section.card`) | Description tab or no review yet | n/a |
| "Review will run" card | R/ReviewsPane.tsx:37 ReviewWillRun | card with `<pre>` command preview + caption + `Edit before starting` | PR has no review | n/a |
| Out-of-date strip | R/ReviewsPane.tsx:189 OutOfDate | amber `<p role=status>` banner | review sha != PR head and not working (R/ReviewsPane.tsx:300) | disappears when state changes (not dismissible) |
| Tab row (Findings/Description/Review agent) | R/ReviewsPane.tsx:226 TabRow | hand-rolled `role=tablist` of `<button role=tab>` + caption + "older reviews" link-button + MUI Menu | review exists | n/a |
| Findings tab = ReportView | R/ReportView.tsx:154 | scroll area + sticky action bar footer | Findings tab | n/a |
| Profile tiles strip | R/ReportView.tsx:70 ProfileTile, used :375 | toggle buttons (aria-pressed) filtering by profile; dashed border for pending/missing | report loaded | toggle |
| Filter toolbar | R/ReportView.tsx:106 Filters | `role=toolbar`: FilterChip buttons (profile, category, Hide decided) + `⋯` IconButton | report has comments/superseded | toggle |
| Band section (Must fix / Should fix / Worth fixing / Optional) | R/ReportView.tsx:406 | `<section>` + h3 (Optional = toggle button, collapsed by default) | findings | click (Optional only) |
| Finding row | R/FindingRow.tsx:238 | card: priority badge, title, id, anchor link, DecisionControl or Done, expandable body | click / Enter / Space | click again |
| Decision segmented control | R/FindingRow.tsx:22 | hand-rolled 3-button segmented `role=group` (Comment / Fix / Skip) | non-readonly, not done finding | click selected one to clear |
| Done marker | R/FindingRow.tsx:53 Done | `✓ Commented` / `✓ Fix sent to <agent>` button opening a Menu with "Act again" | decision.done set | menu closes |
| Code excerpt | R/FindingRow.tsx:108 | `<pre aria-label=Code>` with line numbers | finding expanded | collapse |
| Suggestions (radio cards) | R/FindingRow.tsx:133 | `role=radiogroup` of `<label>` cards with native `<input type=radio>` | expanded finding w/ suggestions | n/a |
| Note | R/FindingRow.tsx:186 | text `Button` "Add a note for the fixer or the comment" that swaps to multiline TextField; saves on blur | expanded, not done | n/a (no collapse once open) |
| Action bar | R/ReportView.tsx:451 | `<footer>` tally + `Open full report` / `Comment…` / `Fix…` | report loaded | n/a |
| ReviewCard (Review agent tab) | R/ReviewCard.tsx:52 | collapsible card: StatusDot, name, EnvBadge, `auto` chip, status text, `Open agent`, `Remove`, body (detail, result, live Reply) | Review agent tab; older reviews start collapsed | header toggle `<button aria-expanded>` |
| Reply | R/ReviewCard.tsx:20 | markdown of last assistant message, polled every 4000ms while working (R/ReviewCard.tsx:17) | review has sessionId | n/a |
| Watch card in repo detail | R/RepoReviewsCard.tsx:21 | card: h2, EnvBadge, status text, `Show in Reviews`, 2 Switch rows | repo has a forge; hidden otherwise (:27) | n/a |
| Repo icons (eye/bolt) | R/RepoSlots.tsx:25 | inline SVG icons with `role=img aria-label` in repo list rows | repo watched | n/a |
| Repos top-bar actions | P/ReposActions.tsx:9 | summary text, `Fetch all`, `Add repo` | Repos section | n/a |
| Repos list (sidebar) | P/ReposList.tsx:11 | SearchBox + `<nav>` of host/owner groups, repo buttons | Repos section | n/a |
| Repo list row | P/ReposList.tsx:54 | `<button data-repo>`: name, Reviews icons, age or "fetching…", summary | click / ArrowUp/Down | n/a |
| Repo detail | P/ReposPane.tsx:22 RepoDetail | header (h1 owner/name, Fetch/New agent/New shell/Remove, meta row) + content | repo selected | n/a |
| Refs tabs (Branches/Tags/Workspaces) | P/ReposPane.tsx:105 | hand-rolled `role=tablist` of `<button role=tab>` + compact SearchBox | repo selected | n/a |
| RefsTable | P/RefsTable.tsx:23 | `<table>` Branch/Tag, Last commit, Author, Updated, Workspaces; row hover swaps chips for `New agent`/`New shell` buttons | Branches/Tags tab | n/a |
| Workspaces tab | P/ReposPane.tsx:122 | `<ul>` of shared EntryRow (features/agents) | Workspaces tab | n/a |
| ReposPane empty (teach) | P/ReposPane.tsx:172-181 | centered text + `Add repo` contained button | loaded && count 0 | add repo |
| ReposPane unselected | P/ReposPane.tsx:184 | centered "Select a repo to see its branches." (empty string while not loaded) | no selection | n/a |

### 1.2 Dialogs (all MUI `Dialog`)

| Name | File:line | Trigger | Dismissal |
|---|---|---|---|
| Remove review agent (confirm) | R/ReviewCard.tsx:108 | `Remove` button in ReviewCard (local `confirming` state) | Cancel, backdrop/Esc (`onClose`), or Remove; closes immediately and fires `removeEntry` |
| StartReviewDialog "Review owner/repo#n" (maxWidth sm, fullWidth) | R/StartReviewDialog.tsx:157 | `Edit before starting` (openStartDialog) | Cancel, Esc/backdrop (`startDialogClosed` -- NOT blocked while `starting`, unlike Cancel button which is `disabled={starting}` :139) |
| CommentDialog "Post a review on owner/repo#n" (md) | R/CommentDialog.tsx:190 | footer `Comment on N…` | Cancel, Esc/backdrop (guarded: closes only if not posting, :185) |
| FixDialog "Fix N findings" (md) | R/FixDialog.tsx:130 | footer `Fix N…` | Cancel, Esc/backdrop (guarded while sending, :124) |
| WatchedReposDialog "Watched repos" (sm) | R/WatchedReposDialog.tsx:76 | top-bar `Watched repos` (watchedOpened); also EmptyWatch `Choose repos to watch` (R/ReviewsPane.tsx:348) | `Done`, Esc/backdrop; `Review rules…` closes and switches to Settings |
| AddRepoDialog "Add a repo to the cache" (sm, form) | P/AddRepoDialog.tsx:136 | `Add repo` in top bar or empty state | Cancel, Esc/backdrop (guarded while `adding`, :130) |
| RemoveRepoDialog "Remove X from the cache?" (sm) | P/RemoveRepoDialog.tsx:31 | `Remove` in repo header | Cancel, Esc/backdrop, Remove (closes then dispatches) |

No `fullScreen` on any dialog (not phone-adapted). No `aria-labelledby` set explicitly (MUI default).

### 1.3 Menus / popovers / tooltips / drawers / accordions

- MUI `Menu` "other/older reviews": R/ReviewsPane.tsx:260 (anchor = `linkButton` in caption, :254). Items: `{sha} · {age} · {workspaceId}`. Closes on select/Esc/backdrop.
- MUI `Menu` "More filters": R/ReportView.tsx:128 (anchor `⋯` IconButton :125). One item: `✓ Show superseded` toggle. Rendered only if `report.superseded.length > 0`.
- MUI `Menu` "Act again": R/FindingRow.tsx:93 (anchor = `✓ Commented` button :62). One item.
- MUI `Select`/`TextField select` popovers: R/ReviewsList.tsx:82/96/109 (Author, Involves, Merge status); R/StartReviewDialog.tsx:107/121 (Review agent model, Permission mode); R/CommentDialog.tsx:126 (Event); R/WatchedReposDialog.tsx:27 (Environment per repo).
- Tooltips: NO MUI `Tooltip` anywhere in either folder. All hover info is native `title` attributes (see section 5/6): R/PrDot.tsx:23, R/MergeBadge.tsx:22, R/ReviewsPane.tsx:102,140,168, R/ReviewCard.tsx:83, R/StartReviewDialog.tsx:78, R/RepoReviewsCard.tsx:42 (via EnvBadge title), P/RefsTable.tsx:43,47,51,55, P/ReposPane.tsx:81, P/RemoveRepoDialog.tsx:35.
- Drawer: none. Accordion: none from MUI. Collapsibles are hand-rolled: ReviewCard body (R/ReviewCard.tsx:69), Dismissed group (R/ReviewsList.tsx:146), Optional band (R/ReportView.tsx:408), finding expand (R/FindingRow.tsx:282), Note (R/FindingRow.tsx:190).

### 1.4 Notices / alerts / banners (inline MUI `Alert` unless noted)

- GhAlert warning (gh missing/signed out, `<code>` for commands): R/ReviewsPane.tsx:21; used :351 (EmptyWatch), :377 (above PrDetail), :394 (empty state).
- fetchError Alert error (reviews view failed to load): R/ReviewsPane.tsx:366.
- Out-of-date amber strip (hand-styled `<p role=status>`, not an Alert): R/ReviewsPane.tsx:198, CSS R/ReviewsPane.module.css:126.
- ReviewCard `note` paragraph (env offline / stale): R/ReviewCard.tsx:97.
- ReviewsList warnings (hand-styled `<p role=status>`, amber): "Mine and requested don't include X: no login there." :131; host errors, failing repos, auto-review warnings :135.
- ReportView alerts: error with `<code>{code}</code>: message` :185; offline warning + "as of {clock}" :329; info "N of M profiles has/have submitted…" :335; warning "The review agent finished without submitting a review." with action buttons `Open agent`/`Review again` :341; warning "X never submitted…" with inline link-buttons :360; success "No findings from N profiles." :388.
- CommentDialog: warning outdated :110; info (icon=false) "@mentions in agent-written text are shown as code…" :141; warning "You have an unsubmitted review…" with `Open on GitHub` action :145; error :156, :197.
- StartReviewDialog: warning (env block / claude missing) :94; error :136, :164.
- FixDialog: error :100, :137.
- RepoReviewsCard: `.muted` p for block (:51); `.error` paragraph in amber `--status-needs-input` (:52; not an Alert).
- AddRepoDialog: info Alert (icon=false, custom `.info` with `!important` colours) :151; error Alert :159; inline PreviewLine hint/error `role=alert` :90.
- ReposPane: fetch-failed Alert :99; refs error Alert :103; list-load error Alert with ws_missing hint :164.
- Global snackbar (noticeShown) toasts: see section 2.

### 1.5 Empty states

- "Watch a repo to see its pull requests here" + `Choose repos to watch` (contained): R/ReviewsPane.tsx:338-356.
- "No open pull requests in N watched repo(s). Checked X." / "Select a pull request.": R/ReviewsPane.tsx:386-392.
- "No pull requests to show.": R/ReviewsList.tsx:140 (filters yielded nothing; no hint to clear filters beyond the Clear filters button above).
- "No description provided.": R/ReviewsPane.tsx:183.
- "No reply yet.": R/ReviewCard.tsx:105.
- "No findings from N profiles." (success Alert): R/ReportView.tsx:388.
- "No cached repos. Repos are cached when a workspace first uses them.": R/WatchedReposDialog.tsx:84.
- "No cached repos yet.": P/ReposList.tsx:43. "No repo matches “…”.": :44.
- "No workspace has this repo.": P/ReposPane.tsx:123. "No tags.": :142. No empty state for branches or for a filter matching nothing in RefsTable (empty table body).
- Teach state "Repos you use in workspaces are cached here…": P/ReposPane.tsx:175.

### 1.6 Loading states

- `CircularProgress size=20 aria-label="Loading"` centered: R/ReviewsPane.tsx:366.
- `CircularProgress size=14 aria-label="Checking"` in top bar + status text "checking…": R/ReviewsActions.tsx:19,23.
- `CircularProgress 18 aria-label="Loading the report"`: R/ReportView.tsx:192.
- Dialog loaders `CircularProgress 20`: CommentDialog.tsx:199 (aria-label "Reading the pull request"), StartReviewDialog.tsx:166 (NO aria-label), FixDialog.tsx:139 (aria-label "Reading the review").
- Button-embedded `CircularProgress 14 color=inherit`: CommentDialog.tsx:168 (posting; button label stays "Post review"), FixDialog.tsx:110 (sending; label stays "Send to X"/"Start fix agent").
- Text-label loading: "Starting…" R/ReviewsPane.tsx:111 (Ask Claude), :129 (Review/Review again), R/StartReviewDialog.tsx:143; "…" placeholder in command preview R/ReviewsPane.tsx:53; "checking…" ReviewsActions:23; "reviewing"/"started" ReviewsPane.tsx:250.
- Repos: Fetch button startIcon spinner 12 (P/ReposPane.tsx:62, aria-label "Fetching" but button is `disabled`, label stays "Fetch"); "fetching…" text in meta (:93) and list (P/ReposList.tsx:65); `Fetch all` -> "Fetching…" + spinner 12 (P/ReposActions.tsx:25-28; spinner has no aria-label); AddRepoDialog `LinearProgress aria-label="Cloning"` :158 + button "Cloning…" :166; "Resolving…" hint :63.
- No Skeletons anywhere. ReposPane blank (empty string) before `loaded` (P/ReposPane.tsx:184).
- Pending profile: dashed tile + pulsing? `pendingDot` is static (no animation) R/Report.module.css:90.

### 1.7 Error states
See 1.4. Errors are split among: inline Alert (data load), dialog Alert (submit), global toast (action thunk failure). `failed()` helper R/reviewsSlice.ts:69 toasts every Reviews thunk failure.

---
## 2. Action feedback

Legend: T = global Snackbar via `noticeShown`; I = inline; none = no feedback.

### Reviews
| Action | File:line | Success | Failure |
|---|---|---|---|
| Check now | R/ReviewsActions.tsx:26 -> checkNow R/reviewsSlice.ts:88 | spinner + "checking…" then "checked Xm ago" text (no toast) | T error (failed()) |
| Watched repos (open) | ReviewsActions.tsx:30 | dialog opens; `loadRepos` | T error |
| Watch/Auto-review switch (dialog) | R/WatchedReposDialog.tsx:46,54 -> setWatch | switch flips after server view returns (no optimistic update; no toast) | T error |
| Environment select (dialog) | WatchedReposDialog.tsx:31 | same | T error |
| Watch / Auto-review switch (card) | R/RepoReviewsCard.tsx:61,71 | switch flips; status text updates | T error |
| Show in Reviews | RepoReviewsCard.tsx:46 | navigates + sets filter (silent) | n/a |
| Dismiss / Restore PR | R/ReviewsPane.tsx:119,123 -> dismissPr/restorePr :154,165 | PR moves group (no toast, no undo) | T error |
| Review / Review again | ReviewsPane.tsx:128 -> startReview :217 | T success "Started {id}" / info "{id} is already reviewing it"; label "Starting…" while busy | T error (only when no plan, i.e. quick start :234); with a plan the error goes inline in dialog (StartReviewDialog:136) |
| Edit before starting | ReviewsPane.tsx:48 | opens dialog | loading/err inline in dialog |
| Start review (dialog submit) | StartReviewDialog.tsx:142 | same toast as above; dialog closes via state | inline Alert :136; button label "Starting…" |
| Ask Claude | ReviewsPane.tsx:100 -> askAboutPr :242 | switches to Agents section + selects agent + T success "Started {id} to answer questions about owner/repo#n" or info "already answers" | T error; button "Starting…" |
| Open on GitHub/Forgejo, ref chip, anchor links | ReviewsPane.tsx:97,141 / FindingRow.tsx:307 | external open (silent) | silent |
| Open agent / Requested-by chip | ReviewsPane.tsx:114,169 / ReviewCard.tsx:88 | navigation | silent |
| Remove (review agent) | ReviewCard.tsx:91 -> confirm :108 -> removeEntry (agents slice) | PR re-groups; toast comes from agents slice (not verified in this slice) | not in this slice |
| Decide Comment/Fix/Skip (segment) | FindingRow.tsx:27 -> decideFindings R/reportsSlice.ts:97 | segment highlights after server returns (buttons `disabled` + `cursor: progress` while `deciding`) ; no toast | T error |
| Keyboard c/f/s/1-9/Backspace | ReportView.tsx:253 | same | same |
| Act again | FindingRow.tsx:94 | re-decides (silent) | T error |
| Note (blur) | FindingRow.tsx:207 -> saveNote | silent save; helper text "Saved with the decision you choose." when undecided | T error |
| Open full report | ReportView.tsx:463 -> openFullReport reportsSlice.ts:120 | opens browser (silent) | T error |
| Comment on N… (open) | ReportView.tsx:468 | dialog; loading spinner | inline Alert in dialog |
| Post review | CommentDialog.tsx:164 -> postReview actionsSlice.ts:88 | T success "Review posted." (or info with warning) + action "View on GitHub" | inline error Alert (:156); NO toast |
| Fix N… / Send | FixDialog.tsx:106 -> sendFix actionsSlice.ts:130 | T success "Started {agent}." (action "Open agent") or "Sent to {requester}." | inline error Alert (:100) |
| Review again (from Alerts) | ReportView.tsx:349,363 | startReview toast | T error |
| Profile tile / filter chips / tabs / group toggles | -- | state change only | -- |

### Repos
| Action | File:line | Success | Failure |
|---|---|---|---|
| Fetch (one repo) | P/ReposPane.tsx:63 -> fetchRepo | spinner on button, "fetching…" meta, then "fetched Xm ago"; NO toast | inline Alert "Fetching X failed: …" :99 |
| Fetch all | P/ReposActions.tsx:26 | spinner + "Fetching…" then T success/error "Fetched N repos" / "Fetched k of N; name: msg" (P/reposSlice.ts:134) | T error (:138) |
| Add repo (submit) | AddRepoDialog.tsx:165 | T success "Added {id}" / "{id} was already cached" (reposSlice.ts:172) | inline Alert :159 |
| Remove repo | RemoveRepoDialog.tsx:55 -> removeRepo | T info "Removed {id} from the cache" (reposSlice.ts:188; severity info, not success) | T error |
| Copy cache path | P/ReposPane.tsx:42 | T info "Copied the cache path" | T error "Couldn't copy the cache path" |
| New agent / New shell (header + row hover) | ReposPane.tsx:67,70 / RefsTable.tsx:72,75 | opens shared create dialog (features/create) | -- |
| Chip -> openInAgents | RefsTable.tsx:67, ReposPane.tsx:128 | navigation | -- |

### Flagged
- Dismiss/Restore PR: no feedback besides re-grouping; no Undo (R/ReviewsPane.tsx:119-126).
- Decision segments, Act again, Note save: silent on success; no "saved" indicator (R/FindingRow.tsx:27, :207).
- Switches in WatchedReposDialog / RepoReviewsCard are not optimistic: they stay in old position until the round trip finishes; no pending state (R/WatchedReposDialog.tsx:43-55, R/RepoReviewsCard.tsx:61).
- Disabled buttons where reason is not visible:
  - `Comment…` / `Fix…` disabled when `working || offline || count 0` (R/ReportView.tsx:468,471). Only the comment above (code comment :467) explains; user sees no text. Label degrades from "Comment on N…" to bare "Comment…" without explanation. Offline reason is visible only via the Alert above (:329).
  - `Open full report` disabled when offline (:462): reason is the offline Alert above.
  - `Check now` disabled during check (spinner visible; ok) R/ReviewsActions.tsx:26.
  - `Remove` (ReviewCard) disabled when `entry === undefined || busy` (R/ReviewCard.tsx:91): no explanation.
  - `Post review` disabled when `empty` (:167) with no message; `Start review` disabled when name empty/ `reason !== ""` (reason shown as Alert); `Fix` send disabled when message empty or requester not available (reason shown beside the radio).
  - Auto-review switch disabled when not watching (R/RepoReviewsCard.tsx:73, WatchedReposDialog.tsx:52): no text.
  - Ask Claude has a long `title` (R/ReviewsPane.tsx:102) describing the feature; that is the only explanation of what the button does (tooltip-only on touch = invisible).
  - Repo `Remove` disabled while removing (P/ReposPane.tsx:73), `Fetch all` disabled when no repos (P/ReposActions.tsx:24) -- no reason.
  - Segment buttons `disabled={busy}`; when `offline` they are disabled with only the section-level Alert (R/ReportView.tsx:203).
- Inconsistent success severity: `Removed … from the cache` uses info (P/reposSlice.ts:188), review removal vs "Started" use success.
- Errors for dialogs are inline (Post/Fix/Start/Add) but for Reviews pane actions are toasts; for Fetch (single) inline, for Fetch all toast.

---
## 3. MUI vs hand-rolled

### MUI imports per file
- R/ReviewsPane.tsx: Alert, Button, Chip (size small outlined primary clickable), CircularProgress, Menu, MenuItem.
- R/ReviewsList.tsx: Button, MenuItem, TextField (select).
- R/ReviewCard.tsx: Button, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle.
- R/RepoReviewsCard.tsx: Button, Switch.
- R/ReviewsActions.tsx: Button, CircularProgress.
- R/RepoSlots.tsx: FormControlLabel, Switch.
- R/CommentDialog.tsx: Alert, Button, CircularProgress, Dialog(+Actions/Content/Title), MenuItem, TextField.
- R/StartReviewDialog.tsx: Alert, Button, Chip, CircularProgress, Dialog*, MenuItem, TextField.
- R/FixDialog.tsx: Alert, Button, CircularProgress, Dialog*, Radio, TextField.
- R/WatchedReposDialog.tsx: Button, Dialog*, MenuItem, Select, Switch.
- R/ReportView.tsx: Alert, Button, CircularProgress, IconButton, Menu, MenuItem.
- R/FindingRow.tsx: Button, Menu, MenuItem, TextField.
- R/PrDot.tsx, R/MergeBadge.tsx: none.
- P/ReposPane.tsx: Alert, Button, CircularProgress. P/ReposActions.tsx: Button, CircularProgress. P/RefsTable.tsx: Button, Chip. P/AddRepoDialog.tsx: Alert, Button, Chip, Dialog*, LinearProgress, TextField. P/RemoveRepoDialog.tsx: Button, Dialog*. P/ReposList.tsx, P/SearchBox.tsx: none.
- Also imported from other features: EnvBadge, StatusDot, EntryRow, MarkdownText (conversation), EnvironmentField, NewAgentDialog `models`/`permissionModes`.
- Not used anywhere in slice: Tooltip, Tabs/Tab, ToggleButtonGroup, Checkbox, Snackbar (global), Skeleton, Badge, Accordion, Drawer, List/ListItem*, Table*, Autocomplete, ButtonGroup, @mui/icons-material.

### Hand-rolled
- Tabs: R/ReviewsPane.tsx:233-247 and P/ReposPane.tsx:105-119 (`role=tablist` + `role=tab` + aria-selected; no tabpanel/aria-controls, no arrow-key nav, no roving tabindex). Different CSS: R/ReviewsPane.module.css:184-199 (radius 7px, `font: inherit`; no hover, no focus-visible) vs P/ReposPane.module.css:89-113 (radius 8px, hover, focus-visible outline).
- Search input with leading SVG: R/ReviewsList.tsx:68-80 (CSS R/ReviewsList.module.css:7-33) AND P/SearchBox.tsx (CSS P/SearchBox.module.css). Duplicate pattern with slightly different padding (R: `0 10px` box + 7px input vs P: `7px 10px`), different border styles same, margin `10px 12px 4px` vs `10px 12px 2px`.
- Filter chips (toggle pills): R/ReportView.tsx:93 `FilterChip` + `.filterChip` (Report.module.css:130). Not MUI Chip.
- Segmented control: R/FindingRow.tsx:22, Report.module.css:315-355.
- Profile tiles (toggle buttons): ReportView.tsx:70, Report.module.css:63.
- Badges/chips as spans: `.warnChip`/`.chip` R/ReviewsPane.module.css:57-73 (Draft, "Review requested from you", "new commits since review"); `.auto` R/ReviewCard.module.css:32; `.kind` ActionDialogs.module.css:68; `.modelChip`, `.smallChip`, `.defaultChip` (P/RefsTable.module.css:63); MergeBadge, PrDot (own components). Compare MUI Chips used in same header (ref chip, requester chip) and in RefsTable workspace chips. Three+ chip implementations: MUI Chip, hand-rolled pill spans, MergeBadge.
- Link buttons (`<button>` styled as link): `.linkButton` defined twice: R/ReviewsPane.module.css:207 (weight inherit) and R/Report.module.css:31 (weight 600). Used ReviewsPane.tsx:254, ReportView.tsx:363,367.
- Collapsible heading toggles: R/ReviewsList.tsx:146 (`▸/▾` glyph, chevron 10px), R/ReportView.tsx:408 (same glyph, no class), R/ReviewCard.tsx:69 (no chevron at all; toggle is the status dot + name).
- List-row buttons: R/ReviewsList.module.css:126 `.item` and P/ReposList.module.css:48 `.item` are near-identical copies (only selected bg differs: `#233047` vs `var(--selected)`). Group headings `.heading` duplicated: ReviewsList.module.css:86 / ReposList.module.css:24 / ReposPane `n` / RefsTable `th` / WatchedReposDialog `th` / Report `.band` all use 11px, 600, uppercase, 0.06em.
- Card pattern (`border 1px --border; radius 10px; bg --panel` + header w/ h2 13px/650): R/ReviewsPane.module.css:84-107, R/ReviewCard.module.css:1-14, R/RepoReviewsCard.module.css:1-20 (three copies); dialog `.card` radius 8px (ActionDialogs.module.css:43); `.finding` radius 8px.
- Spacer `<span className={styles.spacer}/>` re-declared in ReviewsPane, ReviewCard, RepoReviewsCard, Report, ActionDialogs, WatchedReposDialog, ReposPane CSS.
- `.muted` re-declared in ReviewCard (12px), RepoReviewsCard (12px), Report (11.5px, flex:none), ActionDialogs (12px), StartReviewDialog (12px), RefsTable (colour only).
- Tables: raw `<table>` in WatchedReposDialog.tsx:86 and RefsTable.tsx:27 (no MUI Table).
- Radio/switch rows: MUI Radio in FixDialog vs native `<input type=radio>` in FindingRow suggestions (FindingRow.tsx:143, accent-color override) -- two radio styles.
- Search: native `type=search` with cancel button hidden (P/SearchBox.module.css:49) and Esc-to-clear (SearchBox.tsx:28); Reviews search has neither (R/ReviewsList.tsx:73; Esc not handled, native clear button may show).
- Native `<a href>` with preventDefault to open externally: FindingRow.tsx:68,81,307,331.
- Status dot: PrDot (9px) vs StatusDot (agents feature) vs `pendingDot` (8px) vs tally squares 8px.
- Inline SVG icons: see section 5.

---
## 4. Visual values

### 4.1 Hard-coded colours (outside var(--…))
| Value | File:line | Use |
|---|---|---|
| `#3a404c` | R/Report.module.css:180 | `.bandBar` default bg |
| `#2a303b` | Report.module.css:260 | `.priority` default bg |
| `#ff9b95` | Report.module.css:267 | priority "must" text |
| `#f5c47c` | Report.module.css:272 | priority "should" text |
| `#9cc8ff` | Report.module.css:277 | priority "worth" text |
| `#3a404c` | Report.module.css:319,335 | segmented control border + divider |
| `#b9d8ff` | Report.module.css:344 | seg "comment" selected text |
| `#a6e3b8` | Report.module.css:349 | seg "fix" selected text |
| `#2f3540` | Report.module.css:353 | seg "skip" selected bg |
| `#5b6270` | Report.module.css:412 | code line numbers |
| `#233047` | R/ReviewsList.module.css:146 | selected PR row bg (Repos uses `var(--selected)`) |
| `#f85149` | R/ReviewsPane.module.css:54 | deletions count (`--danger` exists) |
| `#f2c27a` | ReviewsPane.module.css:131 | out-of-date strip text |
| `rgba(255,255,255,0.23)` | R/StartReviewDialog.module.css:21 | fieldset-like "Repo" border to mimic MUI outlined input |
| `#2a303b` | P/RefsTable.module.css:67 | default-branch chip bg |
| `#b9d8ff` | P/RepoDialogs.module.css:49 | info alert text (with `!important`) |
| System font stack literal | P/RefsTable.module.css:69 | `font: 11px -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif` (not a var) |
| `#233047`/`#2a303b` etc are all dark-theme-only literals; no light-mode path. |

Everything else uses vars: `--bg --panel --panel-raised --border --text --text-muted --accent --selected --danger --status-done --status-needs-input --status-working --status-idle --status-stopped --status-unknown --font-mono`.

### 4.2 color-mix usage
- Report.module.css:78 (`accent 55% transparent` border), :142 (same), :143 (`accent 12%` bg), :218 (`accent 70%` border), :219 (`accent 6%` in `--panel`), :250 (focus ring `accent 60%`), :266/271/276 (`danger 22%`, `needs-input 22%`, `accent 18%`), :343/348 (`accent 22%`, `status-done 22%`).
- R/ReviewsList.module.css:52 (`needs-input 14%`); R/ReviewsPane.module.css:71 (`needs-input 18%`), :130 (`needs-input 14%`).
- P/RefsTable.module.css:23,130 (`border 60%`); P/RepoDialogs.module.css:48 (`accent 12%`).
- Same warn tint appears at 3 different strengths (14%, 14%, 18%, plus 22%).

### 4.3 Font sizes (px)
10 (ReviewsList chevron :112); 11 (headings/th, age, badges, `.compact` MergeBadge, `.kind`, `.modelChip`, `.smallChip`, RefsTable th, defaultChip, chip); 11.5 (Report `.muted`, `.findingId`, `.anchor`); 12 (muted/caption/summary/meta, MergeBadge, PrDot label, seg buttons, `.code`, Repo `.hint`, `.lead`? no 13); 12.5 (`.profile`, `.tally`, `.suggestion`, `.command`); 13 (body/inputs/tabs/card h2/dialog prose/`.cardBody`, `.outOfDate`, RefsTable); 16 (`.emptyBox h2`); 18 (`.title` h1 in ReviewsPane and ReposPane). No rem/em units; sizes are px with half-pixel values (11.5, 12.5).

### 4.4 Font weights
500 (`.count`, `.bandCount`, `.prefix`, `.n`, `.tabCount`); 600 (tabs, headings, badges, buttons, names); 650 (h1, card h2, `.name` in ReviewCard, repo card h2); 700 (`.priority`, `.pro/.con` glyphs). 650 is nonstandard for most system fonts (falls back to 600/700).

### 4.5 Line heights
1.5 (`.teach p`, `.code` shorthand `12px/1.5`), 1.55 (`.cardBody`, `.reply`, `.findingBody`, `.prose`). Others inherit.

### 4.6 Padding / margin / gap values (distinct)
Gaps: 2, 3, 4, 6, 8, 10, 12, 14, 16 and `2px 12px`/`4px 12px`. Paddings: `1px 6px`, `1px 7px`, `1px 8px`, `2px 8px`, `4px 9px`, `6px 10px`, `7px 10px`, `8px 10px`, `8px 12px`, `8px 12px 8px 14px`, `10px 12px`, `10px 14px`, `10px 18px`, `12px 14px 14px`, `14px 18px 12px`, `16px 18px 24px`, `12px 18px 18px`, `0 12px 12px 44px`, `4px 0 16px`, `8px 0 16px`, `2px 10px`, `6px 6px 6px 14px`. Section gutter varies: 18px (header/body/tab row/action bar), 16px (list headings), 12px (search margin), 14px (card). Many 9/7/5px odd values (`4px 9px`, `7px 10px`).

### 4.7 Border radius
3 (`.bandBar`), 4 (inline code in prose), 5 (`.modelChip`, `.smallChip`), 6 (`.code`, `.command`, `.priority`, `.warning`, `.toggle:focus-visible`), 7 (`.tab` Reviews, `.seg`), 8 (`.finding`, `.profile`, `.item`, `.search`, `.tab` Repos, dialog `.card`/`.target`/`.repo`, `.outOfDate`, `.suggestion`), 10 (`.card`s, `.kind` 10px pill), 999 (pills: chips, MergeBadge), 50% (dots), `0 6px 6px 0` (`.result`), 2 (tally squares). MUI theme radius 8.

### 4.8 Box shadows
Only focus ring: R/Report.module.css:250 `0 0 0 2px color-mix(accent 60%)`. No elevation shadows in these files (MUI Dialog/Menu use theme defaults).

### 4.9 z-index
None set in these files (position absolute only for `.repoLabel` StartReviewDialog.module.css:25 and visually-hidden thead RefsTable.module.css:108).

### 4.10 Transitions / animations
None in either folder's CSS (no `transition`, `animation`, `@keyframes`). No `prefers-reduced-motion` handling here. Only MUI built-in transitions (Dialog, Menu, Switch, CircularProgress/LinearProgress spin). `pendingDot` (Report.module.css:90) is static, so "pending" is indicated only by colour (blue) and dashed border. Hover/active states change instantly.

### 4.11 Media queries
- `@media (max-width: 720px)`: R/ReviewsList.module.css:79 (filters' inputs/buttons min-height 40px); P/ReposPane.module.css:156 (tabs wrap, SearchBox full-width, workspaces max-width none); P/RefsTable.module.css:106 (table collapses to stacked flex rows, header visually hidden).
- `@media (max-width: 999px)`: P/RefsTable.module.css:100 hides Author column (comment: ADR 0031).
- Nothing at 720px for: ReviewsPane header/tab row/action bar, Report.module.css (no media queries at all), all dialogs, ReviewCard, WatchedReposDialog table.

### 4.12 Fixed widths / heights
`.event` 220px (ActionDialogs:39); `.emptyBox` max-width 420; `.teach` 380; `.workspaces` max-width 420 (Repos); SearchBox `.compact` width 220 (P/SearchBox.module.css:19); WatchedRepos `th + th` width 120px, TextField min `flex: 1 1 140px` (ReviewsList:67); `.lineNo` 32px; `.priority` 24x22; `.dot` 9x9, `.pendingDot` 8x8, `.bandBar` 10x10, tally squares 8x8; RefsTable column widths 26/34/11/9/20%, `td` height 32px, `.chip` height 20px `!important`; `.loading` min-height 120px; `.card` min-height 28/30px; dialog maxWidth sm/md.

---
## 5. Buttons & icons

### MUI Button usage
- All `size="small"` except empty-state CTAs and dialog actions (default/medium).
- text (default variant): `Edit before starting`, `Open on GitHub/Forgejo`, `Ask Claude`, `Open agent`, `Restore`, `Dismiss` (R/ReviewsPane.tsx:48,97,100,114,119,123); `Clear filters` (ReviewsList:124); `Open agent`, `Remove (color=error)` ReviewCard:88,91; `Show in Reviews` RepoReviewsCard:46; `Check now` ReviewsActions:26; `Open full report` ReportView:460; `Edit/Done` CommentDialog:57; Note button FindingRow:192; `Fetch`, `New agent`, `New shell`, `Remove (error)` ReposPane:59-74; row `New agent`/`New shell` RefsTable:72,75; dialog Cancel/`Review rules…`.
- outlined: `Watched repos` (ReviewsActions:30), `Comment…` (ReportView:468).
- contained: primary `Review`/`Review again` (ReviewsPane:128), `Fix…` (ReportView:471), `Choose repos to watch` (medium, ReviewsPane:348), dialog confirms (Post review, Send/Start fix agent, Start review, Done, Add repo, Remove [error]), `Add repo` top-bar (small, ReposActions:30) and empty-state (medium, ReposPane:176).
- Hierarchy inconsistency: "Comment…" outlined + "Fix…" contained in one bar; ReviewsActions has `Check now` text + `Watched repos` outlined; ReposActions has `Fetch all` text + `Add repo` contained. "Dismiss" and primary "Review" are separated only by variant.
- `color="inherit"` on Alert action buttons (CommentDialog:148); Alert action buttons in ReportView:346-351 use default color (not inherit).
- IconButton: only one: R/ReportView.tsx:125 `size=small aria-label="More filters"` containing text glyph `⋯`.
- No `@mui/icons-material` import in either folder.

### Text glyphs as icons / punctuation
`⋯` ReportView.tsx:126; `▸` `▾` ReviewsList.tsx:155, ReportView.tsx:415 (aria-hidden); `✓` FindingRow.tsx:63, ReportView.tsx:136 ("✓ Show superseded" string in menu item, used as checkmark); `→` ReviewsPane.tsx:149 (branch -> base); `−` (U+2212) ReviewsPane.tsx:155, Report.module.css:489; `·` separators everywhere; `…` in labels ("Comment…", "Fix…", "Review rules…", "checking…"); `›` WatchedReposDialog.tsx:17 ("Settings › Forges"); `–` en-dash CommentDialog.tsx:32; `“ ”` ReposList.tsx:44; `+`/`−` CSS content Report.module.css:484,489. Sidebar collapse chevron uses a different font-size (10px) than the ReportView one (no class).

### Inline SVGs
- Chat bubble (stroke, 14x14) as `startIcon` of Ask Claude: ReviewsPane.tsx:105.
- Search magnifier 14x14: ReviewsList.tsx:69, SearchBox.tsx:15 (duplicate path data `circle 11,11 r7`, `m20 20-3.5-3.5`).
- Eye + bolt, 14px, `role=img aria-label`: RepoSlots.tsx:32,37 (stroke 1.8 vs 2 elsewhere).
- Default `startIcon` spinners are CircularProgress 12 (Repos) vs 14 (Reviews dialogs): inconsistent size.

### Icon-only buttons missing label / tooltip
- `⋯` IconButton has aria-label but no tooltip (ReportView:125).
- Switches in RepoReviewsCard have visible label text via `<label>` (OK); in WatchedReposDialog use aria-label (OK).
- StartReviewDialog loading `CircularProgress` no aria-label (:166). ReposActions fetch spinner no aria-label (:25).
- PrDot (R/PrDot.tsx:23): colour-only dot with `title`; without `withLabel` (list rows) there is NO text alternative besides title (no aria-label/role) -> status invisible to screen readers and touch; MergeBadge compact is text so OK.

### Tooltip-only information (native `title`)
- Ask Claude explanation (ReviewsPane:102): long sentence, tooltip only.
- Ref chip full URL `title={pr.url}` (:140); requester chip `Open X in Agents` (:168).
- PrDot status label in list (PrDot.tsx:23).
- MergeBadge: all merge reasons plus checks summary only in `title` (MergeBadge.tsx:11-22). In compact list row only the primary label is visible; the multiple reasons and check counts are hover-only.
- ReviewCard "agent removed after finishing" explanatory title (:83).
- StartReviewDialog repo full sha `title` (:78).
- RefsTable cells: full name, `sha subject`, author, date (title) (RefsTable.tsx:43,47,51,55) -- the commit sha is only in the title.
- Repo header upstream button: `title` = cache path + "Click to copy the cache path" (ReposPane.tsx:81): copy affordance is entirely hidden (looks like plain muted monospace text; hover underline+accent only).
- RemoveRepoDialog full path `title` (:35).

---
## 6. Tap targets & touch (phone ≤720px)

Estimated heights (CSS):
- MUI Button size small: ~30.75px tall (MUI default 4px/10px padding, 13px font ×1.75 line height + 8). Below 40px everywhere (all header buttons, row `New agent`, dialog buttons are medium ~36.5px). Only ReviewsList filter controls forced to 40px (R/ReviewsList.module.css:79-84).
- Tabs (both): padding 6px 10px, 13px font -> ~30px tall (`R/ReviewsPane.module.css:184`, `P/ReposPane.module.css:89`).
- FilterChip: 4px 9px, 12px font -> ~26px (Report.module.css:130).
- Segmented decision buttons: 4px 9px, 12px font -> ~25px tall, ~55px wide each (3 adjacent, no gaps) (Report.module.css:323). Primary action of the product, tiny on phone; no phone override.
- Profile tile: 6px 10px, 12.5px -> ~30px.
- `⋯` IconButton small: 30px square (MUI small = 5px padding + 20px icon = 30).
- `.linkButton`: padding 0, inline text height ~16-18px (ReviewsPane.tsx:254, ReportView:363,367) -> well under 40px.
- `.doneButton` (✓ Commented): padding 0 -> ~16px tall (FindingRow:62). `.anchor` links 11.5px font, no padding, ~14px tall (Report.module.css:300).
- `.toggle` finding head: whole row `findingHead` padding 8px 10px + 22px priority badge => ~38px; row itself is clickable (OK-ish).
- Switch: MUI default 58x38 with padding; in RepoReviewsCard whole `<label>` row clickable (6px padding), WatchedReposDialog only the switch (38px).
- PR list row: padding 8px + two lines (~18+16+3) ~ 53px OK. Repo list row ~ same.
- Group heading toggle (Dismissed): 8px+4px padding + 11px text ~ 28px (ReviewsList.module.css:86).
- Optional band toggle: 10px 2px 6px padding + 11px text ~ 30px.
- Radio (MUI small) in FixDialog: 34px; native radio in suggestions ~13px but label card is the target (OK).
- SearchBox: 7px*2 + 13px*~1.2 ~ 30px; compact 6px*2 ~ 28px.
- Chips: MUI Chip small = 24px (RefsTable chip forced 20px `!important` :79); ref chip 24px.
- Row-level `.upstream` button (ReposPane): 12px line ~ 15px tall, text-only copy target.
- RefsTable rows on phone: table-to-block; `New agent`/`New shell` appear only on `:hover`/`:focus-within` (RefsTable.module.css:83-97) -> on touch these actions never appear unless a child is focused; row has no tap handler; chips remain visible. Core "new agent on this branch" action is unreachable on phone from the table (header buttons act on the repo default only). Also on hover the chips (workspaces) are replaced, so hovering hides which workspaces run there.

Hover-only affordances:
- RefsTable row actions (above).
- `.anchor:hover` underline (Report.module.css:307); `.upstream:hover` colour+underline; `.item:hover`; `.toggle:hover` (ReviewsList:107); `.tab:hover` (Repos only); no hover on Reviews tabs.
- `title` tooltips (section 5).
- "Add a note" button is visible; Ctrl/Cmd/Shift-click multi-select on finding rows (FindingRow.tsx:275,291) is modifier-only: no touch equivalent; selection UI has no visible checkbox (only border tint); Escape clears selection.

Phone-specific CSS in slice: only the three 720px blocks in 4.11. Not handled on phone: ReviewsPane header (6 buttons wrap via `flex-wrap`), TabRow (wraps), ReportView action bar (no `flex-wrap`: tally + 3 buttons in one row, `.tally` wraps but bar does not) Report.module.css:499, `.suggestions` 2-col grid and `.prosCons` 2-col grid (:418,465; no collapse), `.findingBody` left padding 44px (:381), `.findingHead` single row with id + anchor + 3 segment buttons (nowrap, `min-width:0` only on title), dialogs (not fullScreen; `.row` with 220px Event select, :28-41; StartReviewDialog `.row` two selects side by side), WatchedReposDialog table 4 columns (`th+th` width 120px).

---
## 7. Keyboard & focus

### Shortcuts
- ReviewsList nav `onKeyDown` (R/ReviewsList.tsx:51-65): ArrowUp/ArrowDown move selection through `visibleOrder`, set selected and focus `#pr-<key>`. No Home/End, no Enter needed (selection follows focus). Not roving tabindex: every row is a tab stop.
- ReposList (P/ReposList.tsx:25-38): same ArrowUp/Down; same pattern.
- ReportView (R/ReportView.tsx:253-308) on `.findings` container: ArrowUp/Down move focused finding (calls `findingFocused` and focuses `toggle-<id>`); Enter/Space toggle expand; `c`/`f`/`s` decide Comment/Fix/Skip (R/report.ts:264); `1`-`9` choose suggestion if expanded; Backspace clears decision; Escape clears multi-selection (when selection exists). Ignored when target is input/textarea/[role=menu] or with meta/ctrl/alt. Not documented anywhere in UI (no shortcut hint, no tooltip, no help): hidden.
- Finding rows implement roving tabindex: toggle button `tabIndex={focused ? 0 : -1}` (FindingRow.tsx:286). Only toggle; the Decision buttons/anchors inside stay tab stops.
- SearchBox: Esc clears value and stops propagation (P/SearchBox.tsx:28); ReviewsList search has none.
- Dialog forms: AddRepoDialog and StartReviewDialog are `<form onSubmit>` so Enter submits; CommentDialog and FixDialog have no form (Enter in TextField inserts newline; no Cmd+Enter shortcut).
- Click modifiers: Meta/Ctrl/Shift+click on finding head toggles selection (FindingRow.tsx:275,291).

### Focus styles
- Custom `:focus-visible`: `.item` (R/ReviewsList.module.css:149, P/ReposList.module.css:71) `2px solid --accent`, offset -2; `.tab` Repos only (P/ReposPane.module.css:110); `.toggle` finding (Report.module.css:248, box-shadow ring 2px accent 60%).
- `outline: none` with no replacement: `.findings` (Report.module.css:152, container), `.findingHead` (:229; div itself not focusable but ok), `.search input` `outline:0` (compensated by `.search:focus-within` border colour R/ReviewsList.module.css:19-30), SearchBox input (compensated by `:focus-within` border).
- No focus-visible rule for: Reviews `.tab` (R/ReviewsPane.module.css:184), `.filterChip`, `.profile`, `.segButton`, `.linkButton`, `.doneButton`, `.toggle` in ReviewCard (:16), `.toggle` list heading, `.upstream`. They fall back to the browser default outline (unstyled; since these set `border:0; background:none` the default UA ring remains), inconsistent look versus accent rings.
- Focus is also revealed for RefsTable actions via `:focus-within` (good, but chips are hidden then).

### Autofocus / focus return
- Only `autoFocus` in the slice: AddRepoDialog TextField (P/AddRepoDialog.tsx:146). StartReviewDialog, CommentDialog, FixDialog have no autofocus (MUI focuses the dialog container; first field is not focused). StartReviewDialog primary field "Workspace name" not focused.
- Focus return after dialogs: relies on MUI default (returns to previously focused element). Because dialogs are mounted from redux state, the trigger (e.g. `Comment on N…` whose label changes/disabled as report refreshes) may be re-rendered; no explicit handling. After "Remove" in ReviewCard the card disappears -> focus lost.
- ReviewsList selection after arrow nav moves focus manually.

### ARIA / roles
- `role=tablist`/`tab` + `aria-selected` (R/ReviewsPane.tsx:233; P/ReposPane.tsx:105), missing `aria-controls`/`tabpanel`; panel content not labelled.
- `role=toolbar aria-label="Filters"` (ReportView.tsx:111); `role=group` seg (FindingRow:25); `role=radiogroup` suggestions (:139, but items are `<label><input type=radio>` with no accessible group naming per option); `aria-pressed` on chips/tiles/segments; `aria-expanded` on toggles (ReviewsList:149, ReportView:411, FindingRow:287, ReviewCard:69); `aria-current="true"` on selected list rows (ReviewsList:172, ReposList:58); `<nav aria-label>` for both lists; `<section aria-label>` widely; `role=status` on OutOfDate strip and list warnings (R/ReviewsPane.tsx:198, ReviewsList:131,136); `role=alert` on Add repo preview error (AddRepoDialog:90); MUI Alert implies role=alert by default.
- `aria-label` on spinners (most), `role=img aria-label` icons (RepoSlots:32,37), `aria-hidden` on glyph chevrons.
- `FixDialog` radio `aria-disabled` on label (:21) while the Radio itself is `disabled`.
- Finding head `div` has `onClick` (mouse only) while the inner button handles keyboard — OK but duplicate click handlers (stopPropagation) FindingRow.tsx:274,289.
- Live regions: none dedicated; global Snackbar (App.tsx) is the only toast channel. Progress changes (e.g. `Starting…`, `checking…`) are not announced (no aria-live); "N of M profiles have submitted" Alert updates as report polls (Alert role=alert will re-announce each time? it mounts once, text mutates).
- Heading hierarchy: h1 PR title (ReviewsPane:89), h2 cards, h3 bands (ReportView:418); in sidebar h2 groups. RepoDetail h1; AddRepo etc. use DialogTitle (h2).
- Findings list lacks `role=list`; bands use `<section aria-label>`.
- Table semantics: RefsTable on phone becomes `display:block` rows (RefsTable.module.css:116-121) which drops table semantics in some browsers; thead visually hidden retained.

---
## 8. Terminology

### Concept words
- Agent vs workspace vs session vs shell:
  - "Review agent" (tab label R/ReviewsPane.tsx:222; model field label "Review agent model" StartReviewDialog:109), "reviewer" (StartReviewDialog:98 "every reviewer's prompt"; "one reviewer per profile" ReviewsPane:56), "profile" (ReportView alerts, filter chips "All profiles") = three words for the per-reviewer concept (profile / reviewer / review agent).
  - ReviewCard title uses `review.workspaceId` as the name of the review agent (R/ReviewCard.tsx:71,109 "Remove {workspaceId}?"), TabRow caption prints `workspaceId` (ReviewsPane.tsx:250), menu items print workspaceId (:269). The Remove dialog says "stops the review agent and deletes its workspace" (ReviewCard.tsx:112) i.e. agent == workspace.
  - "Start review" dialog field "Workspace name" (StartReviewDialog:62) & card text "A new workspace with the PR's head commit. The review agent runs…" (ReviewsPane.tsx:55), toast "Started {id}" (id = workspace name), button "Open agent" navigates to the agent whose id is `workspaceId`.
  - Fix dialog: "Start fix agent" (FixDialog:55), radio "Start a fix agent" (:79), "Send to {requester.workspaceId}" , "The agent that requested this review."; toast "Started {agent}." / "Sent to {id}."
  - Repos: buttons "New agent" and "New shell" (ReposPane:68,71, RefsTable:73,76) vs Reviews "Open agent"; tab "Workspaces" (ReposPane:16) lists the same things as "agents" elsewhere ("Workspaces" column RefsTable.tsx:34; "No workspace has this repo."); RemoveRepoDialog "Its N workspace(s)…" (P/RemoveRepoDialog.tsx:40) vs RemoveRepoReviewsNote "Review workspaces stay in Agents until you remove them." (RepoSlots.tsx:73).
  - Sidebar section called "Agents" (ReviewsPane.tsx:64 `sectionChosen("agents")`) while its rows are workspaces.
- Remove vs delete vs stop vs dismiss:
  - ReviewCard: button "Remove", title "Remove X?", body "stops the review agent and deletes its workspace" (R/ReviewCard.tsx:92,109,112); status "agent removed after finishing" (:84).
  - Repos: button "Remove", title "Remove X from the cache?", body "Deletes the cached copy…" (P/RemoveRepoDialog.tsx:32,35), confirm "Remove", toast "Removed {id} from the cache".
  - PR: "Dismiss"/"Restore"/"Dismissed" group (ReviewsPane.tsx:119-126; groups.ts groupTitles) -- not remove.
  - Decision: "Skip" (finding) vs "Dismiss" (PR) vs "skipped" (tally label).
  - "Clear filters" (ReviewsList:125) vs decision "clear" (Backspace, hidden) vs "Cancel".
- Environment vs env vs host:
  - "Environment" (WatchedReposDialog th :90, aria-label `Environment for …` :30, EnvironmentField), `review.environment` rendered via EnvBadge as the name; "{env}'s data may be out of date" (ReviewCard:61); "Reviewers on {environment}" (StartReviewDialog:87); "claude isn't installed on {environment}" (:49); "open the full report on {environment}" (FindingRow:325); "The fix agent runs on this machine" (FixDialog:89, "this machine" = local); `local` literal option (WatchedReposDialog:33, lowercase), vs "host" used for forge hosts ("hostsWithoutLogin", "Mine and requested don't include {hosts}: no login there" ReviewsList:132); "defaults.host"/"defaults.owners" config keys exposed in text (AddRepoDialog:33,39).
- Run vs tick vs check: "Check now", "checked 5m ago", "N repos watched · checking…" (ReviewsActions), "Checked Xm ago." (ReviewsPane:382), "Check this repo's open PRs every N minutes" (RepoReviewsCard:57); "Review will run" card title (ReviewsPane:46) vs button "Start review"/"Review" vs toast "Started X" vs "reviewing"/"reviewed" status words; "Fetch" (repos: fetch from upstream) vs "Check" (reviews: poll forge) vs "Update" ("Needs update" merge label).
- Review vs Post vs Comment vs Fix: Report action "Comment on N…" opens dialog titled "Post a review on owner/repo#n" with confirm "Post review", event select "Event" options "Comment/Request changes/Approve"; finding decision "Comment" means "include in posted review"; verdict labels lowercase "request changes", "comment", "approve" (R/report.ts:119). "Event" is a GitHub API term, not user-friendly.
- "PR" vs "pull request": mixed in same strings: "Watch pull requests", "Check this repo's open PRs…", "each new PR that matches" (RepoReviewsCard:57,69), "Filter pull requests", "Select a pull request.", "Review requested from you". Card name "Pull request reviews" (RepoReviewsCard:41) vs section name "Reviews".
- "Repo" vs "repository": always "repo" (OK). "cache"/"cached" vs "Watched": "Watched repos" (dialog) vs "Choose repos to watch" vs "Watch pull requests" vs "No repos watched".
- "GitHub" vs "Forgejo": "Open on GitHub/Forgejo" depends on forge (ReviewsPane:98) but other strings hard-code "GitHub": "View on GitHub" (actionsSlice:96 toast action), "Open on GitHub" (CommentDialog:149), "unsubmitted review… on GitHub" (:153), "nothing is posted to GitHub" (ReviewsPane:57), "Ask Claude" title "post to GitHub" (:102), "view on GitHub" (FindingRow:75). Forgejo PRs would see wrong text.
- "Findings"/"decisions": tab "Findings", but text "These decisions stay with {sha}" (ReviewsPane:199), "Fix N finding(s)", "Review summary" (CommentDialog:118) vs "Review" (title dialog "Review owner/repo#n", StartReviewDialog:155) -- same word for start vs post.
- "Requester": "Requested by {x}" chip (ReviewsPane:167), "Review requested from you" chip vs "review requested" summary vs "Review requested from me" filter (ReviewsList:20).
- Merge labels: "Ready to merge", "Needs update", "Checks running", "Status unknown" (groups.ts:16) -- "Draft" appears both as chip (ReviewsPane:159) and merge label.
- "Claude": brand name in button "Ask Claude" (ReviewsPane:111) while rest says "agent".

### Button casing and verb style
- Sentence case labels everywhere (good consistency): "Check now", "Watched repos", "Clear filters", "Edit before starting", "Open full report", "Add repo", "Fetch all", "Start review", "Post review", "Show in Reviews" (proper noun capital), "Review rules…".
- Exceptions / mixed: "Ask Claude", "Open on GitHub" (proper nouns). Verb-noun style mostly; some single-word verbs ("Fetch", "Remove", "Dismiss", "Restore", "Skip", "Edit", "Done", "Cancel").
- Ellipsis usage: "Comment…", "Fix…", "Comment on N…" open dialogs, per convention; "Review rules…" navigates; but "Edit before starting" (opens dialog) and "Watched repos" (opens dialog) and "Add repo" (opens dialog) have no ellipsis. "Review"/"Review again" opens nothing (direct start). Inconsistent.
- Confirm button states: "Starting…" / "Cloning…" / "Fetching…" (progressive) for Reviews+Add+Fetch all, but Post review and Fix send keep static label with a spinner startIcon; Fetch (single) keeps static label.
- Label shifting: `Comment…`/`Fix…` vs `Comment on 3…`/`Fix 3…` (ReportView:469,472).
- Dialog titles: sentence/title mix: "Review owner/repo#n" (verb), "Post a review on …", "Fix 3 findings", "Watched repos" (noun), "Add a repo to the cache", "Remove X from the cache?" (question); ReviewCard "Remove X?".
- Cancel vs Done: WatchedReposDialog has only `Done` (+ `Review rules…`), others have `Cancel` + action.
- Dismissed-state copy: "agent removed after finishing", "reviewing" lowercase status words vs "Reviewing" group titles.

### Confirmation dialog wording
- ReviewCard remove: Title "Remove {workspaceId}?" ; body states consequence + that PR returns to "To review"; buttons Cancel / Remove (error contained). Uses `DialogContentText`.
- RemoveRepoDialog: Title "Remove {name} from the cache?"; prose lists what is deleted (path+size), what stays working, review impact; Cancel / Remove. Uses custom `.prose` class instead of DialogContentText -> different font-size/colour (text vs text-muted).
- No confirmation for: Dismiss PR, Auto-review toggles (starts agents automatically, cost-bearing), Post review (preview dialog is itself the confirm), Send fix, finding decisions.
- Destructive/costly asymmetry: "Remove" review agent deletes workspace changes (confirmed); "Fetch all" no confirm (fine).

---
## 9. Web vs desktop

- No direct `isWeb()`/`isTauri()`/platform/transport references in features/reviews or features/repos (grep returned none).
- Indirect gating via `api` abstraction: `api.openExternal(url)` for all links (ReviewsPane.tsx:97,141; FindingRow.tsx:72, 307; CommentDialog.tsx:149). Anchors have real `href` (FindingRow:68,82,307,331) but `preventDefault` + `openExternal`. In web the app presumably opens a tab; `href="#agent-id"` on fix_sent link (FindingRow:82) is a fake hash.
- "Open full report": `openFullReport` writes the HTML report "to the app's cache and opens it in the browser" (R/reportsSlice.ts: doc comment :118) -- desktop-oriented wording; thunk returns a path string; web implementation unknown (not in this slice); button is rendered on both.
- `navigator.clipboard.writeText` for copy path (P/ReposPane.tsx:44): clipboard API needs secure context in web; error toast handles failure.
- Repos section = local ws cache (`ws cache`): "Cloning keeps a bare copy under the cache directory" (AddRepoDialog:152), `repo.path` shown, "Install ws (make build in this repo) and put it on your PATH." (ReposPane:166) -- desktop/dev-only instruction shown to web users if `ws_missing` ever returns; `gh` instructions in GhAlert (`brew install gh`, `gh auth login`) macOS-specific (ReviewsPane.tsx:18).
- Remote "environments" (remote enrolled hosts) concept: `useEnvironmentBlock`, EnvBadge, `local` options show only if environments are enrolled (WatchedReposDialog:25, `environments.length > 0`), i.e. UI varies by enrolment, not platform. Web ("Workspace Online") would probably see only `local`.
- Keyboard-only features (c/f/s, arrows, modifier-click) assume a physical keyboard (any platform).
- Nothing web-only or Tauri-only in these components; platform differences are hidden in `api` (not audited).

---
## 10. Inconsistencies / UX problems (numbered)

1. Two tab implementations with different CSS: Reviews tabs have no hover/focus-visible (R/ReviewsPane.module.css:184-199) while Repos tabs do (P/ReposPane.module.css:89-113); radius 7px vs 8px; neither is MUI Tabs, neither has keyboard arrow nav / aria-controls (R/ReviewsPane.tsx:233, P/ReposPane.tsx:105).
2. Two search boxes: `.search` in ReviewsList (R/ReviewsList.tsx:68) duplicates SearchBox (P/SearchBox.tsx); only SearchBox clears on Esc and hides the native cancel button.
3. Selected-row colour hard-coded `#233047` in Reviews list (R/ReviewsList.module.css:146) vs `var(--selected)` in Repos list (P/ReposList.module.css:68): copy-pasted `.item/.heading/.group/.age/.row` CSS between the two lists.
4. Three badge/chip systems in one view: MUI `Chip` (ReviewsPane.tsx:134,162; RefsTable.tsx:61), hand-rolled pill spans (`.chip/.warnChip` ReviewsPane.module.css:57, `.auto` ReviewCard.module.css:32), MergeBadge (own), plus `.kind/.modelChip/.smallChip/.defaultChip` with different radii (999/10/5) and paddings.
5. Hard-coded dark-only hex colours for band/priority/segmented states (Report.module.css:180,260,267,272,277,319,344,349,353,412) and `#f85149` (ReviewsPane.module.css:54) / `#f2c27a` (:131) next to existing tokens `--danger`/`--status-needs-input`; blocks theming.
6. Status communicated by colour alone: PrDot in list rows (R/PrDot.tsx:23, title only); pending profile tile blue dot static (Report.module.css:90); tally squares; priority badge colour bands plus number (OK).
7. Merge reasons/check summary only in native `title` (R/MergeBadge.tsx:22): invisible on touch, and compact list badge hides all but the primary reason.
8. Ask Claude's only explanation is a native `title` (R/ReviewsPane.tsx:102) and mentions "GitHub" even for Forgejo PRs; same hard-coded "GitHub" strings in R/CommentDialog.tsx:149,153 and R/actionsSlice.ts:96 ("View on GitHub") when `pr.forge` can be forgejo.
9. Hidden copy affordance: repo upstream is a button styled as muted text; the click-to-copy hint is only a `title` (P/ReposPane.tsx:81, ReposPane.module.css:50-68).
10. RefsTable row actions appear only on hover/focus-within and replace the workspace chips (P/RefsTable.module.css:83-97): not reachable on touch, and hovering hides which workspaces are on the ref; rows have no tap target for "New agent on branch".
11. Decision segmented control (Comment/Fix/Skip, R/FindingRow.tsx:22) is ~25px tall hand-rolled, no focus-visible style, nowrap row with id+anchor on one line (Report.module.css:222) with no phone layout (Report.module.css has zero media queries). Keyboard shortcuts c/f/s/1-9/Backspace (ReportView.tsx:253) are undiscoverable (no hints) and multi-select is modifier-click only (FindingRow.tsx:275).
12. Action bar `Comment…`/`Fix…` disabled with no visible reason; label drops count when disabled (R/ReportView.tsx:467-473); `Open full report` disabled offline without reason beside it; no wrap on narrow widths (Report.module.css:499).
13. Feedback split is inconsistent: Post/Fix errors inline in dialog but success toast; Start review errors inline when edited plan (R/reviewsSlice.ts:233) but toast when quick-start; single Fetch error inline Alert (P/ReposPane.tsx:99) vs Fetch all toast (reposSlice.ts:134); finding decide errors only toast; per-repo fetch success has no toast while Fetch all has.
14. Remove toast uses `info` ("Removed X from the cache", P/reposSlice.ts:188) while add/start use `success`.
15. Dismiss/Restore PR have no confirmation, toast, or undo; the PR row jumps between groups (R/ReviewsPane.tsx:119-126).
16. Switches (watch/auto-review) have no optimistic or pending state and failures only toast; disabled auto-review switch has no reason (R/RepoReviewsCard.tsx:71-75, WatchedReposDialog.tsx:50-55).
17. Dialog close protection inconsistent: Comment/Fix/Add block Esc/backdrop while busy, StartReviewDialog doesn't (R/StartReviewDialog.tsx:157 vs Cancel disabled :139); RemoveRepo/ReviewCard confirm close immediately and fire the thunk (no pending state in dialog; ReviewCard card vanishes).
18. Dialog loading spinners: only some have aria-labels (StartReviewDialog.tsx:166 missing; ReposActions spinner missing :25); spinner sizes vary 12/14/18/20; button spinners keep static label (Comment/Fix) while others change to "Starting…"/"Cloning…".
19. No autofocus on StartReviewDialog/CommentDialog/FixDialog first control; only AddRepoDialog has autoFocus (P/AddRepoDialog.tsx:146). Comment/Fix dialogs have no Cmd+Enter submit.
20. Dialogs are not phone-adapted: no `fullScreen`, `.row` with fixed 220px select (ActionDialogs.module.css:38), two selects side by side (StartReviewDialog.module.css:46), 4-column table in WatchedReposDialog; `.findingBody` indent 44px; 2-col suggestions/pros-cons grids (Report.module.css:416,463).
21. Tap targets below 40px nearly everywhere on phone (small Buttons ~31px, tabs ~30px, chips 26px, seg buttons 25px, link buttons ~16px, doneButton ~16px); only ReviewsList filters get a 720px override (R/ReviewsList.module.css:79).
22. Terminology split: profile / reviewer / review agent; agent vs workspace (ReviewCard shows workspaceId as agent name; Repos tab "Workspaces" vs button "New agent"); PR vs pull request in the same sentence (RepoReviewsCard.tsx:57,69); "Event" label for review verdict (CommentDialog.tsx:126); "Comment" meaning both decision and review event; Remove/Delete/Stop used together in one dialog body (ReviewCard.tsx:112); "Review" is both the start verb (button, dialog title) and the object.
23. Ellipsis convention inconsistent: "Comment…", "Fix…", "Review rules…" have it; "Edit before starting", "Watched repos", "Add repo", "Choose repos to watch" (all open dialogs) do not.
24. Collapsible toggles are inconsistent: Dismissed group and Optional band use `▸/▾` glyph (different markup/size), ReviewCard toggle (status dot + name, R/ReviewCard.tsx:69) has no affordance glyph at all, Note collapses one way only, finding row expands via whole-head click plus inner button (double handler, FindingRow.tsx:274,289).
25. Heading/typography drift: h1 18px/650 in both panes; card h2 13px/650; `.band`, `.heading`, table `th` all 11px uppercase 0.06em but defined 6+ times; 650 weight; `.muted` is 11.5px in Report vs 12px elsewhere; font-size 12.5 vs 13; radii 3/5/6/7/8/10/999.
26. No motion: no transitions on hover/selection/expand; expanded finding/ReviewCard pops instantly; no reduced-motion handling needed but also no animated "pending" cue (Report.module.css:90 static dot).
27. Remote/offline state dims with opacity 0.7 (ReviewCard.module.css:74, RepoReviewsCard.module.css:62, Report.module.css:535) and read-only findings 0.6 (:214), FixDialog disabled target 0.6 (ActionDialogs.module.css:112): reduced contrast on text that must stay legible; reason for dimming is separate text (sometimes absent for read-only: just muted "read-only" word, FindingRow.tsx:314).
28. Info-alert styling hack: `.info` with `!important` colours (P/RepoDialogs.module.css:47-50) for Add repo; Comment dialog info Alert uses default MUI info style (CommentDialog.tsx:141) -> two looks for the same severity. ReviewsList warnings and out-of-date strip are bespoke amber boxes instead of `Alert severity=warning`, so warning styling differs from other warnings (rounded 6/8px, no icon).
29. Link/anchor semantics: `<a href>` with preventDefault for external; fix-sent link `href="#agentId"` (FindingRow.tsx:82) is a fake route; `.linkButton` duplicated with different weights (ReviewsPane.module.css:207 vs Report.module.css:31) and is a `<button>` inside Alert sentence (ReportView.tsx:363).
30. Hidden platform-specific copy in universal UI: `brew install gh` (ReviewsPane.tsx:18), "make build in this repo" (ReposPane.tsx:166), "Settings › Forges" arrow glyph (WatchedReposDialog.tsx:17) vs `→`/`·` elsewhere, "Open full report" says it opens in browser; "Cloning keeps a bare copy under the cache directory" is implementation detail.
31. Table-to-block responsive transform strips table semantics and uses `display:block` for `tr/td` (RefsTable.module.css:116) while header is clip-hidden; Workspaces tab uses a list not a table, with different layout.
32. Stale/defensive code: `Card !== undefined` / `Icons !== undefined` / `Watch !== undefined` checks (P/ReposPane.tsx:97, P/ReposList.tsx:63, P/AddRepoDialog.tsx:155) imply Reviews is optional but `import.meta.glob` eagerly couples the two features; the Remove dialog sentence is injected via a slot and wrapped in `<p>` even when `Note` returns null (empty `<p>` rendered when not watched: P/RemoveRepoDialog.tsx:44-48).
33. Empty states of mixed quality: "No pull requests to show." without suggesting Clear filters (R/ReviewsList.tsx:140); RefsTable has no empty state for no branches / no filter match; ReposPane renders blank string while loading (ReposPane.tsx:184); StartReviewDialog loader unlabeled.
34. Replies polled every 4s in ReviewCard (R/ReviewCard.tsx:17) and findings refetched on mount `refresh:true` with no "updated" indicator; progress "N of M profiles have submitted" is the only live cue.
