# PR 3 implementation check (T36)

Screenshots and layout checks of `desktop/` at the end of PR 3, made on 2026-12-02 with
[`docs/ui/screenshots/shoot-app.mjs`](../../ui/screenshots/shoot-app.mjs) (Vite dev server, Playwright 1.65.1,
Chromium headless shell, the mock backends `desktop/test/tauri-mock.js` and `web-mock.js`). The screenshots are in
[`docs/ui/screenshots/`](../../ui/screenshots/README.md) (110 PNGs, 17 MB), the images `desktop/README.md` links in
`desktop/docs/` (103 PNGs). No app code was changed; the only code change outside `docs/` is `desktop/test/tauri-mock.js` (it gained `review_decide`, `review_comment_plan` and `cache_fetch`; the file is a test mock, and the Post drawer cannot be shot without them). Every fix below is a task for someone else; the table in
[Findings](#findings-as-fix-tasks) names the file, the selector and the mockup screen each one breaks.

## Method

| Item | Value |
|---|---|
| Screens | 28 (list in the [gallery](../../ui/screenshots/README.md)), each opened by clicking through the app (rail on desktop; bottom bar and More sheet on a phone) |
| Variants checked | each screen at 1440 × 900 (scale 1) and 390 × 844 (scale 3, `isMobile`, `hasTouch`), in light and dark: **117 checked shots** (56 desktop and 58 phone in the default scheme, plus 3 for High contrast / Graphite). Every screen has all four theme × width images, except the More sheet (phone only) |
| Motion | `prefers-reduced-motion: reduce`; theme set through `localStorage` (`ws.theme`, `ws.scheme`) before load |
| Interactive elements | `button, a[href], [role=button/tab/menuitem/option/treeitem/switch/checkbox/radio/slider], input, select, textarea, summary` that are visible, not under an `aria-hidden` or `sr-only` ancestor, and **hit** by `elementFromPoint` at their centre (so elements behind a drawer, sheet or dialog are not counted). A text field is measured by its outlined box, not the inner `<input>` |
| Not counted | The "Skip to content" link (off-screen until focused) |
| Phone elements checked | 762 in the 58 default-scheme phone shots |
| Pointer | parked in the bottom-right corner before each capture, so no hover tooltip is painted over a shot |

## Check results

### 1. Tap targets at 390 px

Rule ([accessibility.md](../../ui/accessibility.md#tap-targets)): 44 × 44 recommended, never below 40 × 40.

| Measure | Result |
|---|---|
| Phone shots with at least one element **under 40** in a side | **36 of 58** |
| Distinct elements under 40 (selector + size) | **42** (table below) |
| Distinct elements 40–43.9 (below the 44 target, allowed) | 36 (table below) |
| Elements ≥ 44 | the rest of the 726 |

**Offenders: below 40 px** (fix tasks F1–F4):

| Element | Size (px) | Screens |
|---|---|---|
| `input ""` | 250x38.3 | agents-list, web-agents-list |
| `button "Show hidden (3)"` | 105.4x24 | agents-list, web-agents-list |
| `button "All"` | 51.3x24 | agents-list, loops-list, artifacts-list, web-agents-list |
| `button "This machine"` | 89.4x24 | agents-list, loops-list, web-agents-list |
| `button "linux-server online"` | 132.7x24 | agents-list, loops-list, web-agents-list |
| `button "win-rig offline"` | 105.8x24 | agents-list, loops-list, web-agents-list |
| `button "Deploy runbook"` | 122.1x24 | agents-detail, conversation-needs-input |
| `button "Rollback"` | 84x24 | agents-detail, conversation-needs-input |
| `textarea "Message"` | 314.5x33 | agents-detail, conversation-needs-input, terminal-tab |
| `button "Open artifact Pitch: cache s"` | 146.1x24 | conversation-needs-input |
| `button "Open artifact login-error.pn"` | 115.4x24 | conversation-needs-input |
| `button "+1 more"` | 62.4x24 | conversation-needs-input |
| `input ""` | 366x38.3 | reviews-list |
| `button "gosonnet-5-5request changes1"` | 251.7x24 | reviews-report, reviews-report-decided |
| `button "securitysonnet-5-5comment1 w"` | 239x24 | reviews-report, reviews-report-decided |
| `button "All profiles"` | 93.4x24 | reviews-report, reviews-report-decided |
| `button "go"` | 31.4x24 | reviews-report, reviews-report-decided |
| `button "security"` | 59.3x24 | reviews-report, reviews-report-decided |
| `button "Any category"` | 108x24 | reviews-report, reviews-report-decided |
| `button "correctness"` | 80x24 | reviews-report, reviews-report-decided |
| `button "secrets"` | 56.7x24 | reviews-report, reviews-report-decided |
| `button "Hide decided"` | 88.1x24 | reviews-report, reviews-report-decided |
| `a "internal/edge/cache.go:48-61"` | 184.8x16.5 | reviews-report, reviews-report-decided |
| `button "Comment"` | 84.7x36 | reviews-report, reviews-report-decided |
| `button "Fix"` | 43.7x36 | reviews-report, reviews-report-decided |
| `button "Skip"` | 52.2x36 | reviews-report, reviews-report-decided |
| `a "internal/edge/store.go:22"` | 165x16.5 | reviews-report, reviews-report-decided |
| `button._link_vyy5a_84 "loop-deps-bump-1a2b3c4d"` | 155.4x19.5 | loops-detail |
| `input "Nightly deps bump"` | 316x38.3 | loops-form |
| `input ""` | 120x38.3 | loops-form |
| `input ""` | 316x38.3 | loops-form |
| `input ""` | 259.3x38.3 | repos-list, toast-stack |
| `input ""` | 358x38.3 | repos-detail |
| `button "docs-sweep-1a2b3c4d"` | 138.8x24 | repos-detail |
| `button "Images"` | 77.4x24 | artifacts-list |
| `button "Documents"` | 98.7x24 | artifacts-list |
| `button "Text"` | 60x24 | artifacts-list |
| `input ""` | 374x38.3 | artifacts-list |
| `a "Rollback"` | 56.9x16 | wiki-page |
| `button "System"` | 70.7x36 | settings-appearance, web-settings-appearance |
| `button "Light"` | 55.4x36 | settings-appearance, web-settings-appearance |
| `button "Dark"` | 54.6x36 | settings-appearance, web-settings-appearance |

**Between 40 and 44 px** (below the target; no task, but T38 can pad them):

| Element | Size (px) | Screens |
|---|---|---|
| `button "Restore stopped agents"` | 147.4x40 | agents-list, web-agents-list |
| `button "New shell…"` | 87.7x40 | agents-list, web-agents-list |
| `button "New agent…"` | 92.4x40 | agents-list, web-agents-list |
| `button "Send"` | 53.5x40 | agents-detail, terminal-tab |
| `button._toggle_sf4ot_14 "Started from this workspace "` | 352x40.5 | conversation-needs-input |
| `button "Attach"` | 64x40 | conversation-needs-input |
| `button "Check now"` | 73.7x40 | reviews-list |
| `button "Edit before starting"` | 120.6x40 | reviews-pr |
| `button "Open full report"` | 100.5x40 | reviews-report-decided |
| `button "Edit"` | 64x40 | reviews-post-drawer |
| `button "New loop…"` | 85.7x40 | loops-list |
| `button "Add repo…"` | 85x40 | repos-list, toast-stack |
| `button "Copy cache path"` | 64x40 | repos-detail |
| `button "New agent here on main"` | 99.2x40 | repos-detail |
| `button "New shell here on main"` | 94.5x40 | repos-detail |
| `button "Upload…"` | 73x40 | artifacts-list |
| `button._link_i4rmg_26 "fix-login"` | 51.2x40 | artifacts-markdown |
| `button._link_i4rmg_26 "build-rig"` | 52.8x40 | artifacts-markdown |
| `button "Comments (4)"` | 358x40 | artifacts-markdown |
| `button "Runbooks"` | 69x40 | wiki-page |
| `button "Rollback"` | 64x40 | wiki-page |
| `button "Hosts"` | 64x40 | wiki-page |
| `button "Back"` | 67.1x40 | settings-appearance, settings-models, settings-environments, web-settings-appearance |
| `button "Restart daemon"` | 130.3x40 | settings-models |
| `button "Test connection"` | 101.6x40 | settings-models |
| `button "Edit…"` | 44.9x40 | settings-models |
| `button "Remove…"` | 69x40 | settings-models |
| `button "Rotate linux-server"` | 59.6x40 | settings-environments |
| `button "Remove linux-server"` | 69x40 | settings-environments |
| `button "Rotate win-rig"` | 59.6x40 | settings-environments |
| `button "Remove win-rig"` | 69x40 | settings-environments |
| `button "Rotate lab-pi"` | 59.6x40 | settings-environments |
| `button "Cancel lab-pi"` | 61.6x40 | settings-environments |
| `button "Add environment…"` | 131.3x40 | settings-environments |
| `button "Copy Current CA fingerprint"` | 40.2x40 | settings-environments |
| `button "Rotate CA…"` | 90.4x40 | settings-environments |

The 24 px chips (`_chip_…`: the filter chips, the Wiki and Artifacts chips in conversations, the report's profile and
category chips), the 36 px `Comment / Fix / Skip` toggles and the 16–20 px inline links are the structural cases;
everything else under 40 is a text field of 33–38 px or a small link.

### 2. Sideways scroll

`document.documentElement.scrollWidth <= innerWidth`: **0 px over on all 117 shots** (59 at 390, 58 at 1440).
Passes.

### 3. The page itself scrolls vertically on desktop

Not in the task's list, found while measuring: at 1440 × 900 `document.documentElement.scrollHeight` is larger than
the window on **20 of the 56 desktop shots**: Agents list and its drawer/dialog states +344 px (1244 vs 900),
Agents detail, conversation, terminal and the confirm dialog +282, Loops detail +947, Stats +760. On a phone it is
0 on all 58. The shell (`App.module.css` `._root_`) is exactly 900 px high with `overflow: hidden` on `body`, so the
page does not show a scroll bar, but a column inside `._body_` (824 px) grows past it: its last rows paint over
the status bar (visible in `agents-list-dark-desktop.png`), and a `scrollIntoView` (clicking a row does it) scrolls
the whole page and moves the top bar out of view (seen in an exploratory shot of `docs-sweep`). Fix F5.

### 4. Overlap of interactive elements

Pairs of interactive elements whose boxes intersect by more than 4 px² and where neither contains the other:
**0 pairs on all 117 shots.** Passes.

### 5. Toasts versus the bottom nav and the reply box

Toast stack shot (three *Fetch all* toasts in Repos), at 1440 and 390, light and dark: **4 shots, 0 px of overlap**
with the `nav[aria-label=Sections]` or any `Message` field. On the phone the toast stack is at y 667–780 and the
bottom bar at y 788–844: 8 px apart (probed directly). Limit: the reply box is not on the Repos screen, so a toast
over an open conversation was not measured (no action in the mock raises a toast on that screen).

### 6. Contrast spot checks

10 visible text elements per shot (every n-th text node in the viewport, computed colour against the first opaque
background up the tree, WCAG ratio; large text needs 3, other text 4.5). 558 samples per theme (Default scheme):

| Theme / scheme | Samples | Lowest ratio | Below the threshold | of which disabled controls (exempt) |
|---|---|---|---|---|
| dark / default | 558 | 2.55 | 3 | 3 distinct |
| light / default | 558 | 1.84 | 0 | 3 distinct |
| dark / High contrast | 10 | 10.14 | 0 | 0 |
| dark / Graphite | 10 | 5.16 | 0 | 0 |
| light / High contrast (Settings › Appearance, phone) | 10 | 7.22 | 0 | 0 |

(The "lowest ratio" of the Default rows is a disabled control; the lowest enabled text is 3.55 in dark and 4.52 in light.)

| Theme | Element | Text | Ratio | Needs | Result | Seen on |
|---|---|---|---|---|---|---|
| dark | button "Send" | Send | 2.55 | 4.5 | disabled (exempt) | agents-detail phone |
| light | button "Send" | Send | 1.84 | 4.5 | disabled (exempt) | agents-detail phone |
| dark | button "Copy" | Copy | 2.71 | 4.5 | disabled (exempt) | terminal-tab phone |
| light | button "Copy" | Copy | 1.87 | 4.5 | disabled (exempt) | terminal-tab phone |
| dark | span1 "local · its own environment" | local · its own environm | 3.33 | 4.5 | disabled (exempt) | agents-new-drawer desktop, agents-new-drawer phone |
| light | span1 "local · its own environment" | local · its own environm | 3.04 | 4.5 | disabled (exempt) | agents-new-drawer desktop, agents-new-drawer phone |
| dark | button "Remove win-rig" | Remove… | 3.55 | 4.5 | **fail** | settings-environments desktop |
| dark | button "Remove linux-server" | Remove… | 3.55 | 4.5 | **fail** | settings-environments phone |
| dark | button "Cancel lab-pi" | Cancel… | 3.55 | 4.5 | **fail** | settings-environments phone |

Real failure: the danger text on the Environments rows (`Remove…`, `Cancel…`) is 3.55:1 in dark (12 px text; needs
4.5). `docs/ui/contrast.md` lists the danger token on `--color-bg` as passing, so the button text is probably on a
lighter surface (the row card) than the table assumes: fix F6.

### 7. Cold load with `ws.theme=light`

A screenshot straight after `domcontentloaded` (and the computed colours at that event and at the first animation frame):

| Theme | Width | `data-theme` at DOMContentLoaded | `body` background | Mean luminance of the first screenshot (0–255) | Result |
|---|---|---|---|---|---|
| light | desktop | light | rgb(246, 248, 250) | 246.2 | no dark frame |
| light | phone | light | rgb(246, 248, 250) | 243.1 | no dark frame |
| dark (control) | desktop | dark | rgb(15, 17, 21) | 21.5 | |
| dark (control) | phone | dark | rgb(15, 17, 21) | 35.3 | |

The pre-paint script sets `data-theme` before the first frame (it is already `light` at `DOMContentLoaded`;
`<html>` background is transparent, the canvas takes `color-scheme: light`). Passes.

### 8. Mock gaps and errors

| What | Count | Meaning |
|---|---|---|
| `tauri-mock: unhandled command` (any) | **0** in this run | `cache_fetch` (4 shots of the toast stack) and `review_decide` were the two warnings of the first run; `tauri-mock.js` now handles both (plus `review_comment_plan`), so deciding a finding enables *Comment…* and the Post drawer can be shot |
| Page error `Cannot read properties of undefined (reading 'unregisterListener')` | 109 in the gallery run, 99 in the README run (not re-run) | The mock has no `__TAURI_EVENT_PLUGIN_INTERNALS__`; `App.tsx:136` (`followTray` clean-up) throws on unmount. A mock gap, filtered by the script |
| Page error `Cannot read properties of null (reading 'length')` | every time a **remote** loop is opened (log-triage, Disk watch) or edited | Whole-screen crash (blank screen) on mock data: either the mock lacks a field or the loop view lacks a null guard. F7 |
| Redux dev warning `Selector unknown returned a different result` | once per Remove dialog | `features/agents/RemoveDialog.tsx:36` selects a new array each call. F8 |
| Other console errors or page errors in the 117 shots | 0 | |

## Findings as fix tasks

| Id | File | Selector / element | What is wrong | Mockup it breaks |
|---|---|---|---|---|
| F1 | `ui/chips.module.css` (`._chip_`), `ui/ChipButton.tsx` | `button._chip_…` (filters, "Show hidden", artifact and wiki chips, report chips) | 24 px tall on a phone; needs ≥ 40 (44 target) | `agents.html#agents-list`, `conversation.html#conversation-needs-input`, `report.html#report-findings` |
| F2 | `features/reviews/` finding rows (`MuiToggleButtonGroup-grouped`) | `Comment` 84.7 × 36, `Fix` 43.7 × 36, `Skip` 52.2 × 36 | Under 40 px high and `Fix` under 40 wide | `report.html#report-findings` |
| F3 | text fields in `features/*` (filter, search, repo, loop form) | `.MuiInputBase-root` 33–38 px | Under 40 on a phone | `states.html#states-empty`, `loops.html#loops-form` |
| F4 | inline links: `a._anchor_` (report file:line, 16.5 px), wiki `a` (16 px), `button._link_` (19.5 px) | | Under 40 | `report.html#report-findings`, `wiki.html#wiki-page` |
| F5 | `App.module.css` (`._body_`) and the list column in `features/agents`, Loops and Stats panes | the scroll container of the list column | A column grows past the 824 px body (needs `min-height: 0; overflow: auto`), so the page scrolls by 282–947 px on desktop and rows paint over the status bar | `shell.html#shell-wide`, `agents.html#agents-list` |
| F6 | `features/settings/EnvironmentsGroup.module.css` (danger buttons) | `Remove…`, `Cancel…` on the environment rows | 3.55:1 in dark | `settings-2.html#settings-environments` |
| F7 | `features/loops/` (loop view for a remote environment) | opening *log-triage* or *Disk watch* | Throws `null.length` and blanks the app | `loops.html#loops-detail` |
| F8 | `features/agents/RemoveDialog.tsx:36` | `useSelector` | Returns a new reference every render | `dialogs.html#dialogs-confirm` |
| F9 | `features/settings/AboutGroup.tsx` / the phone settings pane | *Keyboard shortcuts…* (last control of About) | At the end of the scroll the button is half under the bottom bar: a real tap lands on the bar. The sticky "Back / About" bar also covers the "Locations" heading. The pane needs bottom padding of the nav height + safe area. The shot used a scripted click | `shell.html#shell-shortcuts`, `settings-2.html#settings-about` |
| F10 | `features/reviews/` list column | rows | The 300 px column squeezes the row: titles are cut to `#311 Move r…` or lost (`To review  39d ago  Checks failing`), the status chips run out of the column | `reviews.html#reviews-list` |
| F11 | `desktop/test/tauri-mock.js` | `__TAURI_EVENT_PLUGIN_INTERNALS__` | Missing event-plugin internals (see 8). `review_decide`, `review_comment_plan` and `cache_fetch` were added in this task | |
| F12 | `features/reviews/ReportView.tsx` + `Report.module.css` (`.actionBar`) | `Comment on 1…` and `Fix…` in the report footer on a phone | The second row of the footer is at y 796–836, under the 56 px bottom bar (y 788–844): a real tap hits the bar, so *Comment…* and *Fix…* cannot be used on a phone. The shot of the Post drawer clicks the button by script | `report.html#report-post`, `report.html#report-findings` |
| F13 | `features/reviews/CommentDialog.tsx` + the drawer footer | `Post review` with its `Ctrl Enter` hint | On a phone the button label wraps ("Post / review") and spills out of the button beside the Cancel text, and the `Ctrl Enter` hint is useless without a keyboard: hide the hint on a coarse pointer, keep the label on one line | `report.html#report-post` |
| F14 | the phone stacked pane in `features/settings/` (`SettingsPane`, `._stackedPane_`) | the `Appearance` pane header | On a phone the pane starts at y 254 (the pane's `main` is 590 px high in an 844 px window): a 254 px empty band above *Back / Appearance* in `settings-appearance-*-phone.png`. Other settings panes were not measured | `shell.html#shell-appearance` |
| F2 (addition) | `ui/SegmentedControl` | Settings › Appearance `System` 70.7 × 36, `Light` 55.4 × 36, `Dark` 54.6 × 36 | Under 40 px high on a phone, like the Comment / Fix / Skip toggles | `shell.html#shell-appearance` |

## Deviations from the mockups

Each shot compared with its mockup screen (desktop dark, and phone where it differs). "Change" says which side
should move, with the reason from `docs/ui`. Where the answer is the mockup, the mockup is a *hand-kept copy* that
was drawn before the build ([mockups/README](../../ui/mockups/README.md)); where they disagree, the guidelines are
the tie-breaker ([principles.md](../../ui/principles.md): the rule wins unless the PR says why).

| Shot | Mockup (page#screen-id) | What differs | Change | Reasoning |
|---|---|---|---|---|
| `agents-list-*-desktop` | `agents.html#agents-list` | The app's list column is ~300 px and its rows are cut (`fix-login-d8…`, `Needs input · …`); the mockup's rows show name, status and the one-line detail in full. | **App** | [layout.md](../../ui/layout.md): the list column is resizable and rows are designed to fit its default width. Part of F5/F10. |
| `agents-list-*` | `agents.html#agents-list` | The app has no pane title ("Agents" with the `2 need input` badge); it shows the global top bar "Workspaces · 9 need input" with *Restore stopped agents / New shell… / New agent…*. | **Mockup** | The top bar is what T13 built and it keeps the badge and the three actions reachable ([navigation.md](../../ui/navigation.md)); update the mockup to show the top bar, or a later task adds a `PaneHeader`. |
| `agents-list-*` | `agents.html#agents-list` | Filters sit **between** the "Needs input" group and "All agents" (search, a Status select, "Show hidden", environment chips); the mockup puts the filters on top. | **App** | A filter applies to the whole list, so it goes first ([disclosure.md](../../ui/disclosure.md)); below the first group it reads as part of that group. |
| `agents-list-dark-phone` | `agents.html#agents-list` | The phone list has the top bar plus a second row of three buttons (40 px high); the mockup has one header row with a ⋯ menu. | **App** | [layout.md](../../ui/layout.md) phone: one header row; secondary actions go in `⋯`. |
| `agents-detail-*` | `agents.html#agents-detail` | The Details disclosure shows chips (`sonnet-5-5`, `buff-bear@main`, `api@main`) and a Project line; the header has *Stop*, *Open ▾*, ⋯. The mockup shows *Detach* and *Attach* as visible buttons. | **Mockup** | [navigation.md](../../ui/navigation.md): primary actions stay visible, the rest go in ⋯. The app follows it. |
| `conversation-needs-input-*` | `conversation.html#conversation-needs-input` | The artifacts and wiki strips are 24 px chips (F1); the mockup chips are 28 px on desktop and 44 px tall on a phone. | **App** | [accessibility.md](../../ui/accessibility.md) tap targets (F1). |
| `terminal-tab-*` | `conversation.html#terminal-view` | The app shows "Not attached" with *Attach*; the mockup shows an attached terminal. | **Mockup** | Both are real states; the mock backend has no terminal output. Keep the app; `conversation.html#terminal-detached` already shows this state. |
| `agents-new-drawer-*` | `create.html#create-agent` | The app's drawer has the *May start children on* list with the warning "default_scope lists old-rig…"; the disabled `local · its own environment` is 3.3:1. | **Mockup** (warning) | The mock data triggers a `default_scope` warning the mockup omits: show it in `create.html#create-agent-errors`. The disabled text meets the 3:1 in [contrast.md](../../ui/contrast.md). |
| `reviews-list-*-desktop` | `reviews.html#reviews-list` | List rows lose their titles in the 300 px column (F10); the mockup rows show "#42 Add retry to sync" with chips on a second line. | **App** | [typography-spacing.md](../../ui/typography-spacing.md) lists: a row has two lines, the title never disappears. F10. |
| `reviews-list-*` | `reviews.html#reviews-list` | The app shows one forge banner above the list; the mockup shows four banners at the top of the pane. | **Mockup** | One consolidated warning per cause is what [feedback.md](../../ui/feedback.md) asks. |
| `reviews-pr-*` | `reviews.html#reviews-pr` | The PR header has *Ask Claude*, *Open on GitHub*, *Review* and ⋯ visible, and an *Edit before starting* link. | **Mockup** | Matches the agent header rule in navigation.md (primary actions visible, rest in ⋯); the mockup is out of date. |
| `reviews-report-*` | `report.html#report-findings` | The app has "Should fix 1 / Worth fixing 1" with `Comment / Fix / Skip` toggles and a footer with *Comment…*, *Fix…* disabled and "Decide at least one finding first"; the mockup shows 8 findings in 3 groups and the *Optional* disclosure. | **Mockup** (sample data) | Same component; the sample data differs. Not a missing feature. |
| `reviews-report-dark-phone` | `report.html#report-findings` | 17 elements under 40 px (F1, F2). | **App** | accessibility.md. |
| `loops-list-*` | `loops.html#loops-list` | Group headings `ONLINE · THIS MACHINE 3` with status dots; the offline group text "win-rig is offline (last seen …)…" is a warning banner; rows cut in the narrow column. | **Mockup** | The banner is the visible reason for a disabled group ([feedback.md](../../ui/feedback.md)). Update the mockup row text. |
| `loops-detail-*` | `loops.html#loops-detail` | The detail has History and Memory below; the page grows by 947 px (F5). | **App** | F5. |
| `loops-form-*` | `loops.html#loops-form` | Same fields and footer. | none | |
| `repos-list-*` | `repos.html#repos-list` | The app lists `api` and `buff-bear` flat with "2 repos · 27.6 MB", *Fetch all*, *Add repo…*; the mockup groups repos by forge and shows four toasts. | **Mockup** | The app has no forge grouping; disclosure.md prefers a flat list under ~10 items. Owner to decide whether to build the groups. |
| `repos-detail-*` | `repos.html#repos-detail` | Phone: *New agent here*, *New shell here* are 99 × 40 px per branch row. | **App** | Raise to 44 (table above). |
| `artifacts-list-*` | `artifacts.html#artifacts-list` | Drop box and filter chips as in the mockup; no search field above the chips. | none | |
| `artifacts-markdown-*` | `artifacts.html#artifacts-markdown` | Same content; *Comments (4)* is a 40 px bar on a phone. | none (44 target) | |
| `stats-page-*` | `stats.html#stats-overview` | Same cards and tables; the page scrolls (F5). | **App** (F5) | |
| `settings-appearance-*` | `shell.html#shell-appearance` | Settings › Appearance (Theme: System / Light / Dark; Scheme: Default, High contrast, Graphite). Same controls as the mockup. On a phone the pane starts 254 px down (F14) and the theme toggles are 36 px high (F2). | **App** (F14, F2) | layout.md, accessibility.md. |
| `reviews-report-decided-*` | `report.html#report-findings` | The first finding marked *Comment* (the segment is selected) and the footer says *1 to comment*, *Comment on 1…* enabled. | none | |
| `reviews-post-drawer-*` | `report.html#report-post` | The wide drawer *Post a review on bobcob7/edge#7*: summary, verdict, the draft comment with *Edit*, the `@mentions` note, and the footer *Cancel / Post review*. On a phone the footer wraps the button label (F13) and the footer buttons of the report that open it are under the bottom bar (F12). | **App** (F12, F13) | accessibility.md; feedback.md. |
| `settings-models-*` | `settings-2.html#settings-models` | Phone endpoint rows list *Test connection / Edit… / Remove…* in a row, 40 px high; the mockup stacks them. | **App** | 44 px target on a phone. |
| `settings-environments-*` | `settings-2.html#settings-environments` | *Remove…* and *Cancel…* are 3.55:1 (F6); 10 buttons are 40–43 px high on a phone. | **App** | contrast.md, accessibility.md. |
| `more-sheet-*-phone` | `shell.html#shell-more-sheet` | Same sheet, same items. | none | |
| `shortcuts-panel-*` | `shell.html#shell-shortcuts` | Desktop: the same non-modal drawer. Phone: reached from About, where the button is half hidden (F9). | **App** (F9) | |
| `toast-stack-*` | `shell.html#shell-toasts` | Stack bottom-right on desktop, above the bottom bar on a phone; the kinds match; the mockup also shows an action button on one toast. | none | |
| `confirm-dialog-*` | `dialogs.html#dialogs-confirm` | A note and a danger verb, as in the mockup. | none | |
| `agents-detail-dark-contrast-desktop`, `…-graphite-…` | `shell.html#shell-wide` | High contrast (lowest sampled 10.14) and Graphite (5.16) follow the scheme tokens, as the mockup's shell does. | none | |
| `web-settings-appearance-*` | `shell.html#shell-appearance` | The web build with the web mock looks like the desktop build for these screens, so `web-agents-list` is checked but not saved (identical bytes). | none | |

### The `desktop/docs/*.png` set

All 103 files `desktop/README.md` links were regenerated (dark theme, the same names, sizes: desktop 1440 × 900 or
the size the old file had, phone 390 wide). The 6 that did not exist were created at the names the README uses
(`settings-roles.png`, `settings-role-edit.png`, `settings-about-locations.png`, `settings-reviews-config.png`,
`online-settings-roles-mobile.png`, `online-settings-about-mobile.png`). Each is the nearest state the mock data
reaches; these are **approximations** (the same pixels as another file, or a state the mock cannot make):

| Files | Why they are the same or only close |
|---|---|
| `agents-environments.png`, `progress-list.png`, `tree-list.png`, `scope-tree.png` | The Agents list as it opens. `scope-tree.png` should show `plan-scope` expanded |
| `new-agent.png`, `artifacts-new-agent.png` | The same New agent drawer |
| `scope-new-agent-default.png`, `scope-new-agent-error.png` | The error state (a scope name never enrolled) is the warning already shown in the default state |
| `reviews-ask.png`, `reviews-ask-started.png` | *Ask Claude* in the mock does not start an agent, so both show the same state |
| `reviews-empty.png`, `reviews-filters-merge.png` | "gh signed out, nothing watched" cannot be made with the sample data; both show the list as it opens |
| `reviews-reviewed.png`, `reviews-remote-report.png` | The report of the Reviewed PR #7 |
| `settings-notifications.png`, `settings-notifications-off.png` | The mock does not change the switch |
| `settings.png`, `settings-reviews-config.png` | Settings › Reviews |
| `settings-repos.png`, `settings-repos-ambiguous.png` | The ambiguous-candidates state needs a spec the mock cannot resolve |
| `done.png`, `review-agent.png` | `ask-buff-bear`, the finished agent |
| `artifacts-markdown-threads.png`, `artifacts-markdown-threads-resolved.png`, `artifact-links-artifact-page.png` | The Pitch artifact with its threads |
| `needs-input.png`, `artifact-links-conversation.png` | The `fix-login` conversation |
| `loops-new.png`, `loop-new-environment.png`, `loop-confirm-script.png`, `loops-edit.png` | The loop form. The *Run code on win-rig* confirmation needs a remote loop, and opening one crashes the app (F7) |
| `progress-phone.png`, `rollup-plan-scope-mobile.png` | `plan-scope` on a phone |
| `repos.png`, `repos-reviews.png` | The Repos list with `api` open |

The old unlinked files in `desktop/docs/` (for example `artifacts-feedback-*`, `runner-*`, `online-*`) were not
touched, so they are older than the files above.

## Not run here

- The *Fix…* drawer (not in the task's shot list; it needs a fix plan the mock does not return) and anything that needs the `unlisten`
  plumbing (mock gap, F11). The Post drawer is shot now.
- Real device checks (safe areas, the on-screen keyboard): headless Chromium has neither.
- The Tauri window itself: the shots are the web view with the Tauri mock, not a native window.
- A toast over an open conversation (see check 5).
