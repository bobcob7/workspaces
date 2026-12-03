# UI audit (2026-12-02)

What the shared React frontend in `desktop/` looks and behaves like today,
read from the code at `705dc9a`. It is the input for the mockups (PR 2) and
the implementation (PR 3) of the [design system](README.md). Facts only:
each finding has an id (A1, A2, …) and file:line references. Paths are
relative to `desktop/src/`.

The pages that resolve each finding say so ("fixes A12"). The
[top 15](#top-15-inconsistencies) list is at the end.

## Contents

1. [Inventory](#1-inventory): screens, dialogs, menus, popovers, toasts, banners, empty, loading and error states
2. [Shell and layout](#2-shell-and-layout) (A1–A9)
3. [Navigation, keyboard and focus](#3-navigation-keyboard-and-focus) (A10–A20)
4. [Dialogs and disclosure](#4-dialogs-and-disclosure) (A21–A31)
5. [Feedback](#5-feedback) (A32–A49)
6. [Colour and tokens](#6-colour-and-tokens) (A50–A58)
7. [Typography, spacing, radius](#7-typography-spacing-radius) (A59–A64)
8. [Duplicated components](#8-duplicated-components) (A65–A74)
9. [Buttons and icons](#9-buttons-and-icons) (A75–A81)
10. [Touch and phone](#10-touch-and-phone) (A82–A90)
11. [Accessibility](#11-accessibility) (A91–A98)
12. [Terminology](#12-terminology) (A99–A107)
13. [Web and desktop](#13-web-and-desktop) (A108–A113)
14. [Motion](#14-motion) (A114–A116)
15. [Top 15 inconsistencies](#top-15-inconsistencies)

## 1. Inventory

### 1.1 App shell

| Element | File | What it is |
|---|---|---|
| Top bar | App.tsx:220-226, App.module.css:8-16 | `SidebarToggle`, brand "Workspaces", "N waiting for you" badge, section actions. 48 px. Hidden on phone in detail view (App.module.css:164) |
| Warnings banner | App.tsx:141-169 | MUI `Alert severity=warning`, radius 0, warnings joined by " · ", not dismissible |
| Rail | features/rail/Rail.tsx:118-163, Rail.module.css | 8 hand-rolled buttons with inline SVG icons, labels and badges. 72 px column; bottom bar ≤720 px with labels hidden |
| Sidebar (list column) | App.tsx:230, App.module.css:46-65 | 300 px (220 px for Stats and Settings), `data-collapsed` hides it (≥721 px only) |
| Main (detail pane) | App.tsx:233-241 | Phone: `backBar` with `Back` and "N waiting" (App.tsx:234-239) |
| StatsBar | features/stats/StatsBar.tsx:10-36 | Footer strip, always mounted, 24 px tall on phone, "Open Stats" hidden on phone |
| Global Snackbar | App.tsx:251-265 | One MUI `Snackbar` + filled `Alert`, bottom-left, 4000 ms (8000 ms errors), one slot |
| Web root | web/WebRoot.tsx:39-45 | Auth gate: spinner, `LoginPage`, then `App` |
| Login page | web/LoginPage.tsx:13 | Centred 360 px card: icon, "Workspaces", Username, Password, `Log in` |

### 1.2 Sections (list column + detail pane)

| Section | List | Detail pane | Top-bar actions |
|---|---|---|---|
| Agents | features/agents/Sidebar.tsx:148 (Needs input group, FilterBar, EnvFilter, tree of EntryRow) | features/agents/EntryPane.tsx:156 (header, collapsible details, ChildrenCard, RunCard, RootProgress, ProjectTag, then Conversation / Terminal / Shell view + ReplyBox). OrphanShell App.tsx:65-94 | AgentsActions.tsx: `Restore stopped`, `New shell` (outlined), `New agent` (contained), refresh spinner |
| Repos | features/repos/ReposList.tsx:11 (SearchBox, host/owner groups) | features/repos/ReposPane.tsx:22 (header, tabs Branches / Tags / Workspaces, RefsTable, RepoReviewsCard) | ReposActions.tsx:9: summary, `Fetch all`, `Add repo` |
| Reviews | features/reviews/ReviewsList.tsx:32 (search, 3 selects, groups To review / Reviewing / Reviewed / Dismissed) | features/reviews/ReviewsPane.tsx:320 (PR header, tabs Findings / Description / Review agent, ReportView, ReviewCard) | ReviewsActions.tsx:12: status text, spinner, `Check now`, `Watched repos` |
| Loops | features/loops/LoopsList.tsx:15 (EnvFilter, LoopGroup per environment) | features/loops/LoopsPane.tsx:263 (LoopDetail with 8 cards, LoopForm, MemoryCard, HistoryCard) | LoopsActions.tsx: `New loop` |
| Artifacts | features/artifacts/ArtifactsList.tsx:62 (kind chips, search, drop zone) | features/artifacts/ArtifactsPane.tsx:267 (header, revision select, viewer, thread margin, ConversationsSection) | ArtifactsActions.tsx: `Upload` |
| Wiki | features/wiki/WikiList.tsx:24 (WorkspacePicker, scope chips, WikiTree) | features/wiki/WikiPane.tsx:39 (page view, editor, search, graph, check; phone ModeSwitcher) | WikiActions.tsx:15: `New page`, `Search`, `Graph`, `Check`, `Sync` |
| Stats | features/stats/StatsList.tsx:7 (Today / 7 / 30 days / All) | features/stats/StatsPane.tsx:18 (System, Usage, Models, Token kinds, Languages, Productivity cards) | none |
| Settings | features/settings/SettingsList.tsx:7 (9 groups) | features/settings/SettingsPane.tsx:444 (Reviews, Repos, Forges, Models, Agent roles, Notifications, Workspaces, Environments, About) | none |

Embedded strips and cards: ConversationArtifacts (features/conversation/ConversationArtifacts.tsx:55),
ConversationWiki (features/wiki/ConversationWiki.tsx:22), ChildrenCard
(features/agents/ChildrenCard.tsx:52), RunCard (RunCard.tsx:12), RootProgress
(RootProgress.tsx:10), AttachmentBar (features/artifacts/AttachButton.tsx:73),
TerminalTools toolbar (features/terminals/TerminalTools.tsx:155).

### 1.3 Dialogs

Every dialog is an MUI `Dialog` unless marked. "Phone" = `fullScreen` ≤720 px.

| Id | Dialog | File | Kind today | Phone |
|---|---|---|---|---|
| A21a | New agent | features/create/NewAgentDialog.tsx:95 | form, sm; stays open on error | no |
| A21b | New shell workspace | features/create/NewShellDialog.tsx:45 | form, sm; closes before result | no |
| A21c | Rename workspace | features/agents/EntryPane.tsx:131 | form, xs; closes before result | no |
| A21d | Remove agent (+children) | features/agents/RemoveDialog.tsx:56 | destructive confirm | no |
| A21e | Paste into the terminal | features/terminals/TerminalTools.tsx:28 | fallback input | yes |
| A21f | Terminal text | features/terminals/TerminalTools.tsx:83 | read-only text, md | yes |
| A21g | Add a repo to the cache | features/repos/AddRepoDialog.tsx:136 | form | no |
| A21h | Remove repo from the cache | features/repos/RemoveRepoDialog.tsx:31 | destructive confirm | no |
| A21i | Review owner/repo#n (start) | features/reviews/StartReviewDialog.tsx:157 | form; Esc not blocked while starting | no |
| A21j | Post a review | features/reviews/CommentDialog.tsx:190 | form, md | no |
| A21k | Fix N findings | features/reviews/FixDialog.tsx:130 | form, md | no |
| A21l | Watched repos | features/reviews/WatchedReposDialog.tsx:76 | settings table, sm | no |
| A21m | Remove review agent | features/reviews/ReviewCard.tsx:108 | destructive confirm | no |
| A21n | Add / rotate environment | features/settings/AddEnvironmentDialog.tsx:79 | form, then one-time code | no |
| A21o | Remove / cancel environment | features/settings/RemoveEnvironmentDialog.tsx:33 | destructive confirm ("Keep") | no |
| A21p | Rotate the CA | features/settings/CaCard.tsx:113 | destructive confirm | no |
| A21q | Add / edit endpoint | features/settings/ModelsGroup.tsx:346 | form | no |
| A21r | Add a model | features/settings/ModelsGroup.tsx:620 | form | no |
| A21s | Set token | features/settings/ForgesGroup.tsx:135 | form | no |
| A21t | Reviewer profile editor | features/settings/ProfileEditor.tsx:378 | large form with tabs, md | no |
| A21u | Delete / reset profile | features/settings/RemoveProfileDialog.tsx:35 | destructive confirm | no |
| A21v | Agent role editor | features/settings/RoleEditor.tsx:276 | large form | yes |
| A21w | Remove / reset role | features/settings/RolesGroup.tsx:31 | destructive confirm | no |
| A21x | Delete artifact | features/artifacts/ArtifactsPane.tsx:248 | destructive confirm | no |
| A21y | New comment (custom `role=dialog`) | features/artifacts/CommentPopover.tsx:158 | hand-rolled popover, z-index 1000, no focus trap | docks bottom |
| A21z | Delete wiki page | features/wiki/DeletePageDialog.tsx:32 | destructive confirm | no |
| A22a | Move wiki page | features/wiki/MovePageDialog.tsx:39 | form | no |
| A22b | Wiki edit conflict | features/wiki/WikiEditor.tsx:85 | blocking choice, no `onClose` | no |
| A22c | Wiki project | features/wiki/ProjectTag.tsx:60 | form, xs | no |
| A22d | Discard unsaved changes (native `window.confirm`) | features/wiki/WikiEditor.tsx:171 | native confirm | native |
| A22e | Delete loop | features/loops/LoopsPane.tsx:240 | destructive confirm; closes before result | no |
| A22f | Run code on {env}? | features/loops/ConfirmRemoteCodeDialog.tsx:26 | security confirm | no |
| A22g | Run details | features/loops/RunDialog.tsx:59 | read-only, md | no |
| A22h | Add / edit memory | features/loops/MemoryDialog.tsx:64 | form | no |
| A22i | Clear history | features/loops/HistoryCard.tsx:141 | destructive confirm | no |
| A22j | Clear memory | features/loops/MemoryCard.tsx:111 | destructive confirm | no |

### 1.4 Menus, popovers, selects and tooltips

| Element | File | Notes |
|---|---|---|
| `Open...` menu | features/agents/EntryPane.tsx:421-432 | Open in Editor, Open folder (desktop only), Open terminal (local only); ASCII "..." |
| Phone "More actions" menu (⋯) | features/agents/EntryPane.tsx:367-417 | The only overflow menu; desktop shows up to 9 inline buttons instead |
| Older reviews menu | features/reviews/ReviewsPane.tsx:260 | `{sha} · {age} · {workspace}` items |
| More filters menu (⋯) | features/reviews/ReportView.tsx:128 | one item: Show superseded |
| Act again menu | features/reviews/FindingRow.tsx:93 | one item |
| Search syntax popover | features/wiki/WikiSearch.tsx:146 | MUI `Popover` with a 14-row table, max-width 520 px |
| Native `<select>` | FilterBar.tsx:49, ArtifactsPane.tsx:201, WorkspacePicker.tsx:26, WikiGraph.tsx:62 | next to MUI `TextField select` elsewhere |
| Tooltips | everywhere | **No MUI `Tooltip` in the app.** All hover text is native `title=` |

### 1.5 Toasts, banners and inline alerts

| Kind | Where |
|---|---|
| Toast (global Snackbar via `ui.noticeShown`) | App.tsx:251. Sources: agentsSlice.ts:97,118,169,188,207,224; terminalsSlice.ts:86,137; reviewsSlice.ts:69 (`failed()`), actionsSlice.ts:96; reposSlice.ts:134,172,188; loopsSlice.ts:151; artifactsSlice, wikiSlice (sync) |
| Page banner | App.tsx:141 warnings; ReviewsPane.tsx:21 GhAlert; ReviewsPane.tsx:189 out-of-date strip (hand-styled `<p role=status>`) |
| Inline `Alert` | ~60 places, listed per slice in the [raw notes](#raw-notes) |
| Inline text errors | Row.tsx:24 (`role=alert`, first error only), CommentComposer.tsx:72, ArtifactsList.tsx:139 (`role=status`), LoopsList.tsx:43 (`role=status`), MemoryCard.tsx:62 (muted colour) |
| OS notifications | features/ui/tray.ts (desktop), web/push.ts:153 (web) |

### 1.6 Empty, loading and error states

| State | Examples | Form |
|---|---|---|
| Empty | Sidebar.tsx:178 "No workspaces yet."; ReposPane.tsx:172 teach + `Add repo`; ReviewsPane.tsx:338 + `Choose repos to watch`; ArtifactsList.tsx:58; WikiTree.tsx:90; LoopsList.tsx:49; ModelsCard.tsx:17 | Plain text; three have a button |
| Loading | WebRoot.tsx:42 (40 px spinner); ConversationView.tsx:236 (20 px); ReviewsPane.tsx:366 (20 px); ReportView.tsx:192 (18 px); SettingsPane.tsx:497 (20 px); CaCard.tsx:70 (18 px); StatsPane.tsx:32 "Loading…"; ArtifactsList.tsx:56 "Loading..."; WikiPane.tsx:73 "Loading..."; LoopsList / MemoryCard / HistoryCard: nothing | 4 spinner sizes, 2 ellipsis styles, no skeletons |
| Error | App.tsx:106 (list error only when nothing selected); ReviewsPane.tsx:366; ArtifactsPane.tsx:221 (sticky, with Retry); WikiPane.tsx:73 (no retry); StatsPane.tsx:31 (only when no data) | No shared component; Retry in 3 places |

## 2. Shell and layout

- **A1** Fixed widths. Rail 72 px (Rail.module.css:2), sidebar 300 px or 220 px (App.module.css:46-55). The sidebar can be hidden (Ctrl/⌘+B, uiSlice.ts:42 `ws.sidebarCollapsed`) but not resized.
- **A2** One breakpoint, `max-width: 720px`, in ~30 CSS blocks and 6 JS `useMediaQuery` strings with different spacing ("(max-width:720px)" EntryPane.tsx:51 vs "(max-width: 720px)" WikiEditor.tsx:11). Strays: 899 px (ArtifactsPane.module.css:33), 480 px (RunnerModelFields.module.css:8), 721 px (App.module.css:58).
- **A3** Phone layout is list/detail by `data-narrow-pane` (App.tsx:219, uiSlice.ts). In detail view the top bar is hidden (App.module.css:164), so section actions (New agent, Add repo, …) are reachable only after `Back`.
- **A4** Rail becomes a bottom bar ≤720 px (Rail.module.css:88-129) with 8 icon-only items (~40 px wide each at 360 px) and no `safe-area-inset-bottom`, while ReplyBox adds it (ReplyBox.module.css:13).
- **A5** StatsBar is a second bottom strip under the rail on phone (24 px, 11 px text, StatsBar.module.css:49-55); its 40 px rule targets a hidden button.
- **A6** EntryPane header has up to 9 inline actions that wrap unpredictably (EntryPane.tsx:308-491, EntryPane.module.css:14-19). Details are capped at 40vh (EntryPane.module.css:115).
- **A7** Detail panes use different insets: 16, 18 and 22 px (ArtifactsPane 16, EntryPane facts 18, ConversationView 22, ChildrenCard margin 12 18 vs RunCard 12 16).
- **A8** Max widths differ: conversation column 860 px, loop form 900 px, wiki editor unbounded.
- **A9** `body { overflow: hidden }` with `100vh` + `100dvh` (index.css:36, App.module.css:4-5); LoginPage uses only `100dvh`.

## 3. Navigation, keyboard and focus

- **A10** Section shortcuts ⌘1–⌘8 accept `metaKey` only (Rail.tsx:105): nothing on Windows or Linux. Not suppressed while typing or in the terminal.
- **A11** Ctrl/⌘+B toggles the sidebar (SidebarToggle.tsx:6-28) and is suppressed in inputs and `.xterm`. Its tooltip text depends on platform (Ctrl+B or ⌘B); the rail titles always say ⌘.
- **A12** Hidden shortcuts in Reviews: ↑/↓ in lists (ReviewsList.tsx:51, ReposList.tsx:25), and in findings `c` / `f` / `s`, `1`–`9`, Backspace, Esc, Enter/Space (ReportView.tsx:253-308). Nothing in the UI mentions them.
- **A13** No shortcut help, no command palette.
- **A14** Lists and trees have no roving tabindex: every row and every disclosure is a tab stop (Sidebar.tsx:85,100; WikiTree.tsx). Only finding rows use roving tabindex (FindingRow.tsx:286).
- **A15** Two hand-rolled tab sets (ReviewsPane.tsx:226, ReposPane.tsx:105) with `role=tab` but no arrow keys, no `aria-controls`; only Repos has a focus ring. EntryPane uses `ToggleButtonGroup` as tabs (EntryPane.tsx:309).
- **A16** Focus rings: some hand-rolled buttons draw `2px solid var(--accent)` at offset −2 (Rail, Sidebar, ReviewsList); others draw nothing custom (EnvFilter chip, ChildrenCard toggle, path button, review tabs, segment buttons, link buttons). `outline: none` without replacement on `.findings` (Report.module.css:152).
- **A17** Autofocus only in New agent, New shell, Rename, Paste, Add repo, Wiki project. Start review, Comment, Fix dialogs focus the container.
- **A18** Focus is lost after removing an item whose trigger disappears (ReviewCard, ChildrenCard rows, menu-opened Rename).
- **A19** `aria-current` is `"page"` in Rail and StatsList but `"true"` in SettingsList, Sidebar and lists.
- **A20** Overflow (⋯) menus exist only on phone (EntryPane.tsx:367) and in ReportView (one item). Desktop has no overflow menu for secondary actions.

## 4. Dialogs and disclosure

- **A21** 36 dialogs (table 1.3): 34 MUI `Dialog`s, one hand-rolled popover, one native `confirm`. Only 3 go full screen on phone (A21e, A21f, A21v).
- **A22** Dialogs that close before the result is known lose user input on failure: Rename (EntryPane.tsx:127), Remove (RemoveDialog.tsx:93), New shell (NewShellDialog.tsx:40), Remove repo, Remove review agent, Delete loop (LoopsPane.tsx:250). New agent, Add repo, Post review and Fix stay open with an inline error.
- **A23** Esc/backdrop while busy: blocked in New agent, Add repo, Comment, Fix, Add environment, Delete artifact; not blocked in Start review (StartReviewDialog.tsx:157), Remove environment, Endpoint, Profile editor, Role editor, Delete wiki page.
- **A24** Destructive confirm styling varies: contained error (Remove agent, Wiki delete, Overwrite, Run on env), text error (Delete artifact, loop, history, memory), not red at all (Rotate, Rotate CA, Remove endpoint, Remove model).
- **A25** Destructive actions with no confirmation: Stop agent, Restore stopped (restarts many), Delete memory key (MemoryCard.tsx:27), Remove endpoint (ModelsGroup.tsx:524), Remove model (:825), Remove host × (ForgesGroup.tsx:223), Remove token (:203), Remove owner × (RepoGroup.tsx:127), Reset profile. Dismiss PR has neither confirm nor undo (ReviewsPane.tsx:119).
- **A26** One native `window.confirm` (WikiEditor.tsx:171). No unsaved-changes guard on section change.
- **A27** The wiki conflict dialog has no way to keep editing (WikiEditor.tsx:86).
- **A28** The one-time enrolment code is lost on Esc or backdrop (AddEnvironmentDialog.tsx:79-83).
- **A29** Disclosure is built 5 ways: `IconButton` ▴/▾ (EntryPane.tsx:337), text button ▾/▸ (ChildrenCard.tsx:64), rotating ▸ (Sidebar.tsx:93), `<details>` (Task, Thinking, tool rows, ConversationsSection, ThreadList, TokenHelp), header button with no glyph (ReviewCard.tsx:69).
- **A30** Read-only and simple forms open as modals although they block nothing: Terminal text (A21f), Run details (A22g), Watched repos (A21l), Endpoint and model forms (A21q, A21r), Set token (A21s).
- **A31** The custom comment popover (A21y) sits at z-index 1000, below MUI's modal layer (1300), with no focus trap; the only authored z-index in the app.

## 5. Feedback

### Toasts

- **A32** One slot: a new notice replaces the current one (uiSlice.ts:115). No queue, no stack.
- **A33** Bottom-left on every width (App.tsx:255). On phone it overlaps the bottom rail and ReplyBox.
- **A34** Every toast is a filled `Alert` with `role=alert` (assertive), even "Copied".
- **A35** Errors auto-hide after 8 s although the toast may be their only record. No pause on hover or focus beyond MUI's default.
- **A36** Severity drifts for the same class of action: Start and Rename are `success`; Stop, Remove, Hide, Restore, Remove repo are `info` (agentsSlice.ts:97-224, reposSlice.ts:188).
- **A37** Error text is the raw backend message (agentsSlice.ts:121, terminalsSlice.ts:86) except Open ("Couldn't open X: …", agentsSlice.ts:149).
- **A38** Forges errors show twice: toast and inline (ForgesGroup.tsx:407 + reviewsSlice.ts:71).

### Success feedback

- **A39** Silent successes: every autosaved setting (SettingsPane.tsx:150-351, ModelsGroup.tsx:212-255), wiki save / move / delete (wikiSlice.ts:339-346), loop pause / resume / edit / delete, memory changes, decisions and notes on findings, Dismiss PR, single Fetch, Detach, reply sent.
- **A40** Copy feedback varies: toast (terminal, cache path), nothing (Settings copy buttons, AboutGroup.tsx:41).

### Errors

- **A41** Errors appear as toast (pane actions), inline `Alert` (dialogs, data loads), inline text with `role=status` (ArtifactsList.tsx:140, LoopsList.tsx:44) or muted text (MemoryCard.tsx:62). Retry exists in 3 places only.
- **A42** Stats hides poll errors once data exists and keeps "Updated HH:MM" (StatsPane.tsx:31).
- **A43** Wiki write warnings are stored and never shown (wikiSlice.ts:343, :526).
- **A44** Web: no state for a lost WebSocket (transport/socket.ts:65,139) and no message when the session expires (WebRoot.tsx:32).

### Loading and empty

- **A45** Loading is a spinner of 12, 14, 18, 20 or 40 px, or text in two ellipsis styles ("Loading..." / "Loading…"), or nothing (LoopsList, MemoryCard, HistoryCard, Sidebar before first load). No skeletons. The Agents refresh spinner appears on every 4 s poll and shifts the top bar (AgentsActions.tsx:14).
- **A46** Busy buttons: label changes ("Starting…", "Cloning…", "Saving…") in some places, an inner spinner with a static label in others (CommentDialog.tsx:168, FixDialog.tsx:110), only `disabled` in most.
- **A47** Empty states are plain text; only Repos, Reviews and the Sidebar filter case offer an action. "No workspaces yet." has no `New agent` button.

### Disabled states

- **A48** Disabled reasons live only in `title` (invisible on touch and to keyboard users): Attach, Stop, Rename, Hide, Remove for offline environments (EntryPane.tsx:320-486, remote.ts:28-56), Open in Editor (:271), Conversation tab (:320), Open in WikiConversations.tsx:35.
- **A49** Disabled with no reason at all: Comment… / Fix… (ReportView.tsx:468-473), auto-review switch (RepoReviewsCard.tsx:73), Reset to defaults (ReviewerProfiles.tsx:211), Rotate CA (CaCard.tsx:95), wiki Save for a new page (WikiEditor.tsx:216), Send in ReplyBox (ReplyBox.tsx:73), Rename with an empty name.

## 6. Colour and tokens

- **A50** Tokens are dark only (index.css:1-22); MUI theme is dark only (theme.ts). No light theme, no `prefers-color-scheme`.
- **A51** Hard-coded colours bypass tokens: `#233047` (ReviewsList.module.css:146, SettingsList.module.css:32, StatsList.module.css:32), `#f85149` (ReviewsPane.module.css:54, SettingsPane.module.css:105, ForgesGroup.module.css:78), `#3fb950` and `#d29922` (EnvironmentsGroup.module.css:57-77, ModelsGroup.module.css:43,95), `#f2c27a` (ReviewsPane.module.css:131), ~10 band and priority colours (Report.module.css:180-412), `#14161c` ×5 for code and terminal surfaces, `#1a1205` and `#0b1220` (Rail.module.css:73,81).
- **A52** Undefined tokens with fallbacks: `--status-error` (ConversationView.module.css:161,205), `--muted` (ArtifactsPane.module.css ×5, ThreadList, ImageViewer), `--surface` and `--background` → `Canvas` (CommentPopover.module.css:9, ArtifactsPane.module.css:94), `--highlight` → `#fde68a` (MarkdownViewer.module.css:12), `--surface-muted`, `--accent-soft`, `--font-sans` (ForgesGroup.module.css:53).
- **A53** MUI CSS variables used as tokens: `--mui-palette-divider`, `--mui-palette-warning-main`, `--mui-palette-error-main` (EnvFilter.module.css:15,25; EnvBadge.module.css:14,19).
- **A54** Fallback colours that differ from the theme: `#2563eb`, `#c0392b`, `#f59e0b` (MarkdownViewer.module.css:42, ThreadList.module.css:30-108).
- **A55** Two status colour systems: `--status-*` tokens and MUI `Chip color=success|error|…` (HistoryCard.tsx:46).
- **A56** `--danger` is defined and mostly unused; red is written as hex or MUI `color="error"`.
- **A57** Opacity dimming (0.55–0.78) for offline, hidden, read-only rows lowers text contrast (Sidebar.module.css:186-210, ReviewCard.module.css:74, Report.module.css:214,535).
- **A58** Third-party surfaces ignore the theme: xterm (`#14161c`, `#d8dbe2`, registry.ts:47-50), Mermaid `theme: "default"` light diagrams on dark (MermaidDiagram.tsx:57).

## 7. Typography, spacing, radius

- **A59** Font sizes in use: 10, 11, 11.5, 12, 12.5, 13, 14, 15, 16, 18, 20, 22 px, plus rem values (0.6875, 0.75, 0.8125 rem) and `1.1em`.
- **A60** Weights 500, 600, 650, 700. 650 only for some h1s.
- **A61** Pane headings: 18 px / 650 (EntryPane, ReviewsPane, LoopsPane), 22 px (wiki page), `1.1em` h2 (artifact), 11 px uppercase micro-headings defined 6+ times.
- **A62** Line heights are almost never set (1.2, 1.45, 1.5, 1.55 where they are).
- **A63** Radii: 0, 2, 3, 4, 5, 6, 7, 8, 10, 12, 14, 999 px, 50 %. Chips alone use 8, 10, 12, 14, 999.
- **A64** Spacing values are ad hoc: 3, 5, 6, 7, 10, 14, 17, 18, 22 px next to 4/8/12/16/24.

## 8. Duplicated components

- **A65** Chips and badges: 8+ patterns (MUI Chip; EnvBadge; EnvFilter pill; ChildrenCard `.chip`; ConversationArtifacts chip; App `.badge`; Rail `.badge`; ReviewsPane `.chip`/`.warnChip`; ReviewCard `.auto`; MergeBadge; ReviewerProfiles/RolesGroup `.badge`; artifacts, wiki scope and wiki search toggle chips).
- **A66** Tabs: 2 hand-rolled tab sets (A15), MUI `Tabs` in ProfileEditor (32 px on phone), ToggleButtonGroup as tabs (EntryPane), `aria-pressed` MUI Buttons as tabs (WikiPane.tsx:24, WikiEditor.tsx:200, ImageViewer.tsx:32) with no visible selected style.
- **A67** Search boxes: ReviewsList `.search`, repos `SearchBox`, native `<input type=search>` (ArtifactsList.tsx:129), MUI TextField (FilterBar).
- **A68** Nav lists: SettingsList and StatsList are copy-pasted CSS.
- **A69** Cards: ChildrenCard (radius 10), RunCard (8), stats `.card` (10, `--panel`), environment `.card` (8, no background), loops `Card.tsx`, review `.card`.
- **A70** Status dots: StatusDot (9 px CSS), PrDot, ModelsGroup dot (9 px CSS), text glyphs ● ○ ◌ (EnvFilter.tsx:12, EnvironmentsGroup.tsx:34, LoopGroup.tsx:54).
- **A71** Tables: three header styles and five cell paddings (ReviewerProfiles, RolesGroup, Forges, Models, Cards).
- **A72** Button resets (`background:none; border:0; font:inherit; cursor:pointer`) repeated in 8+ modules.
- **A73** "Conversations of this item" exists twice with different markup and navigation (WikiConversations.tsx, ConversationsSection.tsx).
- **A74** Repos imports Reviews components through `import.meta.glob` slots (repos/reviewsSlot.ts:26) with dead `!== undefined` guards (ReposPane.tsx:97).

## 9. Buttons and icons

- **A75** Nearly every Button is `size="small"`; dialog actions are medium. Variants for the same role differ: agent `Stop` is text, runner `Stop` is outlined (EntryPane.tsx:440 vs 470); "Add" is outlined in some groups, text in others (ForgesGroup.tsx:297, RepoGroup.tsx:147).
- **A76** Wiki top bar has four equal text buttons and the only contained button is `Sync` (WikiActions.tsx:15-20); the primary `New page` has no emphasis.
- **A77** No `@mui/icons-material`. Icons are 13 inline SVGs (Rail.tsx:23-81, SidebarToggle.tsx:42, EntryPane.tsx:71,89, RepoSlots.tsx), one MUI `SvgIcon` path (App.tsx:48, filled style vs stroked elsewhere), stroke 1.8 vs 2.
- **A78** Text glyphs as icons: ▸ ▾ ▴ ⋯ ↳ ● ○ ◌ ▣ ▤ ▢ ◆ ⌂ ◎ ✓ ✕ × (EntryPane, ChildrenCard, Sidebar, ConversationArtifacts, WikiList.tsx:16-21, FindingRow.tsx:62, AttachButton.tsx:57, VarsEditor.tsx:41). Several depend on font coverage.
- **A79** Icon-only buttons with `aria-label` but no visible tooltip: phone ⋯ and Details (EntryPane.tsx:368,370), rail items on phone (labels hidden).
- **A80** Ellipsis rule is not followed: "Comment…", "Fix…", "Review rules…" use it; "Edit before starting", "Watched repos", "Add repo" open dialogs without it; "Open..." uses three dots.
- **A81** Information only in `title`: env badges (EntryRow.tsx:59-80), chip meanings (EntryPane.tsx:360,541,564), merge reasons (MergeBadge.tsx:22), Ask Claude (ReviewsPane.tsx:102), copy hint (ReposPane.tsx:81), language share % (LanguagesCard.tsx:40), token segments, disk and config paths, profile descriptions.

## 10. Touch and phone

- **A82** 40 px phone targets are patched per component with `min-height: 40px`, negative margins and `!important` (EntryPane.module.css:153-180, ReplyBox.module.css:22, App.module.css:177), and a global `.MuiDialogActions` override that leaks app-wide (RolesGroup.module.css:149).
- **A83** Below 40 px on phone: small Buttons (~31 px), review and repo tabs (~30 px), chips (24–26 px), Comment/Fix/Skip segments (~25 px), link buttons (~16 px), `<summary>` rows (17–22 px, ConversationView.module.css:251), path button (EntryPane.tsx:509), ImageViewer Fit/100%, loop header buttons, dialog actions (36 px), Snackbar close.
- **A84** Hover-only actions: RefsTable row actions appear on hover and hide the workspace chips (RefsTable.module.css:83-97).
- **A85** Selection-to-comment listens to `mouseup`/`keyup` (MarkdownViewer.tsx:215) and may never fire on touch.
- **A86** Phone hides information silently: status label (EntryPane.tsx:353), the waiting hint (ConversationView.module.css:292), all but 2 artifact and wiki chips, the reply placeholder and Enter-to-send (ReplyBox.tsx:71-85).
- **A87** Report view has no phone layout: nowrap rows, 44 px indents, 2-column grids (Report.module.css:222,416,463).
- **A88** Model tables keep 640–900 px min-width with horizontal scroll (ModelsGroup.module.css:54,114) while other settings tables stack.
- **A89** Phone inputs are 13–14 px; iOS zooms the page when an input under 16 px gets focus.
- **A90** The 40 px rule is applied to non-interactive pills (WikiPageView.module.css:65-72).

## 11. Accessibility

- **A91** Status by colour alone: EnvFilter dots (glyph `aria-hidden`, status only in `title`), PrDot in list rows, graph nodes by scope, offline opacity.
- **A92** `role=log` wraps the whole conversation (ConversationView.tsx:244) and re-announces every update.
- **A93** Errors use `role=status` in some places and `role=alert` in others (A41).
- **A94** `div aria-label="You"` has no role (ConversationView.tsx:147); `aria-label="Reply to {thread.id}"` reads an internal id (ThreadList.tsx:119).
- **A95** Spinners without accessible names: ConversationView.tsx:262, StartReviewDialog.tsx:166, ReposActions.tsx:25.
- **A96** Settings `Row` label is a `<span>`, not a `<label>` (Row.tsx), and shows only the first error (Row.tsx:26).
- **A97** WikiGraph SVG has no text alternative; Mermaid diagrams are `<img alt="Diagram">`.
- **A98** A window-level `paste` handler uploads any pasted image while Artifacts is open (ArtifactsList.tsx:82-92).

## 12. Terminology

- **A99** The Agents list is titled "Workspaces" (Sidebar.tsx:177), "All workspaces", "No workspaces yet."; the dialog is "Rename workspace" on an agent; "New shell" opens "New shell workspace" with button "Open shell".
- **A100** Remove / Delete / Stop / Clear / Hide / Detach / Close mixed, sometimes in one sentence (RemoveDialog.tsx:22,64; ReviewCard.tsx:112).
- **A101** Status words: idle is labelled "Waiting" but counted as "Needs input"; top bar "N waiting for you", phone "N waiting", title "N needs input".
- **A102** Environment overloaded: remote host ("Environment") and stale process env ("old environment" chip, EntryPane.tsx:360); also "machine", "host", "local".
- **A103** Reviews: profile / reviewer / review agent; "Event" for the review verdict (CommentDialog.tsx:126); "Comment" is both a decision and an event; "GitHub" hard-coded for Forgejo PRs (ReviewsPane.tsx:102, CommentDialog.tsx:149, actionsSlice.ts:96).
- **A104** Two "Roles" (Agent roles group vs Models › Roles) and "Restart" vs "Restart daemon" for the same action (ModelsGroup.tsx:278, EnvironmentSettingsCard.tsx:107).
- **A105** Retry / Reload / Refresh; "Documents" vs "markdown" vs "Document"; "Run code on {env}?" confirms a save, not a run.
- **A106** CLI and config jargon in user text: `ws machine spawn --env`, `ws env rm`, `ws restart`, `default_scope`, `config.toml`, `make build`, `brew install gh`, `ws machine memory set`.
- **A107** Casing: "Open in Editor", "Open Stats" (Title Case) among sentence case; "ws runner" vs "Claude Code".

## 13. Web and desktop

- **A108** Detection: `isTauri = "__TAURI_INTERNALS__" in window` (transport/transport.ts:2), `isWeb = !isTauri` (platform.ts:4). Web wraps `App` in `WebRoot` and registers a service worker (main.tsx:23-38).
- **A109** Web only: LoginPage, WebRoot, BrowserPushRow (SettingsPane.tsx:355), Log out (AboutGroup.tsx:149), notification help (SettingsPane.tsx:325), Workspaces note (:414).
- **A110** Desktop only: Open in Editor and Open folder (EntryPane.tsx:266-268), tray (features/ui/tray.ts), native opener.
- **A111** On web the `Open...` button can render an empty menu for a remote agent (EntryPane.tsx:421), and the path button is not gated (EntryPane.tsx:509).
- **A112** Transport: web uses HTTP + WebSocket with 1–30 s reconnect backoff (transport/socket.ts:10-11) but nothing in the UI shows the connection state (A44).
- **A113** The Tauri CSP is `default-src 'self'` (src-tauri/tauri.conf.json:24): inline `<script>` is blocked, so any pre-paint script must be a file.

## 14. Motion

- **A114** No motion tokens. Durations in use: 120 ms caret (Sidebar.module.css:126), 1.4 s status pulse (StatusDot.module.css:27), MUI defaults.
- **A115** No `prefers-reduced-motion` anywhere; smooth scrolling in ConversationView.tsx:230.
- **A116** Expanding cards and findings pop in with no transition; the sidebar collapses instantly.

## Top 15 inconsistencies

1. **Disabled reasons and explanations only in `title`** (A48, A81): invisible on phones, where half the use is.
2. **One toast slot, bottom-left, assertive, overlapping the phone nav** (A32–A35).
3. **Dark-only tokens bypassed by ~40 hard-coded hex values and 8 undefined variables** (A50–A54).
4. **36 dialogs, 3 phone-ready; simple forms and read-only views as modals** (A21, A30).
5. **Dialogs that close before the result lose input on failure** (A22).
6. **Destructive actions: some confirm, some do not, three different red styles** (A24, A25).
7. **Silent successes** for autosaves, wiki and loop edits, decisions (A39).
8. **Tap targets under 40 px on phone** in tabs, chips, segments, summaries and dialog actions (A82, A83).
9. **Five disclosure patterns and eight chip patterns** (A29, A65).
10. **Errors as toast, Alert, `role=status` text or muted text; Retry in 3 places** (A41, A93).
11. **Loading as five spinner sizes, two ellipsis styles or nothing** (A45, A46).
12. **Agents vs workspaces, remove vs delete, environment overloaded** (A99–A102).
13. **⌘-only section shortcuts and hidden review shortcuts** (A10, A12, A13).
14. **Inconsistent focus rings and tab semantics on hand-rolled controls** (A15, A16).
15. **Twelve font sizes, four weights, twelve radii** (A59–A63).

## Raw notes

The per-slice notes this page condenses list every inline `Alert`, every
action's feedback, and every font size, padding and colour, file by file.
Read them when a finding above is not detailed enough:

- [Agents, conversation, terminals, create, rail, web](audit-notes/agents-shell.md)
- [Reviews and repos](audit-notes/reviews-repos.md)
- [Settings and stats](audit-notes/settings-stats.md)
- [Artifacts, wiki and loops](audit-notes/artifacts-wiki-loops.md)
