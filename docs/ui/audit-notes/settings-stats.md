# Audit C: features/settings + features/stats

Paths relative to desktop/src. Every .tsx/.module.css in both folders was read; settingsSlice.ts, statsSlice.ts, useStatsPolling.ts, environmentsSlice.ts and reviewsSlice.ts (setHosts/setToken) were read for feedback behaviour. No `noticeShown` is dispatched from any settings/stats file or slice (grep). The only toast path is reviewsSlice `failed()` (features/reviews/reviewsSlice.ts:69-71), used by `setHosts` (:133) and `setToken` (:149).

---
## 1. Inventory

### 1.1 Screens / panes / lists
| Name | file:line | kind | trigger | dismiss |
|---|---|---|---|---|
| SettingsList (sidebar nav, 9 groups: Repos, Reviews, Forges, Models, Agent roles, Notifications, Workspaces, Environments, About) | features/settings/SettingsList.tsx:7-40 | hand-rolled `<nav><ul><button>` list | section = settings | n/a; selection via `groupChosen`, `aria-current="true"` |
| SettingsPane (router by `group`) | features/settings/SettingsPane.tsx:444-520 | pane | group selected | n/a |
| ReviewsGroup (default group) | SettingsPane.tsx:82-311 | settings group, Row list | group=reviews (fallthrough :515) | n/a |
| NotificationsGroup | SettingsPane.tsx:313-358 | settings group | group=notifications | n/a |
| WorkspacesGroup (only Open commands) | SettingsPane.tsx:402-441 | settings group | group=workspaces | n/a |
| RepoGroup (Hosts row, Default owners row, Try a spec row) | features/settings/RepoGroup.tsx:256-280 | settings group | group=repos | n/a |
| ForgesGroup (Hosts table, Other hosts table, add form, TokenHelp) | features/settings/ForgesGroup.tsx:375-414 | settings group | group=forges | n/a |
| ModelsGroup (Runner service, Endpoints, Models, Roles sections) | features/settings/ModelsGroup.tsx:953-1036 | settings group | group=models | n/a |
| RolesGroup (Agent roles table) | features/settings/RolesGroup.tsx:74-154 | settings group | group=roles | n/a |
| EnvironmentsGroup (list, CaCard, EnvironmentSettingsCard) | features/settings/EnvironmentsGroup.tsx:95-144 | settings group | group=environments | n/a |
| AboutGroup | features/settings/AboutGroup.tsx:97-158 | settings group | group=about | n/a |
| ReviewerProfiles table | features/settings/ReviewerProfiles.tsx:117-221 | table/card in Reviews | Reviews group | n/a |
| EnvironmentRow list items (local + remote) | EnvironmentsGroup.tsx:63-85, 115-131 | list rows | Environments group | n/a |
| CaCard | features/settings/CaCard.tsx:33-129 | bordered card (`.card` EnvironmentsGroup.module.css:87) | Environments group | n/a |
| EnvironmentSettingsCard | features/settings/EnvironmentSettingsCard.tsx:80-112 | bordered card | Environments group | n/a |
| FactRow / ToolRow / Locations / ServerRows | AboutGroup.tsx:32, 84, 54, 67 | read-only fact rows | About group | n/a |
| StatsList (sidebar nav: Today / Last 7 days / Last 30 days / All) | features/stats/StatsList.tsx:7-28 | hand-rolled `<nav><ul><button>` | section = stats | n/a; `aria-current="page"` |
| StatsPane (header + card grid) | features/stats/StatsPane.tsx:18-45 | pane | stats window chosen | n/a |
| SystemCard (3 Meters + disk path) | features/stats/SystemCard.tsx:10-39 | card | Stats pane | n/a |
| UsageCard (dl) | features/stats/UsageCard.tsx:7-31 | card | Stats pane | n/a |
| ModelsCard ("Usage by model" table, wide) | features/stats/ModelsCard.tsx:8-54 | card + table | Stats pane | n/a |
| TokenKindsCard (stacked bar + list) | features/stats/TokenKindsCard.tsx:16-42 | card | Stats pane | n/a |
| LanguagesCard ("Lines by language", share bars) | features/stats/LanguagesCard.tsx:8-53 | card + table | Stats pane | n/a |
| ProductivityCard (insight bullet list + 8-col grouped table, wide) | features/stats/ProductivityCard.tsx:11-73 | card + table | Stats pane | n/a |
| StatsBar (bottom bar, always visible app-wide) | features/stats/StatsBar.tsx:10-36 | `<footer>` strip | always mounted | n/a |

### 1.2 Dialogs (all MUI `Dialog`, rendered conditionally with `open` constant true)
| Name | file:line | trigger | dismiss |
|---|---|---|---|
| AddEnvironmentDialog (add: name field, then code screen "Enroll {name}") | features/settings/AddEnvironmentDialog.tsx:79-119 (maxWidth sm) | "Add environment" button EnvironmentsGroup.tsx:133 | Cancel (disabled while busy :102), backdrop/Esc (guarded by `close()` :72), "Done" after code (:114). Closing forgets the one-time code. |
| AddEnvironmentDialog in rotate mode (title "Rotate {name}?") | same file, :77, :96 | "Rotate" row button EnvironmentsGroup.tsx:75 | same as above |
| RemoveEnvironmentDialog ("Remove X?" / "Cancel X?") | features/settings/RemoveEnvironmentDialog.tsx:33-52 | row "Remove"/"Cancel" EnvironmentsGroup.tsx:78 | "Keep" button, backdrop/Esc (not guarded while removing, :33,:47) |
| Rotate-the-CA confirm | CaCard.tsx:113-126 | "Rotate CA" button :95 | Cancel :120, backdrop/Esc |
| EndpointDialog ("Add an endpoint"/"Edit {name}") | ModelsGroup.tsx:346-392 | "Add endpoint" :458 / row "Edit" :521 | Cancel :386, backdrop/Esc (not guarded while saving) |
| AddModelDialog ("Add a model") | ModelsGroup.tsx:620-695 | "Add model" :845 / "Add as model" :494 | Cancel :689, backdrop/Esc |
| TokenDialog ("Set token for {host}") | ForgesGroup.tsx:135-158 | "Set token" :199 | Cancel :152, backdrop/Esc |
| ProfileEditor ("New reviewer profile"/"Edit reviewer profile", maxWidth md, not fullScreen on phone) | ProfileEditor.tsx:378-383 | "New profile" ReviewerProfiles.tsx:208 / row "Edit" :183 | Cancel :319, backdrop/Esc (even while saving) |
| RemoveProfileDialog ("Delete X?" / "Reset X to built-in?") | RemoveProfileDialog.tsx:35-58 | row "Delete"/"Reset to built-in" ReviewerProfiles.tsx:192,197 | Cancel :53, backdrop/Esc |
| RoleEditor ("New agent role"/"Edit agent role", fullScreen at max-width 720 via useMediaQuery) | RoleEditor.tsx:276, 310 | "New role" RolesGroup.tsx:144 / row "Edit" :129 | Cancel :253, backdrop/Esc |
| RemoveRoleDialog ("Remove X?" / "Reset X to built-in?") | RolesGroup.tsx:31-71 | row "Remove" :133 | Cancel :64, backdrop/Esc |

No MUI Menu, Popover, Tooltip, Drawer, Accordion, Snackbar in these folders. Only the app-level Snackbar is reachable (via `failed()`, Forges only).

### 1.3 Disclosure / collapsible
- TokenHelp: native `<details><summary>"What access do the credentials need?"` features/settings/ForgesGroup.tsx:70-111 (CSS :133-157). Toggle via click/Enter/Space on summary. Collapsed by default. Not MUI Accordion.
- Phone-collapsed tables (card-style rows): ReviewerProfiles.module.css:80-125, RolesGroup.module.css:101-147, ForgesGroup.module.css:91-131.

### 1.4 Inline banners (MUI `Alert`, default variant)
- info: LegacyProfileOverrides SettingsPane.tsx:75 (action button "Move to ws config", persists until overrides are cleared); ProfileEditor.tsx:259 (built-in note); RoleEditor.tsx:136.
- warning: AboutGroup.tsx:133 (ws/app commit mismatch); EnvironmentsGroup.tsx:108 (listing warnings), :113 (stale status); CaCard.tsx:82 (warnings), :93 (stranded); EnrollmentCode.tsx:54 (code warnings); RepoGroup.tsx:250 (spec resolve error).
- error: SettingsPane.tsx:497; AboutGroup.tsx:116, 145, 146; EnvironmentsGroup.tsx:106; EnvironmentSettingsCard.tsx:101, 104; CaCard.tsx:70, 80; ForgesGroup.tsx:139, 403, 407; ModelsGroup.tsx:259 (SectionError), 271, 350, 534, 624, 1008; ReviewerProfiles.tsx:131; ProfileEditor.tsx:263, 374; RoleEditor.tsx:138, 305; RolesGroup.tsx:51, 93; RemoveEnvironmentDialog.tsx:36; RemoveProfileDialog.tsx:38; AddEnvironmentDialog.tsx:82; StatsPane.tsx:31.
- None of the error Alerts has an action (no Retry) or close button. All dismiss only by the next successful action or navigating away (state is component-local or slice-held).
- Row field error: `<span role="alert" class=error>` Row.tsx:24-28 (shows only `shown[0]`, drops other errors, Row.tsx:26). Pattern error ProfileEditor.tsx:171-175. Hand-rolled `.error` span for token/account error ForgesGroup.tsx:64 and for tool errors AboutGroup.tsx:91.
- Inline helper/caption text: `.help` (SettingsPane.module.css:69), `.caption` (ForgesGroup.module.css:85), `.muted`.

### 1.5 Empty states
- Stats ModelsCard "No requests in this window." ModelsCard.tsx:17; LanguagesCard.tsx:17 / ProductivityCard.tsx:20 "No edits in this window." (plain muted `<p>`).
- Models: "No models yet" + caption (title 13px/600) ModelsGroup.tsx:745-751 (copy depends on endpoints count).
- CaCard: "No CA yet; adding the first environment creates it." CaCard.tsx:86.
- Environments: always shows a "local / this machine" row (EnvironmentsGroup.tsx:116-122); no empty text when `items` is empty.
- Hosts table (ForgesGroup.tsx:318-342), Reviewer profiles table, Roles table, Endpoints table, Default owners list (RepoGroup.tsx:113), Hosts list: no empty state, empty table/list renders (header-only or nothing).
- ProfileEditor preview "Nothing to preview yet." ProfileEditor.tsx:211.
- StatsBar placeholders: "—" (StatsBar.tsx:23, 26) when no data.

### 1.6 Loading states
- MUI `CircularProgress` size 20 with aria-label: SettingsPane.tsx:497 (inside `.loading` grid, SettingsPane.module.css:9), AboutGroup.tsx:117, ReviewerProfiles.tsx:129, ForgesGroup.tsx:401, RolesGroup.tsx:91, RepoGroup.tsx:270, ModelsGroup.tsx:1010, ProfileEditor.tsx:374 (in dialog `.loading` min-height 160px), RoleEditor.tsx:305. Size 18: CaCard.tsx:70.
- Text "Loading…" (Stats only) StatsPane.tsx:32. No spinner/skeleton in Stats; no LinearProgress/Skeleton anywhere.
- Button-busy: "Saving…" label in ProfileEditor.tsx:321, RoleEditor.tsx:255. All other busy states are just `disabled` with unchanged label (AddEnvironment :102-107, RemoveEnvironment :48, CaCard :95-99/:121, EnvironmentSettingsCard :106, ModelsGroup :277/:387/:690, ForgesGroup :153, RemoveProfile :54, RemoveRole :65).
- "Test connection" (ModelsGroup.tsx:518) has no busy/disabled state at all; the result only appears later in an extra row (:530-543). In AddModelDialog the "List the models" button disables while testing (:675).
- Stats background refresh: no indicator; poll every 15 s (useStatsPolling.ts:6).

### 1.7 Error states
- Stats: only when `data === null && error` (StatsPane.tsx:31). When data exists and a later poll fails, the error is stored (statsSlice.ts:83-86) but nothing is shown; the header still says "Updated HH:MM" (StatsPane.tsx:27-29).
- Settings fetch: Alert without retry (SettingsPane.tsx:497).
- Per-field errors from slice maps: `fieldErrors`, `openErrors`, `configErrors`, `notificationsError` rendered via Row `errors` prop.

---
## 2. Action feedback
Legend: AS = autosave on change/blur, no confirmation. Success feedback for settings is limited to the control showing the new value; there is no toast, check mark or "Saved" text anywhere in these two folders.

### Reviews group (SettingsPane.tsx)
| Action | Success | Failure |
|---|---|---|
| Check interval select :150 | none (AS) | Row error `fieldErrors` below control (:145); value not reverted (no revert arg) |
| Review wait timeout select :174 / Reset :184 | none | Row error from `configErrors["review.timeout"]` (:167) |
| Clean-up checkbox :204 | none | Row error :197 |
| Profile Runs/Model selects (ReviewerProfiles.tsx:163, 78) | none; refetch | `profileErrors` Row error (:219), only first shown |
| Profile Reset / Reset to defaults (:187, :211) | none; no confirm | Row error |
| Model id typing: Enter/Esc/blur (ReviewerProfiles.tsx:44-66) | none; blur with empty text silently cancels | error as above |
| Review agent model/permission selects :246, :259 | none | Row error :239 |
| Auto-review checkboxes :277-286 | none | Row error :273 |
| At most (number) :299-303 | saved on blur only; no Enter | Row error; reverts draft :301 |
| "Move to ws config" :75 | Alert disappears when legacy count -> 0, no message | inline `<div>` text in the Alert :77 |
### Notifications / Workspaces
- Checkboxes SettingsPane.tsx:333-351: none / `notificationsError` Row error :329. `needsInput`/`done` disabled when `!settings.enabled` (:341,:349), reason not shown.
- OpenCommandRow :371-399: save on blur only (no Enter); failure puts back saved value (:381-383) and shows Row error; success none.
### Repos
- Default owners add/move/remove :91-101, 118-128: none; error Row (:111). Remove has no confirm.
- "Edit in Forges" :73: navigates (`groupChosen`).
- Resolve :217: result `<dl role="status">` :156 or Alert warning :250 or candidate buttons :236-248. Debounced search 250 ms :181.
### Forges
- Host kind select / move up/down / × (ForgesGroup.tsx:185, 214-224): none; failure = inline Alert (:407) AND app toast (reviewsSlice.ts:71, 133) = double feedback. × removes immediately, no confirm.
- Set token dialog :153: closes on success, inline Alert in dialog (:139) + toast (reviewsSlice.ts:149). Save disabled while `value.trim()===""` (:153), reason not shown (placeholder-less field).
- Remove token :203: immediate, no confirm; failure only a toast (dispatch result ignored here) and no inline.
- Add host :297: disabled while empty; invalid -> helperText (:274, text "Not a host name"/"Already in the list"); Enter also adds (:276).
- "Add {host}" for other hosts :243.
### Models
- Cell edits TextCell/SelectCell (ModelsGroup.tsx:210-255) AS on blur/change: failure -> section `Alert` above table (:259, :743); success none.
- "Test connection" :518: success line "✓ N models · …" `.check` green (:537, CSS :91-96) + served list; failure Alert :534. No loading.
- Remove endpoint/model :524, :825: immediate delete, no confirm, no busy; error via SectionError. Remove default model temporarily unsets default (:727-736).
- Restart (Runner service) :277: disabled while restarting; failure Alert :271; success: status line re-reads. Button `variant="outlined"` but label only "Restart".
- Add model disabled when `endpoints.length === 0` (:845): reason only visible if `models.length===0` (empty-state copy :749); otherwise nothing.
- Dialog Save: validation text in an Alert (:350, :624), no per-field error state (fields not marked `error`).
### Roles (ws machine roles)
- Save in editor: validation after first Save click (`tried`, RoleEditor.tsx:115), field-level error/helper; server failure Alert :138; success closes dialog silently.
- Remove role dialog: failure Alert :51.
### Environments
- Add: validation helper text on name (AddEnvironmentDialog.tsx:92); Add button disabled for invalid/empty (:107), reason visible in helperText only when name non-empty (empty-name -> default helper text, not a reason). Success: code screen. Failure: Alert / field error (:82, :91).
- Rotate: contained primary button "Rotate" (:105-110) although destructive (invalidates cert); no error color.
- Copy buttons (EnrollmentCode.tsx:34, CaCard.tsx:21, AboutGroup.tsx:41): no "Copied" feedback anywhere. EnrollmentCode shows "Select the text to copy it." only on failure (:61); CaCard hides Copy when no clipboard (:20); AboutGroup FactRow never checks/awaits the promise (:41), so on http web (no `navigator.clipboard`) it throws and shows nothing.
- Remove / Cancel environment: dialog; success closes, failure Alert (RemoveEnvironmentDialog.tsx:36); no toast.
- CaCard Rotate CA :95: disabled when old CA exists (`status.old !== null`), no reason text; "Finish rotation" :99 disabled while `onOld > 0 && !force`, reason is the adjacent muted line :106 and "Force" checkbox :107.
- Restart daemon (EnvironmentSettingsCard.tsx:106): disabled while restarting; failure Alert :104; success none. Same `restartDaemon` thunk as Models "Restart" but different label/copy.
- Config key edits (KeyRow :54-64): blur only; Row error.
### About
- "Check again" :139: no busy state, no feedback if unchanged. "Log out" (web) :151: navigates away.
### Stats
- Window select: instant; "Open Stats" (StatsBar.tsx:31) navigates.

Disabled-with-no/obscure-reason list: ReviewerProfiles.tsx:211 (Reset to defaults), :167 (Runs option "When files match" disabled when no patterns, unexplained in menu), :177 (Model select disabled when profile off), CaCard.tsx:95, ModelsGroup.tsx:845, ForgesGroup.tsx:153, SettingsPane.tsx:341/349, apiChoices ModelsGroup.tsx:40-42 (reason in label: "(next)", "(later)"). No `title`/Tooltip is used for reasons.

---
## 3. MUI vs hand-rolled

### MUI imports per file
- SettingsPane.tsx: Alert, Button, Checkbox, CircularProgress, FormControlLabel, MenuItem, TextField (select + text + number)
- AboutGroup.tsx: Alert, Button, CircularProgress
- AddEnvironmentDialog.tsx: Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, TextField
- RemoveEnvironmentDialog.tsx / RemoveProfileDialog.tsx: Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle
- CaCard.tsx: Alert, Button, Checkbox, CircularProgress, Dialog*, FormControlLabel
- EnrollmentCode.tsx: Alert, Button
- EnvironmentsGroup.tsx: Alert, Button
- EnvironmentSettingsCard.tsx: Alert, Button, TextField
- ForgesGroup.tsx: Alert, Button, CircularProgress, Dialog*, IconButton, MenuItem, TextField
- ModelsGroup.tsx: Alert, Button, CircularProgress, Dialog*, MenuItem, TextField
- ProfileEditor.tsx: Alert, Button, Chip (deletable), CircularProgress, Dialog*, MenuItem, Tab, Tabs, TextField
- ReviewerProfiles.tsx: Alert, Button, Chip (badge), CircularProgress, MenuItem, TextField
- RepoGroup.tsx: Alert, Button, CircularProgress, IconButton, TextField
- RoleEditor.tsx: Alert, Button, CircularProgress, Dialog*, MenuItem, TextField, useMediaQuery
- RolesGroup.tsx: Alert, Button, Chip, CircularProgress, Dialog*
- stats/StatsPane.tsx: Alert. stats/StatsBar.tsx: Button. Other stats files: no MUI.
- Not used anywhere here: Tooltip, Menu, Snackbar, LinearProgress, Skeleton, Accordion, Switch, Radio, Autocomplete, Select (direct), ToggleButton, Table components, Card/Paper, Divider, Typography, Stack/Box, icons.

### Hand-rolled
- Nav lists: `<button>` list in SettingsList.tsx:27 and StatsList.tsx:15, with CSS copied nearly identical (SettingsList.module.css vs StatsList.module.css differ only in `aria-current` value ("true" vs "page") and selector).
- All tables are native `<table>` with per-file CSS: Cards.module.css:6-24 (13px, th 500 muted, 6x8 padding), ForgesGroup.module.css:15-35 and ModelsGroup.module.css:54-74 (13px, th 12px/600, 8px padding), ReviewerProfiles.module.css:9-29 and RolesGroup.module.css:31-52 (th 11px/600 uppercase, letter-spacing .06em).
- Card container: `.card` (StatsPane.module.css:39, radius 10, padding 14x16, bg --panel) vs `.card` (EnvironmentsGroup.module.css:87, radius 8, padding 12, no background). Two different cards, same name.
- Meter/progress bars: Meter.tsx (div role="meter", `.track` 6px/radius 3 StatsPane.module.css:33), share bar `.shareTrack` 80x6 (Cards.module.css:81), stacked token bar 10px/radius 5 (Cards.module.css:54). Not MUI LinearProgress.
- Badges: MUI `Chip size="small"` with `!important` overrides for custom/edited (ReviewerProfiles.module.css:53-68, duplicated verbatim in RolesGroup.module.css:59-74); hand-rolled `<span>primary</span>` (ForgesGroup.tsx:178, CSS :50); hand-rolled `<span>primary</span>` in a different style (RepoGroup.tsx:69 uses settingsStyles.help).
- Status dots: text glyphs `● ○ ◌` colored via CSS (EnvironmentsGroup.tsx:34-42) vs CSS circles 9px (ModelsGroup.module.css:34-48). Same concept (online/running), two implementations; neither uses `--status-*` tokens.
- Disclosure: native `<details>` (ForgesGroup.tsx:71).
- Setting row: custom `Row` (Row.tsx) with `role="group"` + a `<span>` label (not `<label>`); `FactRow`/`ToolRow` copy the same markup/classes in AboutGroup.tsx:32-46, 84-94, 120-129.
- Definition lists: `<dl>` facts duplicated: `.facts` in StatsPane.module.css:98-114, RepoGroup.module.css:23-38 (4px 16px gap vs 8px 16px).
- Section heading classes duplicated: `.title` (h1, 20px/650, margin 0 0 12px) in SettingsPane.module.css:19, EnvironmentsGroup.module.css:5, ForgesGroup.module.css:5, ModelsGroup.module.css:5, RolesGroup.module.css:5, and StatsPane.module.css:17 (margin 0). `.group{max-width:820px}` x4 (920 in Models).
- `.mono` defined 6 times with different sizes: SettingsPane.module.css:114 (12px), ModelsGroup.module.css:76 (12px), EnvironmentsGroup.module.css:110 (12px), ProfileEditor.module.css:57 (13px !important), `.help code` 11.5px (SettingsPane.module.css:52, RolesGroup.module.css:17), ForgesGroup `.host` 12px.
- Cross-file CSS reuse: ForgesGroup, ModelsGroup, EnvironmentsGroup/CaCard, RemoveProfile/RemoveEnv/AddEnv/RoleEditor/Token dialogs import `ProfileEditor.module.css` (`dialogStyles.content`); AddEnvironmentDialog etc. depend on an unrelated file. RepoGroup imports SettingsPane.module.css for `.mono/.help/.inline`.
- Global MUI overrides in module CSS: `:global(.MuiButton-root)` at SettingsPane.module.css:147-151, ForgesGroup.module.css:125-129, RolesGroup.module.css:149-153 (the last applies to ALL `.MuiDialogActions-root .MuiButton-root` app-wide once that CSS is loaded).
- `!important` overrides on MUI: ReviewerProfiles.module.css:50,54,56,61,62,66,67; RolesGroup.module.css:60,62,67,68,72,73,83,84,88; ProfileEditor.module.css:5,58,59.

---
## 4. Visual values

### 4.1 Hard-coded colours (vs var)
- `#f85149` (error text): features/settings/SettingsPane.module.css:105; ForgesGroup.module.css:78. (ProfileEditor.module.css:97 and RolesGroup.module.css:88 use `var(--danger)`; same concept, two sources.)
- `#3fb950` (ok/online green): EnvironmentsGroup.module.css:57; ModelsGroup.module.css:43 (dot), :95 (check text).
- `#d29922` (warn/pending amber): EnvironmentsGroup.module.css:65 (pending dot), :77 (`.hint`). Edited badge uses `var(--status-needs-input)` instead (ReviewerProfiles.module.css:66).
- `#233047` (selected row): SettingsList.module.css:32, StatsList.module.css:32 (a `--selected` token exists per index.css).
- No rgb()/hsl()/named colours. No `opacity` for dimming except token bar segments (0.7/0.45/0.25) Cards.module.css:70,74,78.
- `color-mix(in srgb, X 16%, transparent)`: ReviewerProfiles.module.css:62,67; RolesGroup.module.css:68,73 (only usage in slice).
- var() tokens in use: --border, --panel, --panel-raised, --text, --text-muted, --accent, --danger, --status-needs-input, --font-mono; `--font-sans` referenced with fallback (ForgesGroup.module.css:53) but `--font-sans` is not defined in index.css (only --font-mono at index.css:21), so it always falls back to `inherit`.

### 4.2 Font sizes (px)
11 (th uppercase ReviewerProfiles :19, RolesGroup :41; badge :56/:62; verdict chip RolesGroup :84; `.primary` ForgesGroup :55; StatsBar phone :42), 11.5 (code in help, SettingsPane :53, RolesGroup :18), 12 (muted/help/caption/th/error/path/footnote/mono, StatsBar, Cards.table on phone), 13 (default control/row/table/label/help in Environments, Cards.table, facts, meterHead, list), 14 (cardTitle StatsPane :46; `.subtitle` EnvironmentsGroup :12; Models `.heading` :17), 15 (`.subtitle` SettingsPane :27), 20 (all h1 titles). Help text is 12px in SettingsPane but 13px in EnvironmentsGroup (`.help` :25), ForgesGroup `.help` details 13px, RolesGroup `.help` 13px.
### 4.3 Font weights
400 (`.meterHead .muted` StatsPane :55), 500 (Cards th :22), 600 (item buttons, th in Forges/Models/Reviewer, meterHead, facts dd, summary, check heading), 650 (all titles, labels, names, groupRow). Weight 650 is used for h1, Row label, card titles, `.name`, `.caLabel`, `.helpTitle`.
### 4.4 Line heights
Default except: 1.5 (Cards.module.css:51 `.list`; ForgesGroup.module.css:136 `.help`), 1 (StatsBar.module.css:32 `.bar button`).
### 4.5 Padding / margin / gap (px)
- Pane padding 20 28 32 (SettingsPane.module.css:5, StatsPane.module.css:5); phone 16 14 24 (both).
- Row padding 14 0, gap 24 (SettingsPane :33-34), wideRow gap 10, `.text` width 260, `.inline` gap 10, `.control` gap 4.
- Card padding 14 16 (stats) / 12 (env cards), grid gap 16, card margin-bottom 16 (Environments). Card title margin 0 0 12.
- Table cells: 6 8 (Cards), 8 (Forges th, Models), 10 8 (Forges td), 6 10 / 4 10 (Reviewer), 6 10 (Roles). Phone Cards: 6 4.
- Misc gaps: 4, 6, 8, 10, 12, 16, 24. Sidebar list padding 16 0 / 0 8, item padding 8 10.
- StatsBar: gap 12, padding 0 12, min-height 28; phone gap 8, padding 0 10 env(safe-area-inset-bottom), min-height 24.
- Dialog `.content` gap 14, `padding-top: 8px !important` (ProfileEditor.module.css:2-6); TokenDialog `.actions` padding 8 24 16 (ForgesGroup.module.css:82).
- `.hint` margin-left 126 (EnvironmentsGroup.module.css:76) hard-coded to align under name(110 min)+gap(12)+dot(14)-ish; phone 0.
### 4.6 Border radius
3 (track/share bars), 4 (preview ProfileEditor.module.css:89), 5 (stacked bar), 6 (code box EnrollmentCode.module.css:29), 8 (list item buttons; env cards), 10 (stats cards), 50% (dot). MUI theme radius 8 otherwise.
### 4.7 Shadows / z-index / transitions / animations
- box-shadow: none. z-index: none. transition/animation/@keyframes: none in either folder (no hover transition on list items). `prefers-reduced-motion`: not referenced; nothing to respect except MUI's own (CircularProgress, Dialog, Tabs ripple).
### 4.8 Media queries (all `max-width: 720px`)
SettingsPane.module.css:120; SettingsList.module.css:40; RepoGroup.module.css:60; ReviewerProfiles.module.css:80; RolesGroup.module.css:101 and a second identical query :149; ForgesGroup.module.css:91; EnvironmentsGroup.module.css:114; EnrollmentCode.module.css:40; ProfileEditor.module.css:108; StatsPane.module.css:~116; StatsList.module.css:40; StatsBar.module.css:37; Cards.module.css:94. JS: RoleEditor.tsx:276 `useMediaQuery("(max-width: 720px)")`. No other breakpoints, no min-width queries, no container queries.
### 4.9 Fixed sizes
`.text` width 260 (SettingsPane.module.css:58); `.group` max-width 820 (Settings, Forges, Roles, Environments), 920 (Models :2); `.number` width 48; stats cards `minmax(320px,1fr)` (StatsPane.module.css:31); `.shareTrack` 80 (56 phone); meter/track height 6; stacked bar 10; tables min-width 640 (Forges :17, Models :55), 900 (`.modelsTable` :114-116), 480 (`.wideTable` phone, Cards :104-106; desktop 0); `.target.wide` min-width 200 (Models :109); `.modelId` 180 (ReviewerProfiles :48); ProfileEditor `.name` 200, `.runs` 170, `.patternInput` min 220, `.preview` min-height 230/max 400, `.loading` min-height 160; `.name` min-width 110, `.dot` 14, `.facts` min 200, `.caLabel` min 80 (Environments); `.host` min 150 (Forges :38); Dialog maxWidth sm/md.

---
## 5. Buttons & icons
- Button variants: `text` (default) for most row/table actions and Cancel; `outlined` for primary add/restart actions: "Add environment" EnvironmentsGroup.tsx:133, "Rotate CA"/"Finish rotation" CaCard.tsx:95-99, "Restart daemon" EnvironmentSettingsCard.tsx:106, "New profile" ReviewerProfiles.tsx:208, "New role" RolesGroup.tsx:144, "Add endpoint" ModelsGroup.tsx:458, "Add model" :845, "Restart" :277. `contained` only for dialog confirm buttons (Add/Rotate/Done/Save/Delete/Remove/Rotate CA) and none inline. Not used: `variant` on Forges "Add" (text) :297, Resolve :217 (text), Add owner :147 (text), "Move to ws config" (text). So the same "add" intent is outlined in some groups and text in others.
- Sizes: `size="small"` on nearly all; ModelsGroup uses default size (medium) for "Restart" :277, "Add endpoint" :458, "Add model" :845 (with `.target` min-height 40 on all viewports, ModelsGroup.module.css:105-107) while other groups use small.
- Color: `color="error"` for text buttons Remove env (EnvironmentsGroup.tsx:78), Delete profile (ReviewerProfiles.tsx:192), Remove role (RolesGroup.tsx:133) and contained confirm (RemoveEnv :48, RemoveProfile :54, RemoveRole :65). Models "Remove" endpoint/model :524, :825 and Forges × :223, "Remove token" :203, owner × RepoGroup.tsx:127 are NOT error-colored. "Rotate" (invalidates cert) is not error-colored.
- IconButtons (text glyph content, size small): ForgesGroup.tsx:214 `↑`, :219 `↓`, :223 `×`; RepoGroup.tsx:118 `↑`, :123 `↓`, :127 `×`. All have `aria-label` (`Move {host} up`, `Remove {host}` ...), none has a tooltip/title. Glyphs are plain text, not icons; color follows MUI default.
- Other glyphs: `●` `○` `◌` (EnvironmentsGroup.tsx:36-40, 118), `✓` (ModelsGroup.tsx:113 checkSummary), `›` in prose ("Settings › Applications" ForgesGroup.tsx:91; "Forges ›" :140), `·` separators (StatsPane.tsx:28, SystemCard.tsx:13, ModelsGroup.tsx:94, 123, EnvironmentsGroup factsOf :54), `—` dash placeholder (StatsBar.tsx:23, SystemCard.tsx:7), `…` (Loading…, Model id…, Saving…, Other…), `½` (SettingsPane.tsx:49), `*` footnote marker (ModelsCard.tsx:43,51).
- `@mui/icons-material` imports: none. Inline `<svg>`: none.
- Icon-only controls missing label: none (all 6 IconButtons labelled). Tab/Chip delete icon in ProfileEditor.tsx:143 relies on MUI's default Cancel icon; the chip root gets `aria-label={p}` (:149) which names the chip with the pattern but not "remove".
- Tooltip-only info (HTML `title`, hover-only, no touch/keyboard): ConfigSource.tsx:6 (config.toml path), ReviewerProfiles.tsx:154 (profile description; not shown elsewhere in the row), LanguagesCard.tsx:40 (share % shown only as bar width + title), TokenKindsCard.tsx:30 (segment values; bar is aria-hidden but the list below repeats them), SystemCard.tsx:33 (disk path, truncated), StatsBar.tsx:25 ("Estimated at API rates", hidden on phone).

---
## 6. Tap targets & touch
Phone = max-width 720px.
- Global rule in settings: any `.MuiButton-root`/`.MuiIconButton-root` inside `.root` gets min 40x40 (SettingsPane.module.css:147-151). So row buttons, IconButtons, "Copy" are >=40 on phone inside panes. Not covered: Checkbox (MUI small = 38px hit area with 9px padding... FormControlLabel row ~38px, SettingsPane.tsx:201, 277-287, CaCard.tsx:108), Tabs in ProfileEditor (`.tabs .MuiTab-root` min-height 32, ProfileEditor.module.css:68-75, no phone override), Chip delete icon (~18px, ProfileEditor.tsx:143), `<summary>` (ForgesGroup.module.css:139, no min-height; font 13px, about 20px tall), TextField small selects (outlined small ~40px).
- Dialog buttons are outside `.root` (portaled), covered only by RolesGroup.module.css:149-153 `.MuiDialogActions-root .MuiButton-root` min 40, which is a global rule only present when RolesGroup's CSS chunk is loaded; ForgesGroup.module.css:128 `.actions .MuiButton-root` only for TokenDialog; other dialogs rely on MUI default (medium ~36.5px).
- Tables on phone: ReviewerProfiles/Roles/Forges convert to stacked flex rows (min 40 on buttons via rules above; Forges via :125-130 `.group .MuiButton-root/.MuiIconButton-root/.MuiInputBase-root` min-height 40). ModelsGroup does NOT collapse; `.table` min-width 640/900 with horizontal scroll (ModelsGroup.module.css:50-56, 114-116); targets forced 40 via `.target` (:105) on all viewports (also desktop).
- Nav lists: item `min-height: 40` on phone (SettingsList.module.css:40-44, StatsList.module.css:40-44); desktop height ~ 8+8+line ≈ 36px.
- StatsBar: bar `min-height:24` on phone with `.bar button {min-height:40px}` (StatsBar.module.css:53-55) but the only button, "Open Stats", carries `data-wide` and is `display:none` on phone (:49-51). So the 40px rule is dead and there is no way to open Stats from the bar on phone; the bar text items are non-interactive spans.
- Hover-only affordances: `.item:hover` background on nav lists (SettingsList.module.css:27, StatsList.module.css:27, no touch equivalent but harmless); all `title=` tooltips listed in section 5 are hover-only; `cursor:pointer` on summary.
- Row action cluster `.actions` `white-space: nowrap` (ReviewerProfiles.module.css:70-73) -> up to 4 buttons ("Edit", "Reset", "Delete", "Reset to built-in") on a row; on phone `.actions` text-align left, wraps via flex parent; desktop table can overflow (table width 100%, no scroll wrapper in ReviewerProfiles; Roles has `.root overflow-x:auto` :28).
- Number input 48px wide (SettingsPane.module.css:99) on phone still 48 within `.MuiTextField-root{width:100%}`.
- Stats tables scroll horizontally (`.scroll` Cards.module.css:1-4); `wideTable` min-width 480 on phone.

---
## 7. Keyboard & focus
- Key handlers: Enter adds in Forges AddHost (ForgesGroup.tsx:276-281), RepoGroup add owner (:139-144), spec box (:209-214), ReviewerProfiles ModelField Enter commit/Esc cancel (:59-66), ProfileEditor PatternsField Enter/`,` add, Backspace on empty removes last chip (:159-166). No global shortcuts. No Enter-to-save on other text fields (OpenCommandRow, KeyRow, TextCell, Max auto-reviews: blur only). No `<form>` in any dialog, so Enter in dialog text fields does not submit (AddEnvironmentDialog name field :86, TokenDialog :141, ProfileEditor, RoleEditor, EndpointDialog, AddModelDialog).
- autoFocus: AddEnvironmentDialog.tsx:87; TokenDialog ForgesGroup.tsx:142; ProfileEditor.tsx:270 (new only); RoleEditor.tsx:145 (new only); ReviewerProfiles ModelField :54. Not set on EndpointDialog/AddModelDialog name/alias fields, nor on rotate/remove/CA confirm dialogs (focus goes to MUI default: dialog container).
- Focus return after dialogs: relies on MUI Dialog's FocusTrap default (restores previously focused element when the Dialog unmounts); dialogs are conditionally unmounted by the parent, which MUI handles. When the opening control disappears (e.g. "Add as model" row button after the model is added) there is no fallback.
- Escape closes every dialog; AddEnvironmentDialog guards while busy (:72-76); others do not (ProfileEditor/RoleEditor can be closed mid-save).
- Focus-visible styles: only the two nav lists (SettingsList.module.css:35-38, StatsList.module.css:35-38: `2px solid var(--accent)`, offset -2). No `outline:none`/`outline:0` anywhere. Hand-rolled elements without own focus style: `<summary>` (browser default), Meter (not focusable).
- Roving tabindex: none. Nav lists are normal tab stops per button. No `tabIndex` anywhere. Table row actions are all tab stops.
- ARIA: `nav aria-label` (SettingsList :23, StatsList :11); `aria-current` "true" (settings) vs "page" (stats), inconsistent; `Row` `role="group" aria-label={label}` (Row.tsx:17); `role="alert"` on Row error (Row.tsx:25) and pattern error (ProfileEditor.tsx:172) in addition to MUI Alert's own role; `role="status"` on resolution `dl` (RepoGroup.tsx:156); `role="meter"` + `aria-valuetext` (Meter.tsx:15-21; no `aria-live`); `section aria-label`/`aria-labelledby` + `useId` on stats cards; `aria-label` on tables, lists, groups; `aria-hidden` on glyph dots and stacked bar; `aria-label` on every spinner. No `aria-live` regions; async test results (Test connection) and "Updated HH:MM" are not announced (only via inserted Alert role). `aria-describedby` only via MUI helperText. Footer `aria-label="Stats"` (StatsBar.tsx:21).
- Label mismatches (accessible name differs from visible label): "Check for pull requests" vs aria-label "Check interval" (SettingsPane.tsx:145/151); "Wait for a review" vs "Review wait timeout" (:161/175); "Auto-review only"/"At most" vs "Auto-reviews at once" (:292/304); visible-label span in `Row` is not a `<label>`, so clicking it does not focus the control.
- Selects: MUI TextField select with `htmlInput aria-label`, so name applies to hidden native input; the visible combobox element is not labelled by that (potential screen reader gap); ModelsGroup dialogs use `label` props (properly labelled) while the in-table cells use aria-label only.
- Headings: one `h1` per group (settings) or per pane (stats); `h2` subtitles in Settings; card h2 in stats; `details` content has `h2` (ForgesGroup.tsx:73, 89) inside a `details`.

---
## 8. Terminology
- Same concept, different words:
  - Delete vs Remove vs Reset vs Cancel: profile "Delete" (RemoveProfileDialog.tsx:36, 55; ReviewerProfiles.tsx:192); role "Remove" (RolesGroup.tsx:49, 66, 133); environment "Remove"/"Cancel"/"Cancel enrollment" (RemoveEnvironmentDialog.tsx:34, 49; EnvironmentsGroup.tsx:79); endpoint/model/token/host/owner "Remove" or `×` (ModelsGroup.tsx:524, 825; ForgesGroup.tsx:204, 223; RepoGroup.tsx:127). Dialog body text says "Deletes your edited copy" (RemoveProfileDialog.tsx:41; RolesGroup.tsx:54) under a "Reset to built-in" button, and "Deletes the X role" (RolesGroup.tsx:58) under a "Remove" button.
  - Dismiss label: "Cancel" in all dialogs except RemoveEnvironmentDialog "Keep" (:47).
  - Add vs New: buttons "Add environment" (EnvironmentsGroup.tsx:134), "Add endpoint" (ModelsGroup.tsx:459), "Add model" (:846), "Add" (ForgesGroup.tsx:298, RepoGroup.tsx:148) vs "New profile" (ReviewerProfiles.tsx:209), "New role" (RolesGroup.tsx:145). Dialog titles: "Add environment" (no article, AddEnvironmentDialog.tsx:77), "Add an endpoint" (ModelsGroup.tsx:348), "Add a model" (:622), "New reviewer profile" / "New agent role".
  - Dialog titles: "Edit {endpointName}" (ModelsGroup.tsx:348, name only) vs "Edit reviewer profile"/"Edit agent role" (type only, name not shown); "Rotate {name}?" (question) vs "Add environment" (statement) vs "Set token for {host}".
  - Daemon / service: "Restart daemon" + "the ws daemon" (EnvironmentSettingsCard.tsx:103, 107) vs "Runner service" + "Restart" (ModelsGroup.tsx:270, 278); both call `restartDaemon` (settingsSlice.ts:332). Status words: "running · started by … · pid" / "not running" (ModelsGroup.tsx:81-95) vs "online"/"offline since … (last seen)"/"waiting for enrollment" (EnvironmentsGroup.tsx:21-32).
  - Environment / machine / host: "Environments" group; "Other machines" (EnvironmentsGroup.tsx:105), "a machine" (EnrollmentCode.tsx:8, 59), "this machine" (:121), "Public name: The host name machines reach this one by" (EnvironmentSettingsCard.tsx:19), "Profiles on this machine" (SettingsPane.tsx:211), "host load" (StatsBar.tsx doc :9), "this host" (SystemCard.tsx:9), and "host" = git forge host in Repos/Forges ("Hosts" RepoGroup.tsx:56, ForgesGroup.tsx:321). "local" is the name of this environment (EnvironmentsGroup.tsx:120).
  - Roles: "Agent roles" group (SettingsList.tsx:12, RolesGroup.tsx:85) = ws machine roles; "Roles" section inside Models (ModelsGroup.tsx:891) = runner.roles (implementer/reviewer/verifier) with "Runner"/"Model"/"MCP servers"/"Budget (steps)". Two unrelated "roles" tables. Also "Verdicts" (RolesGroup.tsx:103) vs "Pass verdicts" fields (RoleEditor.tsx:204).
  - Workspaces: settings group "Workspaces" holds only File manager/Editor commands (SettingsPane.tsx:413; SettingsList.tsx:14); "workspace" = a ws workspace in StatsBar ("{n} / {m} workspaces", StatsBar.tsx:22) and environments ("1 workspace", EnvironmentsGroup.tsx:52); "Workspaces app" = the desktop app itself (AboutGroup.tsx:122); "the app" elsewhere.
  - Runs vs when: column/label "Runs" with values "Always / When files match / Off" (ProfileEditor.tsx:22) and the key `when`; help says "runs on every review; runs when the diff touches its files" (SettingsPane.tsx:215).
  - Run vs tick: "tick" not user-facing here (code only, useStatsPolling.ts:21); UI says "Updated HH:MM" (StatsPane.tsx:28), "refresh" appears only in comments.
  - Review terms: "Reviews", "Review agent" (SettingsPane.tsx:232), "review agents" (:306), "reviewer profiles" / "Profile" / "subagent" (:214), "Reviewers" ("every reviewer has reported" :207).
  - Memory: "Memory" (SystemCard.tsx:27) vs "RAM" (StatsBar.tsx:29); "Est. cost" (ModelsCard.tsx:29) vs "Estimated cost" (UsageCard.tsx:26) vs bare cost in bar; "Agent time" in 3 stats tables; "Sessions"/"Requests"/"transcripts" (StatsPane.tsx:28).
  - Test vs Check: "Test connection" (ModelsGroup.tsx:519) vs "Check again" (AboutGroup.tsx:140) vs "Check for pull requests" (SettingsPane.tsx:145) vs "List the models this endpoint serves" (:676).
  - Config terms: "ws config", "config.toml", "ws config file" (AboutGroup.tsx:57), "Move to ws config" (SettingsPane.tsx:75), "from config.toml" (ConfigSource.tsx:6), "App settings file".
  - Developer jargon in user copy: "ws review wait", "--timeout" (SettingsPane.tsx:164), "ws machine spawn --role", "machine/roles/" (RolesGroup.tsx:87), "Go template placeholders, such as {{.Vars.TASK}}" (RoleEditor.tsx:246), "mTLS" (EnvironmentSettingsCard.tsx:20), "Probe" (ModelsGroup.tsx:366), "make build / make desktop" (AboutGroup.tsx:134-135), "profile(s)" literal (SettingsPane.tsx:76).
- Casing:
  - Buttons are sentence case almost everywhere ("Add environment", "Reset to built-in", "Test connection", "Finish rotation", "Check again", "Log out"). Exceptions: "Open Stats" (StatsBar.tsx:32, Title Case); "Rotate CA", "New profile". List/group names sentence case ("Agent roles"). Stats window labels: "Today", "Last 7 days", "Last 30 days", "All".
  - Table headers: Title/sentence case text, but uppercased via CSS in Profiles/Roles tables; "Min/100 lines" etc. in Stats.
  - StatsBar mixed case: "{n} / {m} workspaces", "tokens", "cache N%", "CPU", "RAM", "disk" (lowercase) StatsBar.tsx:22-30.
  - Dropdown values: "default" lowercase (permission mode, SettingsPane.tsx:264) vs "Default" for model (:251, ReviewerProfiles.tsx:90, RolesGroup.tsx:117); probe/reasoning values lowercase raw ids "auto", "ollama", "none", "low" (ModelsGroup.tsx:46-56) with "Server default" first.
- Verb style: imperative for actions ("Move to ws config", "Set token", "Remove token", "Rotate", "Finish rotation", "Restart"), noun for dismiss ("Keep"), "Done" for acknowledge. Help text uses fragments with trailing periods inconsistently (EnvironmentsGroup.tsx:105 sentences; row labels as fragments).
- Confirmation wording: question-mark titles ("Remove X?", "Delete X?", "Reset X to built-in?", "Cancel X?", "Rotate the CA?", "Rotate X?") with confirm buttons "Remove", "Delete", "Reset to built-in", "Cancel enrollment", "Rotate CA", "Rotate". Cancel-enrollment confirm uses title "Cancel X?" + dismiss "Keep" + confirm "Cancel enrollment" (cancel appears as both dismiss verb and confirm verb in other dialogs). No confirm at all for endpoint/model/host/owner/token removal and for Reset/Reset to defaults.

---
## 9. Web vs desktop
- `isWeb()` (platform.ts import) gates:
  - SettingsPane.tsx:325-327 help text for Notifications (web: "These switches apply to every browser."; desktop: "Children and hidden workspaces never notify.").
  - SettingsPane.tsx:355 `<BrowserPushRow />` (web/BrowserPushRow, not in slice).
  - SettingsPane.tsx:414 note "The web app has no Open buttons. These commands are kept on the server for parity with the desktop app." while the File manager/Editor rows are still editable on web.
  - AboutGroup.tsx:149-155 "Log out" button (web only), calling `logout()` from web/session.
  - AboutGroup.tsx:148 `environment.online` renders the Server section (WS_ONLINE_* values, web-server only; data-driven not platform-gated).
- No `isTauri()`/transport checks in these folders. Stats files have no platform gating.
- Desktop-specific copy not gated: EnvironmentSettingsCard.tsx:103 "the desktop restarts it"; AboutGroup.tsx "Workspaces app", "App settings file ... Kept in memory only", "PATH the app runs ws and claude with" (:61), envHelp "restart the app to change it" (:22), mismatch alert "make desktop for the app" (:135); EnvironmentsGroup/CaCard are shown on web too.
- Clipboard: `navigator.clipboard` unavailable on non-secure web origins; handled in EnrollmentCode/CaCard, not AboutGroup FactRow.
- StatsBar mounted for both; hides items on phone via `data-wide` regardless of platform (phone mostly web).

---
## 10. Inconsistencies / UX problems (most notable first)
1. No success feedback for any auto-saved setting anywhere (SettingsPane.tsx:150, 174, 204, 246, 277-299, 333-351; ModelsGroup.tsx:212-255; EnvironmentSettingsCard.tsx:54-64): header comment says "Changes save as they're made" (SettingsPane.tsx:443) but nothing confirms, errors appear only after failure, and failed select saves are not reverted (Check interval :150 passes no revert) so the control shows an unsaved value next to an error.
2. Text fields autosave on blur only, no Enter and no dirty indicator (OpenCommandRow SettingsPane.tsx:395, KeyRow EnvironmentSettingsCard.tsx:73, TextCell ModelsGroup.tsx:223, At most :299); selects save instantly. Mixed commit models in one screen; closing the pane/clicking another group while focused still blurs, but a typed value in a rejected save is silently replaced (SettingsPane.tsx:381-383).
3. Destructive actions with no confirmation next to ones with confirmation: endpoint Remove (ModelsGroup.tsx:524), model Remove (:825), Forges × (ForgesGroup.tsx:223), Remove token (:203), owner × (RepoGroup.tsx:127), profile Reset/Reset to defaults (ReviewerProfiles.tsx:187, 211) vs confirm dialogs for environment/profile/role removal. Remove token and endpoint removal also delete secrets.
4. Destructive/irreversible primary styling inconsistent: "Rotate" (invalidates certificate) and "Rotate CA" are contained-primary/outlined, not `color="error"` (AddEnvironmentDialog.tsx:105-110, CaCard.tsx:121); endpoint/model Remove text buttons are plain (ModelsGroup.tsx:524, 825) but Remove env/role/profile are red (EnvironmentsGroup.tsx:78; RolesGroup.tsx:133; ReviewerProfiles.tsx:192).
5. One-time enrollment code is lost on backdrop click or Esc once shown (AddEnvironmentDialog.tsx:79-83, `onClose={close}` only guards `busy`); no warning, and the code cannot be re-shown (comment :51). Rotating is the recovery.
6. Forges failures show twice: toast (reviewsSlice.ts:71 via setHosts :133/setToken :149) plus inline Alert (ForgesGroup.tsx:407, :139); "Remove token" failure (ForgesGroup.tsx:203) has only the toast and is the only action here with a toast-only error.
7. Hard-coded status colours instead of tokens: `#f85149` (SettingsPane.module.css:105, ForgesGroup.module.css:78) vs `var(--danger)` (ProfileEditor.module.css:97, RolesGroup.module.css:88); `#3fb950` and `#d29922` (EnvironmentsGroup.module.css:57,65,77; ModelsGroup.module.css:43,95) despite `--status-*` tokens existing (RolesGroup/Reviewer use `--status-needs-input` for the same amber); `#233047` selected bg twice instead of `--selected` (SettingsList.module.css:32, StatsList.module.css:32).
8. Three different table header treatments (uppercase 11px tracked: ReviewerProfiles.module.css:15-24, RolesGroup.module.css:37-46; 12px/600 muted: Forges/Models; 13px/500 muted: Cards.module.css:20-24) and different cell paddings (4x10, 6x10, 8, 10x8, 6x8) for equivalent data tables.
9. Duplicate CSS blocks: group `.title`/`.group`/`.help` in 6 files; `.badge/.custom/.edited` copied between ReviewerProfiles and RolesGroup; nav list CSS copied between SettingsList and StatsList; `.mono` x6 at 11.5/12/13px; two different `.card` classes (stats 10px radius with --panel background, env cards 8px/no background); two `.facts` grids.
10. `aria-current` inconsistent ("true" SettingsList.tsx:30 vs "page" StatsList.tsx:18) on identical hand-rolled nav lists.
11. StatsBar "Open Stats" is hidden on phone (`data-wide` + display:none, StatsBar.module.css:49-51), and the intended 40px rule (:53-55) targets that hidden button: dead code; on phone the bar shows only workspaces/tokens/cache with 11px text, bar height 24px, no interaction.
12. Stats refresh errors are swallowed once data exists (StatsPane.tsx:31 requires `data === null`); header keeps "Updated HH:MM" while stale. No Retry, no loading indicator during polling; initial load is plain text "Loading…" (StatsPane.tsx:32) while Settings uses CircularProgress.
13. Information only in `title` tooltips: Languages share % (LanguagesCard.tsx:40; no number in the table), token segments (TokenKindsCard.tsx:30), disk path (SystemCard.tsx:33), config path (ConfigSource.tsx:6), profile description (ReviewerProfiles.tsx:154, not available on touch/keyboard), bar cost note (StatsBar.tsx:25).
14. Disabled controls without visible reason: Reset to defaults (ReviewerProfiles.tsx:211), Rotate CA when rotation pending (CaCard.tsx:95), Add model with no endpoints when models exist (ModelsGroup.tsx:845), Runs "When files match" with no patterns (ReviewerProfiles.tsx:167), profile Model select when Runs=Off (:177), Notification sub-checkboxes (SettingsPane.tsx:341, 349), Token Save when empty (ForgesGroup.tsx:153).
15. Models tables break mobile pattern: ModelsGroup keeps full-width tables with min-width 640/900 and horizontal scroll (ModelsGroup.module.css:54-56, 114-116) while Forges/Reviewer/Roles collapse to stacked rows; Models buttons force 40px on desktop too (`.target` :105, makes buttons medium/larger than other groups' small buttons).
16. Two "Roles" and two restart buttons: "Agent roles" group vs "Roles" subsection of Models (ModelsGroup.tsx:891) with unrelated meaning; "Restart" (ModelsGroup.tsx:278) and "Restart daemon" (EnvironmentSettingsCard.tsx:107) fire the same `restartDaemon`, different copy and different surrounding explanation ("Runner service" vs "ws daemon"), neither reports success.
17. Dialog action/validation inconsistencies: ProfileEditor/RoleEditor validate per field after first click (`tried`), EndpointDialog/AddModelDialog show a single Alert string and never flag fields (ModelsGroup.tsx:323-330, 584-606; their TextFields have no `error`); AddEnvironment validates live. "Saving…" label only in two dialogs. No dialog supports Enter to submit (no `<form>`). ProfileEditor/RoleEditor can be closed mid-save by Esc/backdrop (ProfileEditor.tsx:379, RoleEditor.tsx:310) unlike AddEnvironment.
18. Dialog widths/phone behaviour: only RoleEditor goes fullScreen on phone (RoleEditor.tsx:276, 310); ProfileEditor (maxWidth md with a 10-18 row markdown textarea, ProfileEditor.tsx:379) does not; ProfileEditor Tabs are 32px tall on phone (ProfileEditor.module.css:68-75); chip delete targets ~18px.
19. Phone 40px rule patched piecemeal: `.root .MuiButton-root` global (SettingsPane.module.css:147), Forges (:125-130), Roles global dialog-actions override (RolesGroup.module.css:149-153, leaks app-wide), EnrollmentCode `.copy` (:40-45), Models `.target`. Dialog buttons in Add/Remove/CA/Profile dialogs (portaled outside `.root`) rely on the leak from RolesGroup or default size.
20. Copy buttons give no "Copied" feedback and FactRow Copy can throw/no-op without notice (AboutGroup.tsx:41 un-awaited, no `canCopy` check unlike EnrollmentCode.tsx:10/CaCard.tsx:9). Copy button visible on every fact row (5 rows).
21. Row component accessibility: visible label is a `<span>` not a `<label>`; control `aria-label` strings differ from visible text (SettingsPane.tsx:145/151, :161/175, :292/304); Row shows only the first error (Row.tsx:26) so a profile with several config errors hides the rest.
22. Status indication uses color + different glyph shapes but two systems: `● ○ ◌` text (EnvironmentsGroup.tsx:34-42) vs 9px CSS dot (ModelsGroup.module.css:34-48); meters never change colour at high usage (StatsPane.module.css:43-46) and have no threshold state.
23. Empty/loading states are not consistent: lists with no items render bare headers (Hosts, Endpoints, Roles, Profiles) or nothing (owners); error Alerts lack Retry; "local" row always present while remote list empty gives no prompt beyond the "Add environment" button; CaCard shows 18px spinner vs 20px elsewhere.
24. Button hierarchy: outlined small for most "add/new" actions, text for others (Forges "Add" :297, owners "Add" :147, "Resolve" :217, "Move to ws config" :75); contained only in dialogs; no inline primary action style.
25. Casing/format: "Open Stats" Title Case vs sentence-case elsewhere; StatsBar "CPU/RAM/disk/cache" mixed; "default" vs "Default"; "profile(s)" (SettingsPane.tsx:76); "{n} environments still on the old CA" (CaCard.tsx:90, :106) ignores singular and repeats the same fact twice when both `old` and `onOld > 0`.
26. Time/date formats: 24-hour `HH:MM` built manually (EnvironmentsGroup.tsx:13-18) vs `toLocaleTimeString` h23 (StatsPane.tsx:14-15); dates as ISO `YYYY-MM-DD` slice (CaCard.tsx:11).
27. `--font-sans` referenced (ForgesGroup.module.css:53) but undefined (index.css defines only `--font-mono`); falls back to `inherit`.
28. No `prefers-reduced-motion` handling and no transitions: nav hover/selection snaps; stats poll updates bars without animation. Acceptable but there is no motion language in these views.
29. Terminology in help text is developer-facing (CLI commands, flags, `make` targets, Go templates) shown to end users on both web and desktop (SettingsPane.tsx:164, 216, 235; RolesGroup.tsx:87; RoleEditor.tsx:246; AboutGroup.tsx:134).
30. Settings fetch dispatched on every SettingsPane mount regardless of group (SettingsPane.tsx:449-451) and group views each fetch their own data; there is no shared "loaded"/stale indicator, and `.loading` centered spinner (SettingsPane.module.css:9-13) differs from inline spinners used inside groups.
