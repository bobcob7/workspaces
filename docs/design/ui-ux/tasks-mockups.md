# PR 2 tasks: mockups for every screen

> **Historical plan.** This is the brief the mockups were built from. It is not kept
> current: where it differs from `docs/ui/mockups/` (for example, `shoot.mjs` commits a
> curated set of screenshots and writes the rest to the gitignored `img/all/`, and the
> pages link `../tokens.css`), the folder and [docs/ui/mockups.md](../../ui/mockups.md) win.

Tasks for the implementers of PR 2 of the [UI/UX overhaul](README.md).
Branch `docs/ui-mockups`. The kit and the worked example are done:

| File | What it is |
|---|---|
| [mockups/kit.css](../../ui/mockups/kit.css) | Mockup component styles, tokens only. The class index is at the top of the file |
| [mockups/kit.js](../../ui/mockups/kit.js) | Theme / scheme / width toolbar, shot mode, icon sprite, shared rail, bottom navigation and status bar |
| [mockups/shell.html](../../ui/mockups/shell.html) | **The worked example.** Copy its structure. Read it fully before you start |
| [mockups/index.html](../../ui/mockups/index.html) | Index of every page and screen id, legend, how to view and screenshot |

Rules the mockups follow are in [docs/ui](../../ui/README.md). The ones
you need most: [audit](../../ui/audit.md) (the inventory and the finding
ids you cite), [layout](../../ui/layout.md), [navigation](../../ui/navigation.md)
(action priority per pane), [disclosure](../../ui/disclosure.md) (what each
dialog becomes), [feedback](../../ui/feedback.md) (toasts, loading, empty,
error, disabled), [components](../../ui/components.md),
[terminology](../../ui/terminology.md) (words to use; renames).

## Top rules (every task)

1. **One task, one HTML page.** Create only the files your task names. Don't edit `kit.css`, `kit.js`, `shell.html`, `index.html` or `tokens.css`. If the kit lacks something, build it from existing kit classes in your page; if that is impossible, use a `<style>` block in your page that only uses `var(--…)` tokens, and list it under `## Kit gaps` in your report.
2. **Head of every page**, exactly:
   ```html
   <link rel="stylesheet" href="../tokens.css">
   <link rel="stylesheet" href="kit.css">
   <script src="kit.js"></script>
   ```
   Nothing else is linked. No other scripts.
3. **No colour literals.** No hex, no `rgb(`/`hsl(`, no named colours, no `style="color:…"` or `background:` in inline styles. Inline `style` may set only layout (`top`, `right`, `width`, `padding: var(--space-…)`, grid, custom properties like `--kit-list-width`).
4. **Every screen** is `<section class="screen" id="<page>-<screen>">` with a `.screen__head` (h2 name, `.screen__audit` with the audit ids it resolves, `.screen__notes` saying what moved and what is new) and one `.frame`. Use exactly the screen ids in your task. Phone and desktop are the same markup: `.app data-pane="list|detail"`, `.desk-only`, `.phone-only` (see the comment at the top of `shell.html`).
5. **No feature loss.** Every input (field, button, menu item, shortcut, toggle) and every output (fact, count, status, message) that the listed source files render today appears in at least one screen of your page, with its current label or the renamed label from [terminology](../../ui/terminology.md#renames-this-implies). Read the source files for the real labels and data. Moving is fine; losing is not. Your report has an **inventory table**: `source file:line → label → screen id` for every one.
6. **Words**: sentence case; verb-first buttons; `…` (one character) on buttons that open a form, menu choice or confirm; "agent" not "workspace" for rows in Agents; no CLI commands as the only explanation.
7. **Phone**: tap targets ≥ 44 px (kit controls already switch at ≤ 720 px; don't shrink them); nothing hover-only; dialogs with forms and drawers are full screen; confirms stay small; tables of more than 3 columns use `<table class="table" data-stack>` with `data-label` on each `<td>`.
8. **States**: each task lists the states it must show. A state may share a screen with another when both fit (say which in the notes).
9. **Icons** only through `<span class="icon" data-icon="name">` with names from `kit.js` (`ICONS`). No text glyphs as icons (▸ ▾ ⋯ ● ○ ✕ ↳ …); `·` as a separator and `…` in labels are fine.
10. **Sample data** looks real and is the same across screens of a page (same agent names, repos, PR numbers). Use `owner/repo`, `mini`, `studio`, `This machine`, `fix-login`, etc. as in `shell.html`. No real people's names or emails.

### Environment

- Node is v20 in the pod; that is fine here (no build).
- Playwright is **not** a repo dependency. Install it outside the repo:
  ```bash
  mkdir -p "$CLAUDE_JOB_DIR/tmp/pw" && cd "$CLAUDE_JOB_DIR/tmp/pw"
  npm init -y >/dev/null && npm i playwright
  npx playwright install chromium-headless-shell   # a cached copy may already be in ~/.cache/ms-playwright
  ```
  A script that `import`s Playwright must live in that directory (or use `createRequire`). With the raw headless shell binary instead: `chrome-headless-shell --no-sandbox --disable-gpu --hide-scrollbars --window-size=1440,900 --screenshot=out.png "file://…/page.html?shot=<id>&theme=dark&scheme=default"`.
- **Check script** (save as `$CLAUDE_JOB_DIR/tmp/pw/check.mjs`): renders every screen of a page in dark and light at both widths, writes PNGs, prints console errors.
  ```js
  import { chromium } from "playwright";
  import { pathToFileURL } from "node:url";
  const [page, out] = process.argv.slice(2);
  const browser = await chromium.launch();
  const errors = [];
  for (const width of ["desktop", "phone"]) {
    const ctx = await browser.newContext(width === "desktop"
      ? { viewport: { width: 1440, height: 900 } }
      : { viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true });
    const p = await ctx.newPage();
    p.on("console", (m) => { if (m.type() === "error") errors.push(`${width}: ${m.text()}`); });
    p.on("pageerror", (e) => errors.push(`${width}: ${e.message}`));
    await p.goto(pathToFileURL(page).href);
    const ids = await p.$$eval("section.screen", (s) => s.map((x) => x.id));
    for (const theme of ["dark", "light"]) for (const id of ids) {
      await p.goto(`${pathToFileURL(page).href}?shot=${id}&theme=${theme}&scheme=default`);
      await p.screenshot({ path: `${out}/${id}-${theme}-${width}.png` });
    }
    await ctx.close();
  }
  await browser.close();
  console.log(errors.length ? errors.join("\n") : "no console errors");
  ```
  Run: `cd "$CLAUDE_JOB_DIR/tmp/pw" && mkdir -p png && node check.mjs <abs path to page> png`. **Look at the PNGs** (at least every desktop-dark and phone-light one): clipped text, overlaps, sideways scroll at 390 px, controls under 44 px on phone, invisible text in light. Don't commit PNGs (task TS does).
- **Tap target check** (phone): in the same script, at phone width, `await p.$$eval(".frame button, .frame [role=tab], .frame a, .frame input, .frame .chip", (els) => els.filter((e) => e.offsetParent && e.getBoundingClientRect().height < 40).map((e) => e.textContent.trim()))` must print nothing for visible controls (chips get a padded hit area, so check `.chip` with `::after`: allowed at 24 px visible).
- Commit after each screen or two and push (`git push origin HEAD:<your branch>`), so a killed session loses little. Every commit message ends with:
  ```
  Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>
  ```
  (user instruction for this run; it overrides the role's trailer). Conventional commits: `docs(design): …`.
- Never wait with a loop on `pgrep -f <pattern>` (it matches itself). Run long jobs as background commands and wait for their completion notice. Before `ws machine result`, make sure none of your background jobs is still running.
- Never wait on a permission prompt. If a command is refused, pick another way or list it under `## Not run here` in your report, and record `PASS` if everything that could run passed.

### Acceptance (every task)

- [ ] Only the task's files changed (`git diff --stat origin/docs/ui-mockups`).
- [ ] The page links only `tokens.css`, `kit.css`, `kit.js` (`grep -nE '<(link|script)' <file>` shows exactly the three lines).
- [ ] `grep -nE '#[0-9a-fA-F]{3,8}\b|rgb\(|hsl\(' <file> | grep -v 'href="#'` prints nothing; `grep -nE 'style="[^"]*(color|background)' <file>` prints nothing.
- [ ] Every screen id listed in the task exists once: `grep -o 'class="screen" id="[^"]*"' <file>`; each has `.screen__audit` with at least one audit id or doc reference.
- [ ] `node check.mjs` prints `no console errors`; PNGs looked at in both themes at both widths.
- [ ] Phone tap-target check prints nothing.
- [ ] The report has the inventory table (rule 5) and lists every source label that has **no** screen (must be empty, or explain why it is redundant per [principles](../../ui/principles.md#1-no-feature-loss)).

## Tasks

All of T1–T14 touch disjoint files and can run in parallel. TZ can run
beside them (it only deletes and relinks; it links to the page names
fixed below). TS runs last, after T1–T14 and TZ are merged.

Paths in **Sources** are relative to `desktop/src/`. **Audit notes** are
the raw notes in `docs/ui/audit-notes/` with every inline alert and
action per slice: read the section for your sources.

---

### T1 · Agents: list and agent detail

- **File**: `docs/ui/mockups/agents.html`
- **Sources**: `features/agents/Sidebar.tsx`, `FilterBar.tsx`, `EnvFilter.tsx`, `EntryRow.tsx`, `EnvBadge.tsx`, `ScopeBadges.tsx`, `StatusDot.tsx`, `StepProgress.tsx`, `EntryPane.tsx` (header, actions, details, chips, links; **not** the conversation/terminal views), `ChildrenCard.tsx`, `RunCard.tsx`, `RootProgress.tsx`, `RemoveDialog.tsx`, `AgentsActions.tsx`, `status.ts` (status words), `remote.ts` (offline reasons), `App.tsx:65-118` (OrphanShell, empty and error), `features/wiki/ProjectTag.tsx` (shown in the agent pane). Audit notes: `agents-shell.md`.
- **Primitives**: List/Tree + ListRow, SearchField, ChipButton (filters), Tag, StatusDot, PaneHeader + OverflowMenu + MenuButton (`Open ▾`), Tabs (view switch), Disclosure (Details, children), Card, InlineEditor (rename), ConfirmDialog, DisabledReason, EmptyState, Skeleton.
- **Screens**:

| Id | Shows | Desktop | Phone (`data-pane`) | States |
|---|---|---|---|---|
| `agents-list` | Full list: search, Status select, "Show hidden (n)" chip, environment chips (All, This machine, enrolled envs with online/offline/stale dots + words), groups Needs input / All agents, tree with parents and children (`aria-expanded`), rows with status dot, name, status + step line, env tag, offline/stale tags, parent label "Started by …", progress (StepProgress), age; a shell row; a hidden row (when shown); selected row | list + "Select an agent" detail (EmptyState with `New agent…`) | `list` | default |
| `agents-list-loading` | First load: `ListSkeleton` (6 rows, 2 lines) in the list; the detail pane shows nothing selected yet. No polling spinner in the top bar (A45) | list skeleton | `list` | loading |
| `agents-empty` | "No agents yet" + `New agent…`; filtered: "No agents match" + `Clear filters`; "Every agent is hidden" | empty list (nothing yet) + detail empty | `list` (filtered variant) | empty ×3 (desktop shows "nothing yet", phone shows "no results"; put "every agent is hidden" in the desktop detail pane as a second EmptyState) |
| `agents-detail` | Pane header for a working agent: dot + status word, name, tags (env, repos, "3 children", "Started before the daemon", project tag), primary `Attach`, `Open ▾`, `Stop`, More actions; Details disclosure open with every fact EntryPane shows (path with Copy, session id, started, model, runner, permission mode, tokens line, scope badges, links, reviewing PR, loop run "Loop n" + Needs attention/Blocked, hidden); ChildrenCard open with child rows; RunCard; RootProgress | full | `detail` (Details collapsed) | default |
| `agents-detail-offline` | Agent on an offline environment: actions disabled with one DisabledReason line; More actions menu open with reasons on disabled items | full | `detail` | disabled-with-reason |
| `agents-rename` | `Rename…` from More actions → InlineEditor on the title, with one error ("Name can't contain spaces") | full | `detail` | editing, error |
| `agents-remove` | ConfirmDialog "Remove fix-login and 3 agents it started?" with the removed tree, unchecked checkbox "Keep the agents it started on this environment; they become top-level" (RemoveDialog, workspace renamed to agent), `Cancel` / `Remove 4 agents`; second dialog state: busy (`Remove` loading) shown on phone | dialog | dialog, busy | default, busy |
| `agents-remove-failed` | Same dialog after failure: inline error Alert above the buttons, buttons enabled | dialog | dialog | error |
| `agents-orphan-shell` | A shell with no agent (OrphanShell): header with `Close` in More actions, terminal area placeholder | full | `detail` | default |
| `agents-error` | List failed to load ("Couldn't load agents" ErrorState + Retry + Details with the raw message); the `ws_missing` case explains "Install ws…" in plain words with the command in Details | detail pane ErrorState | `list` with ErrorState | error |
| `agents-toasts` | Toasts for this area: "Started agent fix-login" + Open; "Hid fix-login" + Undo; "Stopped fix-login" + Resume; error "Couldn't stop …" (stays) | stack of 3 | 1 | success, undo, error |

- **Must include** (A-ids to cite): A6, A14, A18, A19, A20, A25, A29, A48, A65, A70, A81, A86, A91, A99–A102, A111.
- **Inventory**: every action of EntryPane (Attach, Resume, Detach, Stop, Stop runner, Open in editor, Open folder, Open terminal, Rename, Hide/Unhide, Remove, Copy path, Details toggle, view switch), every chip and fact, every FilterBar/EnvFilter control, both AgentsActions buttons, the refresh indicator (now gone: say where freshness is shown).

---

### T2 · Conversation, terminal and reply

- **File**: `docs/ui/mockups/conversation.html`
- **Sources**: `features/conversation/ConversationView.tsx`, `rows.ts`, `ConversationArtifacts.tsx`; `features/wiki/ConversationWiki.tsx`; `features/terminals/TerminalView.tsx`, `TerminalTools.tsx` (toolbar, paste fallback A21e, terminal text A21f), `ReplyBox.tsx`; `features/artifacts/AttachButton.tsx` (attachment bar), `ArtifactRef.tsx`; `features/wiki/WikiRef.tsx`; `EntryPane.tsx:300-330` (view switch). Audit notes: `agents-shell.md`.
- **Primitives**: Tabs, Disclosure (task, thinking, tool rows), ChipButton (artifact and wiki chips), InlinePanel (paste), Drawer (terminal text), IconButton, Spinner, composer (`.composer`).
- **Screens**:

| Id | Shows | Phone | States |
|---|---|---|---|
| `conversation-view` | Conversation tab: user message, assistant prose with code, Task disclosure (closed), Thinking disclosure (open), tool rows (Bash, Edit, Read) as row disclosures with output in `.pre`, waiting hint, "Jump to latest" button, ConversationArtifacts strip and ConversationWiki strip (all chips, "+3 more" as a ChipButton that expands), reply box with attachment bar (2 attachments, remove buttons) | `detail`; chips wrap, nothing hidden (A86) | default |
| `conversation-states` | First load Spinner "Loading conversation"; an error ErrorState with Retry; an empty "No messages yet" | `detail` | loading (desktop), error (phone); empty described in notes and shown in a Disclosure-free second pane region |
| `conversation-needs-input` | Agent needs input: banner at top of the conversation ("fix-login needs input: allow `make deploy`?") with the action to Attach; reply box focused with placeholder and "Enter to send" hint visible on phone too (A86) | `detail` | needs input |
| `terminal-view` | Terminal tab: `.terminal` with sample output and cursor, TerminalTools toolbar (every tool button with its label/tooltip: copy, paste, text view, keys…), Detach | `detail` | attached |
| `terminal-detached` | Terminal not attached: EmptyState "Not attached" + `Attach`; offline variant with DisabledReason | `detail` | disabled-with-reason |
| `terminal-paste` | Clipboard read failed → InlinePanel above the terminal "Paste into the terminal" with a text area, `Cancel`/`Paste` | `detail` | inline panel |
| `terminal-text` | "Terminal text" Drawer (wide) with selectable mono text and `Copy` (shows "Copied" state) | full-screen drawer | read-only, copied |
| `shell-view` | Shell tab (dir terminal) for an agent | `detail` | default |
| `reply-states` | Reply box: empty (Send disabled, placeholder says what to type), typing, sending (Send loading), send failed (inline error under the box) | `detail` above bottom nav | disabled, loading, error |

- **Must include**: A29, A45, A85, A86, A92, A94, A21e, A21f, A30, A58 (terminal uses `--color-terminal-*`), A78.
- **Inventory**: every row kind in `rows.ts`, every TerminalTools control, ReplyBox controls and hints, AttachButton states.

---

### T3 · New agent and new shell

- **File**: `docs/ui/mockups/create.html`
- **Sources**: `features/create/NewAgentDialog.tsx`, `NewShellDialog.tsx`, `RepoSpecsField.tsx`, `EnvironmentField.tsx`, `ScopeField.tsx`, `RunnerModelFields.tsx`, `usePrefilledSpecs.ts`, `useRunnerSettings.ts`, `features/agents/AgentsActions.tsx`, `features/repos/ReposPane.tsx` (New agent / New shell from a repo prefill). Audit notes: `agents-shell.md`.
- **Primitives**: Drawer (default width), FormField, select, Switch/Checkbox, ChipButton (repo specs with remove), Alert (inline error), Button `loading`, ConfirmDialog ("Discard changes?").
- **Screens**:

| Id | Shows | Phone | States |
|---|---|---|---|
| `create-agent` | New agent drawer over the Agents section: every field (Name, Task, repo specs with add/remove and ref, Offline: use the cache…, Environment, May start children on (scope), Runner, Model, Endpoint, Permission mode, role if present), footer `Cancel` / `Start agent` | full-screen, Close left, `Start` right | default (filled) |
| `create-agent-errors` | Field errors on submit (empty Task, invalid name), focus on the first invalid field | full screen | validation |
| `create-agent-busy` | Submitting: `Start agent` loading, Esc and scrim ignored | full screen | loading |
| `create-agent-failed` | Server error: inline Alert above the footer, drawer stays open with input kept | full screen | error |
| `create-agent-prefilled` | Opened from a repo (Repos › `New agent…`): repo spec prefilled | full screen | prefilled |
| `create-agent-offline-env` | Environment select with an offline env: option disabled with reason text; scope field shows offline envs as unavailable | full screen | disabled-with-reason |
| `create-shell` | New shell drawer (title "New shell", button "Start shell"): Name, repos, environment | full screen | default |
| `create-shell-failed` | New shell waits for the result: busy, then failure inline (A22) | full screen | loading (desktop), error (phone) |
| `create-discard` | Closing a dirty drawer: ConfirmDialog "Discard changes?" `Keep editing` / `Discard` | small dialog | confirm |

- **Must include**: A21a, A21b, A22, A23, A26, A46, A89, A99, A80.
- **Inventory**: every field, option, helper text and validation message in the sources.

---

### T4 · Reviews: list, pull request and review agent

- **File**: `docs/ui/mockups/reviews.html`
- **Sources**: `features/reviews/ReviewsList.tsx`, `groups.ts`, `PrDot.tsx`, `ReviewsActions.tsx`, `ReviewsPane.tsx` (header, actions, GhAlert, out-of-date strip, tabs, Description tab, older reviews menu, dismiss), `ReviewCard.tsx` (review agent card, remove A21m), `MergeBadge.tsx`, `StartReviewDialog.tsx` (A21i), `WatchedReposDialog.tsx` (A21l), `actionsSlice.ts` and `reviewsSlice.ts` (toasts). **Not** the findings report (T5). Audit notes: `reviews-repos.md`.
- **Primitives**: List + ListRow, SearchField, select FormFields, Disclosure (Dismissed group), PaneHeader + OverflowMenu + MenuButton (older reviews), Tabs, Banner, Tag, Card, Drawer, Switch, ConfirmDialog, EmptyState.
- **Screens**:

| Id | Shows | Phone | States |
|---|---|---|---|
| `reviews-list` | Top bar: status text ("Checked 2 min ago"), `Check now`, `Watched repos…` (in More actions per navigation.md). List: search, the 3 selects, groups To review / Reviewing / Reviewed, Dismissed collapsed (Disclosure group with count), rows with PrDot status + word, title, `owner/repo#n`, author, age, merge badge | `list` | default |
| `reviews-pr` | PR pane: header (title, `owner/repo#n`, state, MergeBadge with its reason visible, primary `Review`, `Ask Claude`, `Open on Forgejo`, More actions: Review with options…, Dismiss, Open agent; older reviews MenuButton), tabs Findings / Description / Review agent with Description selected (Markdown body) | `detail` | default |
| `reviews-pr-reviewing` | Review running: Review agent tab with ReviewCard(s) (status, profile, progress text "1 of 4 profiles submitted", Disclosure body, remove), `Review` disabled with reason | `detail` | loading/progress, disabled-with-reason |
| `reviews-out-of-date` | Out-of-date banner ("New commits since this review") with `Review again` primary; GhAlert banner (gh missing / not signed in) with plain words and the command in Details | `detail` | banner ×2 |
| `reviews-older-menu` | Older reviews MenuButton open: items `{sha} · {age} · {workspace}` | `detail` | menu open |
| `reviews-start` | "Review with options…" Drawer (A21i): every StartReviewDialog field; busy state (Esc blocked) on phone | full screen | default, loading |
| `reviews-watched` | Watched repos Drawer (A21l): repo rows with switches (auto-review etc. from the source), add, optimistic SaveStatus | full screen | default, saved |
| `reviews-remove-agent` | ConfirmDialog "Remove review agent …?" (A21m) | dialog | default |
| `reviews-empty` | Not set up: "Watch a repo to see its pull requests" + `Watched repos…`; filtered: "No pull requests match" + `Clear filters`; nothing selected | `list` | empty ×3 |
| `reviews-errors` | List error (ErrorState + Retry); Dismiss toast with Undo; "Couldn't post…" error toast | — | error, undo |

- **Must include**: A12, A15, A20, A25 (Dismiss gets Undo), A36, A38, A49, A66, A80, A81, A87, A103, A105.
- **Inventory**: every list filter and select option, every header action, every ReviewCard fact and control, every field of the two drawers.

---

### T5 · Reviews: findings report, Post a review, Fix

- **File**: `docs/ui/mockups/report.html`
- **Sources**: `features/reviews/ReportView.tsx`, `FindingRow.tsx`, `report.ts`, `reportsSlice.ts`, `useReports.ts`, `CommentDialog.tsx` (A21j), `FixDialog.tsx` (A21k), `Report.module.css` (bands, priorities), `RepoSlots.tsx` (if rendered in the report). Audit notes: `reviews-repos.md`.
- **Primitives**: Disclosure (finding rows, bands, Optional band), SegmentedControl (Comment / Fix / Skip), ChipButton (filter chips, profile tiles), Tag (priority), Button (Act again as a button, not a menu), sticky `.pane-footer` (tally + `Comment…` / `Fix…`), Drawer (wide), Kbd, Skeleton, ErrorState.
- **Screens**:

| Id | Shows | Phone | States |
|---|---|---|---|
| `report-findings` | Findings tab: summary line, filter chips (priorities, profiles as tiles, `Show superseded` as a toggle chip, not a one-item menu), bands (Must fix, Should fix, Optional collapsed), finding rows (priority tag, title, file:line, profile, decision segmented control, decided state), one row focused showing the Kbd hints (`C` `F` `S`), sticky tally footer `3 to comment · 2 to fix` with `Comment…` and `Fix…` | `detail`; rows wrap, no 44 px indents, one column (A87) | default |
| `report-finding-open` | An expanded finding: body, suggestions list (1–9), code excerpt, `Act again` button, note field | `detail` | expanded |
| `report-loading` | Report loading (Skeleton rows) and refresh after a decision (LinearProgress at top, content kept) | `detail` | loading, refresh |
| `report-error` | "Couldn't load the report" ErrorState with Details + Retry | `detail` | error |
| `report-disabled` | `Comment…` / `Fix…` disabled with a DisabledReason ("Decide at least one finding first" / "The review is still running") (A49) | `detail` | disabled-with-reason |
| `report-post` | Post a review Drawer (wide, A21j): Verdict (was "Event": Comment, Approve, Request changes), body, per-finding comments list, `Post review` primary, Mod+Enter hint; findings stay visible behind it on desktop | full screen | default |
| `report-post-busy` | Posting (loading), then failure inline Alert; Esc blocked | full screen | loading (desktop), error (phone) |
| `report-fix` | Fix N findings Drawer (wide, A21k): every FixDialog field (agent/runner/model choices, instructions), `Start fix` | full screen | default |
| `report-empty` | "No findings" (review clean) and "No findings match the filters" + `Clear filters` | `detail` | empty ×2 |

- **Must include**: A12, A13, A16, A20, A46, A49, A65, A66, A83, A87, A103, A21j, A21k.
- **Inventory**: every finding field, every filter, every keyboard shortcut (shown in Kbd hints or the notes pointing at `shell.html#shell-shortcuts`), every field of the two drawers.

---

### T6 · Loops: list, detail, form, history and memory

- **File**: `docs/ui/mockups/loops.html`
- **Sources**: `features/loops/LoopsList.tsx`, `LoopGroup.tsx`, `LoopsActions.tsx`, `LoopsPane.tsx` (detail cards: Schedule, Agent, Prompt, Gate script, Repos, Variables, History and memory, …; delete A22e), `LoopForm.tsx`, `VarsEditor.tsx`, `AmountInput.tsx`, `Card.tsx`, `gate.ts`, `period.ts`, `ConfirmRemoteCodeDialog.tsx` (A22f), `HistoryCard.tsx` (A22i), `RunDialog.tsx` (A22g), `MemoryCard.tsx` (A22j), `MemoryDialog.tsx` (A22h). Audit notes: `artifacts-wiki-loops.md`.
- **Primitives**: List grouped by environment (Disclosure group, StatusDot for env), PaneHeader (`Run now` primary, `Pause`/`Resume`, `Edit`, More actions: Delete…), Card, DataTable (`data-stack`), Pane view (form with sticky footer), InlineEditor (memory rows), Drawer (run details), ConfirmDialog, EmptyState, Banner (env offline).
- **Screens**:

| Id | Shows | Phone | States |
|---|---|---|---|
| `loops-list` | Env filter, groups per environment (offline group with reason), rows: dot (status), name, every/next run, paused tag, attention tag | `list` | default |
| `loops-detail` | Loop detail: header + every card with every fact (Every, Next run, Last run, Last check, Runs, Keep, Timeout, Runner, Model, Endpoint, Permission mode, Prompt, Gate script, Repos, Variables / "No variables") | `detail` | default |
| `loops-form` | Pane view "Edit loop" / "New loop": every LoopForm field (Name, Every + unit, Keep runs, Timeout, Hide runs in Agents + helper, Agent fields, Prompt, Gate script editor, Repos, Variables editor with add/remove), sticky footer `Cancel` / `Save` | `detail` full | default |
| `loops-form-errors` | Validation on submit and a server error Alert above the footer | `detail` | validation, error |
| `loops-allow-script` | ConfirmDialog "Save and allow this script to run on mini?" / `Save and allow` (A22f, A105) | dialog | confirm |
| `loops-history` | History card: DataTable of runs (status, started, duration, agent link, result) with `Run details` opening a Drawer (A22g) with all RunDialog facts; `Clear history…` | stacked table; full-screen drawer | default |
| `loops-memory` | Memory card: DataTable key/value with InlineEditor on one row (Save/Cancel), `Add memory…` inline, delete key → toast with Undo; `Clear memory…` | stacked | editing, undo |
| `loops-confirms` | Delete loop / Clear history / Clear memory ConfirmDialogs (desktop shows Delete loop busy, phone shows Clear history) | dialog | confirm, busy |
| `loops-empty` | "No loops yet" + `New loop…`; History "No runs yet" + `Run now`; Memory "Nothing remembered yet" + `Add memory…` | — | empty ×3 |
| `loops-states` | List loading Skeleton; memory/history load ErrorState with Retry (was muted text, A41); env offline banner | — | loading, error |

- **Must include**: A22, A25, A39, A41, A45, A55, A70, A71, A88, A105, A21/A30 mapping for A22e–A22j.
- **Inventory**: every LoopForm field and helper, every detail fact, every History/Memory column and action.

---

### T7 · Repos

- **File**: `docs/ui/mockups/repos.html`
- **Sources**: `features/repos/ReposList.tsx`, `SearchBox.tsx`, `ReposActions.tsx`, `ReposPane.tsx`, `RefsTable.tsx`, `AddRepoDialog.tsx` (A21g), `RemoveRepoDialog.tsx` (A21h), `repos.ts`, `reposSlice.ts` (toasts); `features/reviews/RepoReviewsCard.tsx` and `RepoSlots.tsx` (shown in the repo pane). Audit notes: `reviews-repos.md`.
- **Primitives**: List grouped by host/owner, SearchField, PaneHeader (`New agent…` primary, `New shell…`, `Fetch`, More actions: Copy cache path, Remove…), Tabs (Branches / Tags / Workspaces), DataTable with always-visible row actions (A84), Card, Switch, InlinePanel (Add repo), ConfirmDialog, LinearProgress (clone), EmptyState.
- **Screens**:

| Id | Shows | Phone | States |
|---|---|---|---|
| `repos-list` | Top bar: summary ("14 repos · 2.1 GB"), `Fetch all`, `Add repo…`; list with search and host/owner groups, rows (name, last fetched, size) | `list` | default |
| `repos-detail` | Repo pane: header facts (url, cache path with Copy, default branch, size, last fetch), Branches tab with RefsTable (row actions visible: New agent here, New shell here, …; workspace chips), RepoReviewsCard (auto-review switch with reason when disabled) | `detail`, stacked table | default |
| `repos-tabs` | Tags tab and Workspaces tab (desktop Tags, phone Workspaces) | `detail` | tabs |
| `repos-add` | Add repo InlinePanel at top of the list: url field, preview line, `Add`; cloning progress (determinate) | `list` | default, progress |
| `repos-add-error` | Invalid URL field error; clone failed inline Alert | `list` | error |
| `repos-remove` | ConfirmDialog "Remove repo owner/name from the cache?" + busy | dialog | confirm, busy |
| `repos-fetch` | Fetch running (button loading), Fetch all toast with count, fetch failure error toast with Retry | — | loading, success, error |
| `repos-empty` | "No cached repos yet" + `Add repo…`; search no results + Clear | `list` | empty ×2 |

- **Must include**: A15, A21g, A21h, A25, A36, A47, A49, A66, A74, A81, A84.
- **Inventory**: every RefsTable column and action, every fact of the pane, every RepoReviewsCard/RepoSlots control.

---

### T8 · Artifacts: list, viewers, comments

- **File**: `docs/ui/mockups/artifacts.html`
- **Sources**: `features/artifacts/ArtifactsList.tsx`, `ArtifactsActions.tsx`, `ArtifactsPane.tsx` (header, revision select, delete A21x, error), `MarkdownViewer.tsx`, `ImageViewer.tsx`, `TextViewer.tsx`, `ThreadList.tsx`, `CommentPopover.tsx` (A21y), `CommentComposer.tsx`, `ConversationsSection.tsx`, `ArtifactRef.tsx`, `upload.ts`, `artifactsSlice.ts`. Audit notes: `artifacts-wiki-loops.md`.
- **Primitives**: List, ChipButton (kind filter with icons Image/Document/Text), SearchField, drop zone (dashed `.kit-specimen`-like region built from tokens), PaneHeader (`Comment on the whole artifact` primary, `Copy reference`, More actions: Delete…), select (revision), SegmentedControl (Fit / 100%), SplitPane (content ↔ comment margin, vertical), ThreadList as Cards with Disclosure (Resolved), Popover → bottom sheet on phone, ConfirmDialog, LinearProgress (upload).
- **Screens**:

| Id | Shows | Phone | States |
|---|---|---|---|
| `artifacts-list` | Kind chips, search, rows (kind icon, name, rev, open threads, age), drop zone hint, paste hint | `list` | default |
| `artifacts-markdown` | Markdown artifact: header, revision select, viewer with a highlighted anchor (`--color-highlight`), comment margin with threads (open + resolved Disclosure), splitter between | `detail`; margin stacks below behind a "Comments (3)" button | default |
| `artifacts-image` | Image viewer with Fit / 100% segmented control | `detail` | default |
| `artifacts-text` | Text viewer with line numbers | `detail` | default |
| `artifacts-comment-new` | Selection → New comment Popover (focus inside) with composer; phone bottom sheet | bottom sheet | default |
| `artifacts-thread` | Thread with replies, Reply composer, `Resolve` → toast with Undo (reopen) | `detail` | default, undo |
| `artifacts-conversations` | ConversationsSection: agents that read/cited this artifact (Disclosure) | `detail` | default |
| `artifacts-upload` | Uploading progress, upload failed Alert, drop zone active state | `list` | progress, error |
| `artifacts-delete` | ConfirmDialog "Delete artifact design-review.md?" + busy/failed | dialog | confirm, busy, error |
| `artifacts-empty-error` | "No artifacts yet" + `Upload…`; pane ErrorState with Retry (sticky error today) | — | empty, error |

- **Must include**: A21x, A21y, A31, A41, A52, A54, A65, A66, A73, A85, A98 (paste scoped to the list, said in notes), A105.
- **Inventory**: every viewer control, every thread action, every list filter, upload paths (button, drop, paste).

---

### T9 · Wiki

- **File**: `docs/ui/mockups/wiki.html`
- **Sources**: `features/wiki/WikiList.tsx`, `WorkspacePicker.tsx`, `WikiTree.tsx`, `WikiActions.tsx`, `WikiPane.tsx` (modes, phone ModeSwitcher), `WikiPageView.tsx`, `WikiMarkdown.tsx`, `MermaidDiagram.tsx`, `BacklinksPanel.tsx`, `WikiConversations.tsx`, `ProjectTag.tsx` (A22c), `WikiEditor.tsx` (A22b, A22d), `MovePageDialog.tsx` (A22a), `DeletePageDialog.tsx` (A21z), `WikiSearch.tsx` (syntax popover), `WikiGraph.tsx`, `WikiCheck.tsx`, `WikiRef.tsx`, `wikiSlice.ts` (sync, warnings A43). The old app screenshots in `docs/design/wiki/img/` show today's states. Audit notes: `artifacts-wiki-loops.md`.
- **Primitives**: Tree, select (workspace picker, not native), ChipButton with scope icons (Repo, Project, Local, Global), PaneHeader (`Edit` primary, `Graph`, More actions: Move…, Delete…), top bar per navigation.md (`New page` primary, `Search`, `Sync` global only, More actions: Graph, Check), Tabs (Edit / Preview), SplitPane (editor ↔ preview), InlineEditor (project tag), InlinePanel (move), Popover (search syntax; bottom sheet on phone), Dialog (conflict, blocking, with `Keep editing`), ConfirmDialog, Banner (global unreachable, write warnings).
- **Screens**:

| Id | Shows | Phone | States |
|---|---|---|---|
| `wiki-tree` | Workspace picker, scope chips (with stale/unreachable tags), tree with folders and pages, selected page | `list` | default |
| `wiki-page` | Page view: title, scope tag, project tag, Markdown with headings, code, a Mermaid diagram (themed), wiki links; Backlinks panel; Conversations panel | `detail`; panels below | default |
| `wiki-editor` | Editor with SplitPane preview (desktop), Tabs Edit/Preview (phone), Save loading → SaveStatus "Saved", Save disabled reason for a new page without a name | `detail` | editing, saved, disabled-with-reason |
| `wiki-new-page` | New page: path field, scope select, editor | `detail` | default |
| `wiki-conflict` | Edit conflict Dialog: `Keep editing`, `Reload` (drops the draft), `Overwrite` (danger) | dialog | blocking |
| `wiki-discard` | "Discard changes?" ConfirmDialog replacing `window.confirm` (also on section change) | dialog | confirm |
| `wiki-move` | Move InlinePanel under the page header (path field, Move), error case | `detail` | default, error |
| `wiki-delete` | ConfirmDialog "Delete page Setup?" + busy | dialog | confirm, busy |
| `wiki-project` | Project tag InlineEditor (A22c) | `detail` | editing |
| `wiki-search` | Search view: field, scope filter chips, results with snippets (`mark`), syntax Popover open (14 rows as a table); phone: bottom sheet | `detail` | default |
| `wiki-graph` | Graph view: SVG nodes with scope shape + label (not colour only, A91), legend, text alternative list (A97), page filter select | `detail` | default |
| `wiki-check` | Check results (broken links etc.) | `detail` | default |
| `wiki-states` | Global scope unreachable Banner + cached tree; write warning Banner (A43); sync running/failed toast; list loading Skeleton; page load ErrorState with Retry; "No pages in this scope yet" + `New page…` | — | loading, error, empty, banner |

- **Must include**: A21z, A22a–A22d, A26, A27, A39, A43, A66, A73, A76, A90, A91, A97.
- **Inventory**: every top-bar action, every mode, every editor control, every search syntax row, graph controls, check output fields.

---

### T10 · Stats

- **File**: `docs/ui/mockups/stats.html`
- **Sources**: `features/stats/StatsList.tsx`, `StatsPane.tsx`, `SystemCard.tsx`, `UsageCard.tsx`, `ModelsCard.tsx`, `TokenKindsCard.tsx`, `LanguagesCard.tsx`, `ProductivityCard.tsx`, `Meter.tsx`, `StatsBar.tsx`, `format.ts`, `insights.ts`. Audit notes: `settings-stats.md`. Charts and meters use only `--color-accent`, `--status-*` and `--color-*` tokens, and every value is also shown as text.
- **Primitives**: List (windows Today / 7 days / 30 days / All), Card grid, Meter (built from `.progress--thick`), DataTable, Banner (polling failed), Skeleton.
- **Screens**:

| Id | Shows | Phone | States |
|---|---|---|---|
| `stats-overview` | Today: every card with every value (System CPU/RAM/disk/load, Usage totals incl. cost "estimated at API rates" visible, Models table, Token kinds bar with labelled segments, Languages with visible % (A81), Productivity), "Updated 14:02" | `detail`, cards one column, tables stacked | default |
| `stats-window` | 30 days selected (list highlights it), cards with longer ranges | `list` (phone shows the window list) | default |
| `stats-loading` | First load Skeleton cards | `detail` | loading |
| `stats-error` | No data: ErrorState + Retry; with data: warning Banner "Couldn't refresh since 14:02. Retrying." + `Retry now` (A42) | `detail` | error ×2 |
| `stats-empty` | "No usage yet" for a window with no sessions; Models card empty | `detail` | empty |

- **Must include**: A42, A45, A68, A69, A71, A81.
- **Inventory**: every number and label of every card and the status bar (the status bar is in `shell.html`; reference it).

---

### T11 · Settings (1): Repos, Reviews, Forges, Notifications, Workspaces

- **File**: `docs/ui/mockups/settings-1.html`
- **Sources**: `features/settings/SettingsList.tsx`, `SettingsPane.tsx` (groups and rows, autosave), `Row.tsx`, `RepoGroup.tsx`, `ReviewerProfiles.tsx`, `ProfileEditor.tsx` (A21t), `RemoveProfileDialog.tsx` (A21u), `ForgesGroup.tsx` (A21s, hosts, tokens), `ConfigSource.tsx`, `web/BrowserPushRow.tsx`, `web/push.ts`. Audit notes: `settings-stats.md`. Appearance is already in `shell.html#shell-appearance`; the settings list here has Appearance first.
- **Primitives**: List (groups), `.setting` rows with real labels, FormField, Switch, SaveStatus (Saving… → Saved; Couldn't save + Retry), DataTable (`data-stack`), ChipButton with remove (owners, hosts) + Undo toast, InlineEditor (Set token), Pane view (Profile editor, Tabs, sticky footer, dirty guard), ConfirmDialog, EmptyState.
- **Screens**:

| Id | Shows | Phone | States |
|---|---|---|---|
| `settings-repos` | Repos group: every row (owners list with remove + Undo, add owner, paths, defaults), SaveStatus "Saved" on one row | `detail` | saved |
| `settings-reviews` | Reviews group: every row + reviewer profiles table (name, description visible, badges), `Add profile…`, `Reset to defaults` with reason when disabled | `detail` | default, disabled-with-reason |
| `settings-profile-editor` | Profile editor pane view: every field and tab, Mod+Enter hint, sticky footer, dirty state | `detail` | editing |
| `settings-profile-confirm` | Delete profile / Reset profile ConfirmDialogs | dialog | confirm |
| `settings-forges` | Forges: hosts table (host, kind, token state, actions), Set token InlineEditor in a row, Remove token ConfirmDialog trigger, add host InlinePanel; one error shown once (inline only, A38) | `detail` stacked | editing, error |
| `settings-notifications` | Every notification row; web-only browser push row with its permission states and help text in plain words | `detail` | default, web |
| `settings-workspaces` | Workspaces group rows (incl. the web-only note) | `detail` | default |
| `settings-save-failed` | An autosaved switch that failed: reverted + "Couldn't save" + Retry | `detail` | error |
| `settings-loading` | Group loading (Spinner 24 "Loading settings") | `detail` | loading |

- **Must include**: A21s, A21t, A21u, A25, A38, A39, A40, A49, A63, A71, A88, A96, A106, A109.
- **Inventory**: every row label, helper text, config source hint and control in these groups.

---

### T12 · Settings (2): Models, Agent roles, Environments, About

- **File**: `docs/ui/mockups/settings-2.html`
- **Sources**: `features/settings/ModelsGroup.tsx` (A21q, A21r, model roles, restart daemon), `RolesGroup.tsx` (A21w), `RoleEditor.tsx` (A21v), `EnvironmentsGroup.tsx`, `EnvironmentSettingsCard.tsx`, `AddEnvironmentDialog.tsx` + `EnrollmentCode.tsx` (A21n), `RemoveEnvironmentDialog.tsx` (A21o), `CaCard.tsx` (A21p), `AboutGroup.tsx` (version, paths, Copy, Log out on web, Keyboard shortcuts link), `features/stats/ModelsCard.tsx` only if reused. Audit notes: `settings-stats.md`.
- **Primitives**: as T11, plus StatusDot (endpoint/model health with words), InlinePanel (Add/Edit endpoint, Add model), Pane view (Role editor), Dialog (blocking enrolment code with `Copy` and `Done` only), ConfirmDialog (danger for Rotate CA, Remove endpoint).
- **Screens**:

| Id | Shows | Phone | States |
|---|---|---|---|
| `settings-models` | Endpoints table + Models table (stacked on phone, A88), health dots with words, "Model roles" (renamed), `Restart daemon` | `detail` | default |
| `settings-models-edit` | Add/Edit endpoint InlinePanel with field errors; Add model InlinePanel | `detail` | editing, validation |
| `settings-roles` | Agent roles table, `Add role…`, badges | `detail` | default |
| `settings-role-editor` | Role editor pane view, every field, sticky footer | `detail` | editing |
| `settings-roles-confirm` | Remove role / Reset role ConfirmDialogs; Remove endpoint / Remove model confirms | dialog | confirm |
| `settings-environments` | Environments: list with status (online/offline/stale with words), per-env settings card, CA card, `Add environment…` | `detail` | default |
| `settings-env-add` | Add / rotate environment Dialog: form, then the one-time code view (`Copy` → Copied, `Done`; Esc and backdrop ignored, A28) | full-screen form → code dialog | form, code |
| `settings-env-remove` | Remove / cancel environment ConfirmDialog (`Cancel` not "Keep"); Rotate the CA ConfirmDialog in danger style | dialog | confirm |
| `settings-about` | About: version, paths with Copy (button turns "Copied"), Keyboard shortcuts…, web: Log out | `detail` | default, copied |

- **Must include**: A21n–A21r, A21v, A21w, A24, A25, A28, A40, A49, A70, A88, A100, A104, A106, A107, A109.
- **Inventory**: every column, field and action in these groups.

---

### T13 · Dialogs and confirmations catalogue

- **File**: `docs/ui/mockups/dialogs.html`
- **Sources**: [disclosure.md › Mapping every dialog](../../ui/disclosure.md#mapping-every-dialog), [components.md › Dialog and ConfirmDialog](../../ui/components.md#dialog-and-confirmdialog), the 36 dialog files listed in [audit §1.3](../../ui/audit.md#13-dialogs).
- **What**: one page that proves every one of the 36 audit dialogs (A21a–A22j) has a home, and specifies the shared anatomy once.
- **Screens**:

| Id | Shows | Phone | States |
|---|---|---|---|
| `dialogs-confirm` | ConfirmDialog anatomy over a dimmed app: question title, one-sentence body with the irreversible part bold, optional checkbox, `Cancel` (initial focus ring) + danger verb | small dialog, buttons full width | default |
| `dialogs-confirm-busy` | Danger button loading, both disabled, Esc ignored | dialog | busy |
| `dialogs-confirm-failed` | Inline error Alert above the buttons, buttons enabled again | dialog | error |
| `dialogs-blocking` | Blocking Dialog pattern (enrolment code style): no close, `Copy` + `Done` | dialog | blocking |
| `dialogs-drawer` | Drawer anatomy: header with Close, scrollable body, sticky footer; light scrim on compact; dirty close → "Discard changes?" | full screen (Close left, primary right) | default, dirty |
| `dialogs-inline` | InlinePanel and InlineEditor anatomy (one each), with error state | inline | default, error |
| `dialogs-popover` | Popover anatomy; phone bottom sheet | sheet | default |
| `dialogs-map` | Not an app frame: a `.kit-doc` table inside the section listing all 36 ids → pattern → link to the screen that shows it (`agents.html#agents-remove`, …; use the ids fixed in this tasks file). Put this section's table outside `.frame` (no frame) | — | — |

- **Must include**: A21–A31 all.
- **Acceptance extra**: the map lists all 36 ids from audit §1.3 exactly once and every link target id exists in this tasks file.

---

### T14 · Empty, loading and error states catalogue

- **File**: `docs/ui/mockups/states.html`
- **Sources**: [feedback.md](../../ui/feedback.md) (Loading, Errors, Empty states, Disabled states), [audit §1.6](../../ui/audit.md#16-empty-loading-and-error-states), `web/WebRoot.tsx` (auth spinner), `App.tsx:106` (list error).
- **Screens**:

| Id | Shows | Phone | States |
|---|---|---|---|
| `states-empty` | Every empty state from feedback.md's "Required copy" table as EmptyState specimens (heading, sentence, action), in a grid | one column | empty ×11 |
| `states-loading` | ListSkeleton (6 rows, 1 and 2 lines), Spinner 16 and 24 with names, button `loading`, refresh LinearProgress over kept content, determinate progress "Cloning owner/repo… 40 %", long task status text | one column | loading |
| `states-errors` | ErrorState with Details open, field error, form error Alert, error toast, Banner (danger and warning) | one column | error |
| `states-disabled` | DisabledReason under an action group, disabled menu item with reason, composer Send disabled with placeholder, SaveStatus (Saving…, Saved, Couldn't save + Retry) | one column | disabled, save |
| `states-web-loading` | Web root start-up: centred Spinner 24 "Loading Workspaces" (was 40 px) | same | loading |
| `states-nothing-selected` | "Select an agent" / "Select a pull request" detail empties with the section's create action as secondary (wide only) | n/a (phone has no empty detail: say so) | empty |

- **Must include**: A41, A42, A44, A45, A46, A47, A48, A49, A93, A95.

---

### TZ · Delete the old mockups and fix links

- **Files**: delete `docs/design/{artifact-links,desktop-sections,hidden-workspaces,loam-refinery-reviews,ollama-agent,workspace-trees}/mockups.html`; delete the `img/` folder of each of those six **only if** its PNGs are renders of that `mockups.html` (check: open 2–3 PNGs and compare with the mockup; `git log --format=%s -- <img dir>` usually says "mockup renders"). If a folder mixes app screenshots and mockup renders, delete only the renders. Edit every file that links to a deleted file.
- **Known facts (checked by the designer)**: `docs/design/wiki/img/` and `docs/design/wiki/screenshots.md` are **app screenshots** taken with Playwright against Vite (see the first lines of `screenshots.md`), not mockups: keep them. `desktop/docs/*.png` are app screenshots linked from `desktop/README.md`: keep them. `docs/design/ollama-agent/img/cli-*.png` may be terminal renders, not UI mockups: check before deleting.
- **Steps**:
  1. `git grep -n 'mockups.html'` and `git grep -nE 'img/[A-Za-z0-9_-]+\.png'` over the whole repo, including `docs/adrs/`, `docs/tools/`, READMEs and `tasks.md` files. Record every hit in the report.
  2. Delete the files.
  3. For every link to a deleted file: point it at the new page that shows that screen (`docs/ui/mockups/<page>.html#<screen-id>` with the ids in this tasks file; from `docs/adrs/` the relative path is `../ui/mockups/…`), or remove the link and add "(mockup removed in PR 2 of the UI/UX overhaul; see docs/ui/mockups/)" when no screen fits. Keep the non-mockup text of each design folder (README.md, tasks.md, report.md…).
  4. `git grep -n 'mockups.html'` returns only links into `docs/ui/mockups/`; a link checker over Markdown (`for f in $(git ls-files '*.md'); do …` resolving every relative link that ends in `.png` or `.html`) finds no missing target.
- **Acceptance**: the six `mockups.html` gone; no dangling relative link to `.html` or `.png` in the repo (except the new pages not yet merged: list them as "pending T1–T14"); wiki screenshots and `desktop/docs` untouched; report lists every edited link old → new.

---

### TS · Screenshots and gallery

Runs after T1–T14 and TZ are merged into `docs/ui-mockups`.

- **Files**: `docs/ui/mockups/shoot.mjs`, `docs/ui/mockups/README.md`, `docs/ui/mockups/img/*.png`.
- **shoot.mjs**: committed in the repo; Playwright stays installed outside it, so load it with `createRequire`:
  ```js
  import { createRequire } from "node:module";
  const require = createRequire(process.env.PW_DIR + "/package.json"); // PW_DIR=$CLAUDE_JOB_DIR/tmp/pw
  const { chromium } = require("playwright");
  ```
  It finds every `mockups/*.html` except `index.html`, reads each page's `section.screen` ids, and writes `img/<page>-<screen>-<theme>-<width>.png` where `<screen>` is the id without the `<page>-` prefix, `<theme>` is `dark`/`light` and `<width>` is `desktop`/`phone`. Desktop: 1440 × 900, scale 1. Phone: 390 × 844, `deviceScaleFactor: 2`, `isMobile`, `hasTouch`. `page.emulateMedia({ reducedMotion: "reduce" })`. Shots: every screen in dark-desktop, dark-phone, light-desktop, light-phone; plus `shell-wide` in `contrast` and `graphite` for both themes at desktop (`shell-wide-<theme>-<scheme>-desktop.png`). Exits non-zero on any console error, printing it.
- **Size**: PNGs are many; keep phone at scale 2 and run `oxipng`/`pngquant` only if installed (don't install). If the total exceeds 60 MB, drop light-phone shots except for `shell-*` and say so.
- **README.md**: how to view (open `index.html`; toolbar; `?shot=`), how to re-shoot (`PW_DIR=… node docs/ui/mockups/shoot.mjs`), and a gallery: one table per page, a row per screen, columns Dark desktop / Dark phone / Light desktop / Light phone with linked thumbnails (`<img src="img/…" width="240">`), plus the scheme row.
- **Acceptance**: every screen id in every page has its 4 PNGs; README links resolve; the screenshot child looks at every page's dark-desktop and light-phone shots and lists layout defects (clipped text, overlaps, sideways scroll, < 44 px targets) in its report as findings for the page owners.
