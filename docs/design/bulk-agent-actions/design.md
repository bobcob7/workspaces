# Bulk agent actions: design

Resume and remove several agents at once from the Agents list, in the desktop
app and Workspace Online (one `desktop/` frontend). Decision record:
[ADR 0090](../../adrs/0090-bulk-agent-actions.md). Environment facts:
[constraints.md](constraints.md). Work split: [tasks.md](tasks.md).

Line numbers are at commit `10b3060` (main when this was written).

## 1. How single resume and remove work today

### Resume (the pane's `Resume` button)

1. `EntryPane.tsx:217-227` shows `Resume` (`Attach` while live) only for an
   agent with a session (`isAgent`, line 133) that is not a `ws` runner and
   not attached. It is disabled with `actions.attach.reason`
   (`remote.ts:37` `entryActions`: a remote entry whose environment is
   offline gets "{env} is offline" or the environment's offline reason).
2. `attach()` (`EntryPane.tsx:106-112`) dispatches `attachAction(entry)`
   (`undo.ts:7`): `openTerminal` with `{ kind: "attach", sessionId, cwd }`,
   or `{ …, environment, workspaceId }` for a remote one.
3. The terminal runs `claude attach <session>` (local) or
   `ws attach --env=<n> -- <id>` (remote) in a PTY (`pty.rs:130-160`).
   Attaching restarts a stopped session ("which also resumes a stopped
   session", `pty.rs:22`).
4. The app keeps at most `maxAttached = 4` attach terminals
   (`terminalsSlice.ts:40`) and detaches the oldest beyond that. So looping
   this path over N agents opens N terminals and detaches all but four: it
   can't be the bulk path.
5. The toast `Resume` after Stop uses the same path (`undo.ts:35`
   `undoResumeAgent`).
6. Related, not per-agent: `Restore stopped agents` in the top bar
   (`AgentsActions.tsx`) calls `restore_agents` (`commands.rs:508`):
   `ws restore` with no ids, i.e. every stopped agent on this machine.

`ws restore [<WORKSPACE>...]` (`internal/cli/restore.go`) respawns named
stopped agents with `claude respawn`, without a terminal. It takes the
exclusive respawn lock for the whole run (`internal/lifetime/restore.go:76`,
`lockRestore` line 95), lists `claude agents --all` once, respawns one at a
time and waits up to 10 s for each to show a process
(`docs/tools/ws-restore.md`). A running or starting session is left alone
(`state` idle/working/starting, `restored: false`, no error). Per-item errors:
`workspace_not_found`, `workspace_busy`, `session_mismatch`, `claude_failed`.
It has no `--env`.

### Remove (the pane's `Remove…` menu item)

1. `EntryPane.tsx:149` `removable = kind !== "shell" && kind !== "unknown"`;
   the item (lines 252-257) is disabled with "Working…" while busy, else
   `actions.remove.reason` (remote offline).
2. `RemoveDialog.tsx` (ConfirmDialog, danger): title "Remove agent {name}?",
   or "Remove {name} and {n} agent(s) it started?" when it has descendants
   (`descendantsOf`, `status.ts:112`); a tree of what goes; the checkbox
   "Keep the agents it started on this environment; they become top-level"
   (unchecked); the controller-sweep note for children on other
   environments (`sweptWithRemoval`, `status.ts:134`). The body without
   descendants is the static warning "This stops the agent and deletes
   {path}, including uncommitted changes, unpushed commits, and stashes."
   There is **no** unsaved-work detection: [0010](../../adrs/0010-unsaved-work-detection.md)
   was rejected and [0013](../../adrs/0013-cleanup-ignores-git-state.md)
   removes whatever the git state.
3. `removeEntry` thunk (`agentsSlice.ts:157-177`): closes the
   `attach:{session}` terminal, calls
   `api.removeEntry(workspaceId, sessionId, keepChildren, environment)`
   (`api.ts:1789`), selects nothing if the removed entry was open, toasts
   "Removed {name}" (or the error), then `fetchEntries()`. `busy` holds the
   key while it runs (`agentsSlice.ts:302-310`).
4. Transport: Tauri `remove_entry` (`commands.rs:352`, registered in
   `lib.rs:125`) or the Workspace Online dispatcher (`online/dispatch.rs:243`,
   `COMMANDS` line 89, pinned to `generate_handler!` by the test
   `commands_match_generate_handler`, line 1092). Both run
   `ws rm --json [--env=<n>] [--keep-children] -- <id>` (`rm_args`, line 318)
   through `ws_items` (line 289), which fails with the **first** item's
   error ("id: message"), or `claude rm <session>` for a bare session
   (refused on a remote environment, `refuse_remote` line 338).
5. `ws rm` removes descendants first, deepest first (ADR 0044); it takes no
   machine-wide lock (see the ADR's evidence).
6. The test mock answers `remove_entry: () => null`
   (`desktop/test/tauri-mock.js:2084`); `web-mock.js` forwards
   `/api/invoke/<cmd>` to the same handlers.

## 2. Eligibility

Pure functions in `features/agents/selection.ts` (T1). The first matching row
wins, top to bottom. `busy` is true when the key is in `agents.busy` or in a
bulk run that is still queued or running.

### Resume

| # | Condition | Result: disabled reason (exact text) |
|---|---|---|
| 1 | `kind === "shell"` | `A shell can't be resumed` |
| 2 | `kind === "pending"` or `status === "pending"` | `ws is still handing this workspace to its session` |
| 3 | `kind !== "agent"` | `Only agents can be resumed` |
| 4 | `runner === "ws"` | `A ws runner can't be resumed` |
| 5 | `workspaceId === null` | `Not in a workspace; open it and use Resume` |
| 6 | `sessionId === null` | `Has no session to resume` |
| 7 | `environment !== "local"` | `Resuming several agents on {environment} isn't supported yet; open it and use Resume` |
| 8 | `isLive(status)` or `status === "running"` | `Already running` |
| 9 | `status === "unknown"` | `Its session is gone, so it can't be resumed` |
| 10 | `busy` | `Working…` |
| 11 | otherwise (`status === "stopped"`) | allowed |

### Remove

| # | Condition | Result |
|---|---|---|
| 1 | `kind === "shell"` | `A shell is closed from its pane, not removed` |
| 2 | `kind === "unknown"` | `This entry can't be removed here` |
| 3 | `entryActions(entry, env, now).remove` disabled (remote, environment offline) | that reason, or `Not available right now` if empty |
| 4 | `workspaceId === null` and `environment !== "local"` | `Deleting a bare session on {environment} isn't supported` |
| 5 | `workspaceId === null` and `sessionId === null` | `Nothing to remove` |
| 6 | `busy` | `Working…` |
| 7 | otherwise | allowed (agents of every status, `pending`, reviews, loop runs, `ws` runners, hidden) |

Hidden agents are eligible when shown (Show hidden on). A review in flight
is removable today (the single dialog says "its findings are kept"), so it
stays removable.

## 3. Selection model

### State (T1, `features/agents/selectionSlice.ts`, store key `selection`)

```ts
export interface SelectionState {
  readonly active: boolean;              // selection mode is on
  readonly keys: readonly string[];      // selected entry keys, unique, in the order added
  readonly anchor: string | null;        // last toggled key, for Shift-click ranges (Tree keeps its own too)
}
```

`keyToggled`: when `key` is selected it removes `key` and `subtree`, else it
adds them (no duplicates, existing order kept, new keys appended in tree
order); the anchor becomes `key`. The other reducers keep plain key lists; the
caller (Sidebar) expands them with `withDescendants` (§3, Subtree rules).

A new slice, not an `agentsSlice` field, so the selection tasks never edit
`agentsSlice.ts` (owned by single actions). Not persisted.

Reducers: `selectionStarted(keys)`, `selectionEnded()`,
`keyToggled({ key, subtree })` (the caller passes the descendant keys),
`rangeSelected(keys)` (adds), `allSelected(keys)` (replaces),
`selectionCleared()`, `selectionPruned(visibleKeys)`; and
`fetchEntries.fulfilled` drops keys no longer listed.

### Rules

- **Enter the mode:** the `Select` button in the All agents heading (desktop
  and phone); or Ctrl/⌘-click a row (starts with that row); or Shift-click a
  row (starts with the rows from the open row to it).
- **In the mode:** a row click, a tap, Space or Enter toggles the row; it
  does not open the agent. Ctrl/⌘-click toggles. Shift-click selects every
  row on screen between the anchor (last toggled row, else the open row) and
  the clicked row, inclusive. ↑ ↓ Home End ← → move focus and expand or
  collapse as today, without changing the selection or the open agent.
- **Select all** selects every *matching* row on screen in All agents
  (`TreeNode.match`; dimmed context rows are left out but can be toggled one
  by one; it also selects all their descendants, on screen or not). It replaces
  the selection.
- **Clear** empties the selection and stays in the mode. **Done** or **Esc**
  leaves the mode and clears it. Esc does nothing while a dialog or a menu is
  open, or in a text field (the search box keeps its own Esc).
- **What stays selected (R2).** Whenever the rows on screen change (search,
  status or environment filter, Show hidden, collapsing a parent, a refresh
  that drops an entry), a selected key is kept when its row is on screen, or
  when one of its ancestors is selected and itself kept (recursively). Every
  other selected key is dropped (`selectionPruned(retainedKeys(entries, keys,
  visibleKeys))`). So a hidden child chosen through its parent stays with
  Show hidden off; an agent chosen on its own and then filtered out is
  dropped; a hidden child whose selected parent is filtered out is dropped
  with it. Nothing is acted on that the person did not choose or see listed
  in the Selected agents panel (§5).
- **Needs input** is hidden while selecting: its agents are also rows of All
  agents (when they match), and one row per agent keeps ranges unambiguous.
- **Phone:** the same controls; the whole row is the tap target (≥44px).
  No long-press, no modifiers. The bar sits above the bottom navigation.
- **Leaving the Agents section** keeps the selection (it is in the store);
  coming back shows it.

### Subtree rules (R1)

"Descendants" are children, grandchildren and so on by `isChildOf`
(`status.ts`: `parentId` on the same environment, or `scopeParent` for a
cross-environment child, ADR 0082). "Tree order" is the pre-order of
`buildForest(allEntries, { query: "", status: "all", showHidden: true }, null)`:
siblings most recent first, hidden ones included.

- **Toggle** (checkbox, row click, Space or Enter, the panel's checkbox):
  toggling X applies to X and every descendant of X (all levels, hidden,
  filtered out, collapsed, other environments), never to X's ancestors or
  siblings. Checking X adds X and its descendants; unchecking X removes
  them. Checking or unchecking a leaf child affects only that child;
  unchecking a child never unchecks its parent; selecting a child never
  selects its parent.
- **Entering** with Ctrl/⌘-click or Shift-click outside the mode, a
  **Shift-click range** and **Select all**: every row they add brings its
  descendants.
- **Retry** does not expand: it selects exactly the failed and cancelled
  keys.
- A parent row stays checked (never indeterminate) when some descendants are
  unchecked: the person selected it.
- New descendants that appear in a later refresh are not added.
- Pure helpers in `selection.ts`: `treeOrder`, `subtreeKeys`,
  `withDescendants`, `retainedKeys`. Reducers stay free of entries.

### Keyboard map (no new rows in the shortcut table)

| Keys | In selection mode |
|---|---|
| Space / Enter on a focused row | Toggle it |
| ↑ / ↓ / Home / End | Move focus only |
| ← / → | Collapse / expand, or move to parent / first child (focus only) |
| Esc | Leave the mode (row "clear a multi-selection" in `navigation.md` already says so) |
| Tab | Leaves the tree to the heading buttons and the bar |

### Parent and child (ADR 0044)

S = the selected keys, eligible or not.

- **Remove (R5).** For each selected, eligible agent X, top-down in tree order:
  1. If X has a selected, eligible ancestor A whose item has
     `keepChildren: false`, X is **covered** by the top-most such A and is
     removed with it, whatever X's own eligibility (it is not also listed as
     skipped).
  2. Else X is an item. `keepChildren` is `false` when every descendant of X
     is in S, else `true`.
  3. For a `keepChildren: true` item: `included` = X's unselected
     descendants that the controller sweeps anyway (`sweptWithRemoval`:
     cross-environment children can't be kept, ADR 0082); `kept` = X's direct
     children that are not items, not covered and not swept. They become
     top-level agents and their own subtrees stay under them. Grandchildren
     are never reparented: `ws rm --keep-children` makes only the direct
     children top-level (`internal/lifetime/tree.go` `removeKeepingChildren`).
  4. `dependsOn` = the keys of every item that is a descendant of X.
  An ancestor that is not removable (offline, shell) does not cover: the child
  is removed on its own if it is removable. Nothing is removed twice.
- **Resume (R4).** Acts on the selected, eligible agents, in post-order of the
  tree order: every selected descendant before its selected ancestor, deepest
  first; siblings and unrelated roots keep tree order. An ineligible agent is
  skipped with its reason and does not block its parent. Selecting a parent
  now selects its children (R1), so they are resumed too unless unchecked.

### The plan (T1)

```ts
planBulk(action, entries, orderedKeys, contextFor): BulkPlan
// orderedKeys: the selection in tree order; planBulk orders by the tree itself and does not depend on it
// items:   eligible, not covered, in post-order (deepest first). Each has
//            `included`, `keepChildren`, `kept` and `dependsOn` (§3). For resume
//            `included` and `kept` are `[]`, `keepChildren` is `false` and
//            `dependsOn` is `[]`: it runs one at a time
// skipped: ineligible, with the reason from §2
// covered: selected, eligible, removed with `by` (the top-most selected eligible ancestor)
// total:   unique keys in items ∪ included
```

## 4. Bulk runner (T5)

```ts
// features/agents/bulk.ts (pure, no Redux)
export const BULK_CONCURRENCY: Readonly<Record<BulkAction, number>> = { resume: 1, remove: 3 };
export const runBounded = (
  tasks: readonly BulkTask[],
  options: BulkRunOptions,
): Promise<readonly BulkOutcome[]>;
```

- **Order:** a task may name `dependsOn` keys. It starts only after every
  one of them that is a task in the list has settled (done, failed or
  cancelled); among ready tasks, list order; an unknown key is ignored, so
  nothing deadlocks. Resume is serial and runs in the plan's post-order
  (children first). Remove runs up to 3 at once, but a parent starts only
  after the items under it have settled. A failed child does not stop its
  parent.
- **Concurrency:** resume 1 (`ws restore` holds an exclusive respawn lock;
  parallel calls only queue on it, and one at a time gives honest per-item
  progress); remove 3 (no global lock in `ws rm`; three bounds the processes
  on the host and the MQTT operations to an environment).
- **Per item, resume:** `api.resumeAgent(workspaceId, environment)` (new,
  T2). **Per item, remove:** close the `attach:{session}` terminal if any,
  then `api.removeEntry(workspaceId, sessionId, keepChildren, environment)`
  with the item's `keepChildren` (§3); the same steps as `removeEntry` without
  its per-item toast and refresh.
- **Failures:** a task that throws settles `failed` with `toAppError(err)`;
  the others go on. `runBounded` never rejects.
- **Stop (cancellation):** `Stop` sets `stopping`; no queued item starts
  after that (they settle `cancelled`); running ones finish (a `ws rm`
  can't be aborted safely).
- **One run at a time:** `runBulk` refuses to start while a run is
  unfinished (thunk `condition`).
- **After the run:** select nothing if the open agent was removed (directly
  or as an included descendant); one `fetchEntries()`; one toast (below);
  the selection becomes the failed and cancelled keys (mode stays on), or
  the mode ends when everything succeeded.
- **Retry** (toast action, `UndoKind` `retryBulk`, target = run id):
  resume re-plans the failed and cancelled keys against fresh entries and
  runs them with the same children-first order; remove goes to Agents,
  selects exactly those keys (no descendants added) and **reopens the
  confirmation** for them, planned again with the §3 rule, so the order and
  `keepChildren` follow it (a destructive retry is confirmed again). A parent
  already removed is no longer listed, so its kept children are simply
  top-level. A run id
  that is no longer the last run shows the info toast `Nothing to retry`.

### Toasts (exact text)

`n` = planned items; `m` = included descendants (remove); `s` = skipped;
`f` = failed; `c` = cancelled; names = failed names joined with ", " and cut
to fit 100 characters with ` and {k} more`.

| Outcome | Severity | Message | Action |
|---|---|---|---|
| resume, all done | success | `Resumed {n} agent(s)` + `; skipped {s}` if s>0 | — |
| remove, all done | success | `Removed {n} agent(s)` + ` and {m} they started` (`it` when n=1) if m>0, + `; skipped {s}` if s>0 | — |
| stopped, none failed | warning | `Stopped after resuming {done} of {n} agents` / `Stopped after removing {done} of {n} agents` | `Retry` |
| any failed | error (stays) | `Couldn't resume {f} of {n} agents: {names}` / `Couldn't remove {f} of {n} agents: {names}`; `detail` = one line per failure `{name}: {error.message}` | `Retry` |

`agent(s)` means `1 agent` / `2 agents`.

Extra lines in the toast detail (the run's items are in plan order):

| When | Line |
|---|---|
| resume: a child failed and its selected ancestor in the same run was then resumed | `{child} failed before its parent {parent} was resumed` |
| remove: a child failed and its parent was then removed with `keepChildren: true` | `{child} could not be removed and is now a top-level agent` |

One line per such child, after the per-failure lines. Stop cancels every
queued item as before.

## 5. UI

### Selection header (T7, `SelectionHeader.tsx`, in the All agents heading)

| State | Shows |
|---|---|
| Mode off | heading "All agents" + count, and a text button `Select` (accessible name `Select agents`) |
| Mode on | `{k} selected` (a `role="status"` span), `Select all` (hidden when every matching row on screen is selected), `Clear` (hidden when k=0), `Done` |

### The tree (T3, `ui/Tree.tsx`)

New optional props `multiSelect` and `onModifierSelect`. In multi-select the
tree has `aria-multiselectable="true"`; each `treeitem` has
`aria-selected` = checked, and shows a decorative check box
(`aria-hidden="true"`, `CheckIcon` when checked) before the chevron. The row
is the control; there is no second focusable checkbox, so the roving tab
stop stays one per tree.

### The bulk bar (T8, `BulkBar.tsx`, a `region` named `Bulk actions`, sticky at the bottom of the list column)

Shown while the mode is on or a run is unfinished.

| State | Content |
|---|---|
| Nothing selected | `Resume` and `Remove…` disabled, `aria-describedby` → DisabledReason `Select agents to resume or remove them.` |
| Selected | The count line (below), then `Resume {r}` (text button) and `Remove {t}…` (outlined, danger), where r = resume items, t = remove total. A count of 0 disables the button with the DisabledReason `None of the selected agents can be resumed.` / `None of the selected agents can be removed.` Under them, when non-empty, two Disclosures (level `row`, closed): `Can't be resumed` (count) and `Can't be removed` (count), each a list `{name} — {reason}` |
| Running | `Resuming… {settled} of {n} · {name}` (the item being resumed) / `Removing… {settled} of {n}` with a determinate `LinearProgress` (`aria-label` `Bulk progress`), and `Stop` (shows its spinner and is disabled once pressed; queued items then settle `not started`). The action buttons are hidden |

**Count line (R3).** `{N} selected` in the heading as before; when M > 0
selected keys are not on screen, `{N} selected ({M} not shown)`.

**Selected agents panel (R3).** When N > 0 the bar has a Disclosure (level
`row`, closed by default, not a modal) titled `Selected agents` with the
count N. It lists every selected agent in tree order. Each item has a checked
checkbox whose accessible name is the agent's name, muted `under {parent
name}` when it has a parent, and muted `not shown` when its row is not on
screen. Unchecking applies the subtree rule (§3): it removes the agent and
its descendants. Each item is at least 44px tall on a phone; the list
scrolls inside the bar's maximum height.

**Row hint (R3).** A checked row with m ≥ 1 descendants shows muted text
under its title: `{m} children selected` (`1 child selected`) when every
descendant is selected, else `{k} of {m} children selected`. "Children"
counts all descendants. The same text is part of the row checkbox's
accessible description, so a screen reader says "Select fix-login, checkbox,
checked, 3 children selected".

Rows (T8, `EntryRow` prop `bulkStatus`): `running` → 16px `Spinner`
labelled `Resuming {name}` / `Removing {name}`; `failed` → `Tag` tone
`danger` `failed`; `cancelled` → `Tag` `not started`; others show nothing.
The reasons are in the error toast's Details, not repeated inline (feedback
rule A38).

### Remove confirmation (T6, `BulkRemoveDialog.tsx`, `ConfirmDialog` tone `danger`)

- Title: one item, nothing included: `Remove agent {name}?`; one item with
  m included: `Remove {name} and {m} agent(s) it started?`; several, none
  included: `Remove {n} agents?`; several with m: `Remove {n} agents and {m} they started?`
- Confirm label: `Remove` when total is 1, else `Remove {total} agents`.
  The count is the number of agents that go (items, their `included`,
  covered ones); kept children are not counted.
  Initial focus `Cancel` (ConfirmDialog default).
- Body, in order:
  1. `<ul aria-label="Removed">`: each item `<b>{name}</b>` and a muted
     `{repos} · {status}` (`review · its findings are kept` for a review),
     its included descendants indented by depth with `ArrowReturnIcon`.
     For an item with `kept` children, under it: `Kept as top-level: {names,
     comma separated}`. After the list, when any item keeps children, the
     summary `{n} unselected children are kept and become top-level agents.`
     (`1 unselected child is kept and becomes a top-level agent.`).
  2. `Their agents are stopped and deleted, and their workspaces removed with
     anything not pushed: uncommitted changes, unpushed commits and stashes.`
     followed by `<strong>This can't be undone.</strong>`
  3. If any item or included entry has no workspace: `Sessions outside a
     workspace are deleted; their transcripts stay available to resume in Claude
     Code.`
  4. A Disclosure (level `row`, closed, id `bulk-remove-paths`) `Workspaces
     deleted` with count w: `<ul aria-label="Workspaces deleted">` of each path
     (`{environment}: {path}` for a remote one), monospace.
  5. If any included entry is on another environment than its root: `Workspaces
     on other environments ({envs}) are removed by the controller about a minute
     after their parent, once their environment is online.`
  6. If skipped: `{s} selected agent(s) won't be removed:` and `<ul
     aria-label="Not removed">` of `{name} — {reason}`.
- Confirm starts the run and closes at once; progress is in the bar.

The "aggregate unsaved-work warning with expandable detail" is items 2 and 4:
a generic warning for every workspace plus the list of what is deleted,
because nothing measures unsaved work (decision 1).

## 6. Backend decision

| Action | Path | New? |
|---|---|---|
| Remove | existing `remove_entry`, once per planned root, 3 at a time | No change |
| Resume | new `resume_agent { workspaceId: string, environment?: string }` → `Resumed { id, restored, state }`, runs `ws restore --json -- <id>`; refuses a remote environment (`local_only`) and a blank id (`bad_args`) | Yes: Tauri command, Workspace Online dispatcher, `COMMANDS`, `lib.rs`, `api.ts`, `fakeApi`, `tauri-mock.js` |

Evidence (also in ADR 0090): the attach path is capped at four terminals;
`restore_agents` can't name agents; `ws rm` has no global lock; the web
`/api/invoke` route has no rate limit (only failed logins are limited); the
list refresh coalesces, and the runner refreshes once at the end. A bulk
command would save one `claude agents` listing per agent but needs a new
per-item result type in both transports (`ws_items` keeps only the first
error) and loses per-item progress. `restore_agents` and `remove_entry` keep
their behaviour.

## 7. Mockups

New screens in `docs/ui/mockups/agents.html` (T4): `agents-select`,
`agents-select-reasons`, `agents-bulk-remove`, `agents-bulk-progress`,
`agents-bulk-failed`. The children follow-up (T13a) adds
`agents-select-children` (a parent checked with its children, one unchecked:
`2 of 3 children selected`), `agents-select-not-shown` (`(1 not shown)` and
the open `Selected agents` panel), `agents-bulk-remove-kept` (`Kept as
top-level: …`) and `agents-bulk-resume-order` (`Resuming… 2 of 4 · {name}`,
children first). Committed renders:
[agents-select-dark-desktop](../../ui/mockups/img/agents-select-dark-desktop.png),
[agents-select-dark-phone](../../ui/mockups/img/agents-select-dark-phone.png),
[agents-bulk-remove-light-desktop](../../ui/mockups/img/agents-bulk-remove-light-desktop.png),
[agents-bulk-failed-dark-phone](../../ui/mockups/img/agents-bulk-failed-dark-phone.png).

## 8. Decisions to review

1. **No unsaved-work detection.** ADR 0010 was rejected and 0013 says
   removal ignores git state; the app can't see uncommitted or unpushed
   work. The confirmation gives the generic warning for every workspace and
   lists every deleted path. A precise check would need a new command on
   every environment and a new ADR.
2. **Bulk remove keeps the children the person did not select.** A root
   whose descendants are all selected is removed with them
   (`keepChildren: false`). A root with an unselected descendant is removed
   with `keepChildren: true`, and the confirmation names the children that
   become top-level. There is still no "keep children" checkbox in the bulk
   dialog: the selection decides.
3. **Bulk resume is local only.** `ws restore` has no `--env`; remote agents
   are skipped with a reason and resumed from their pane (attach).
4. **Selecting a row selects its subtree** (reverses "only rows on screen are
   selectable" for descendants). A row chosen on its own is still dropped
   when it leaves the screen; a descendant chosen through a kept ancestor
   stays, and the Selected agents panel lists it with `not shown`. Nothing
   is acted on without being listed.
5. **Needs input is hidden in selection mode,** so each agent is one row.
6. **Concurrency 1 for resume, 3 for remove,** not configurable.
7. **Retry of a remove reopens the confirmation;** a resume retries at once.
8. **Stop doesn't abort running items;** queued ones are reported `not started`.
9. **No new keyboard shortcuts** (no Mod+A, no Shift+arrows); everything
   is reachable with Space, Enter, Esc and Tab, so the shortcut table and its
   pinned test don't change.
10. **A review in flight, a loop run and a `ws` runner are removable** in
    bulk, as they are one at a time.
11. **Shift/Ctrl/⌘-click outside the mode enters it.** A plain click still
    opens the agent.
12. **The mock's `remove_entry` stays a no-op;** removed rows stay in mock
    screenshots after a run (the mock has no stopped agents either, so Resume
    shows its "Already running" reasons there).
