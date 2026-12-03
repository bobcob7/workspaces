# 0090. The Agents list gets a selection mode whose bar resumes (one at a time, through a new single-item `resume_agent`) or removes (three at a time, through the existing `remove_entry`) the selected agents, skipping with a reason what an action can't apply to, continuing past failures and offering Retry

- Status: Proposed
- Date: 2026-12-03

## Context

### Problem

Agents are resumed and removed one at a time from the agent pane
(`EntryPane`, `RemoveDialog`). After a run of an orchestrator, or a reboot,
a person may have ten stopped agents to resume or twenty finished ones to
remove, in the desktop app and in Workspace Online, which share the
`desktop/` frontend. How should several agents be selected and acted on at
once, safely, without changing what a single resume or remove does?

### What a solution needs

1. Nothing is removed that the person didn't see listed and confirm; no
   workspace is removed twice; children follow [0044](0044-workspace-trees.md).
2. An action that can't apply to some selected agents says so, per agent,
   before it runs; nothing is dropped silently.
3. One failure doesn't stop the others; failures are reported per agent with
   a way to retry them.
4. Works by mouse, keyboard and touch, on desktop and phone, inside the
   existing filters, tree and hidden switch ([0058](0058-workspace-tree-and-filters.md)).
5. No new backend surface unless the existing commands can't do it.

### Relevant facts

- Resume in the agent pane opens a terminal on `claude attach <session>`
  (or `ws attach --env`), which restarts a stopped session[^attach]; the app
  keeps at most four attach terminals and detaches the oldest beyond that[^max-attached].
- `ws restore [<WORKSPACE>...]` respawns the named stopped agents without a
  terminal; it holds an exclusive lock on `state/.respawn.lock` for the whole
  run, so a second `ws restore` waits for the first[^restore-lock]. It has no
  `--env`. The app's only restore command, `restore_agents`, takes no ids
  and restores every stopped agent[^restore-agents].
- `remove_entry` runs `ws rm [--env=<n>] [--keep-children] -- <id>` (or
  `claude rm` for a bare session, local only) and fails with the first
  item's error[^remove-entry]. `ws rm` takes no machine-wide lock; the only
  exclusive `lifetime` locks are the respawn and continue locks[^locks].
- The Workspace Online `/api/invoke/{command}` route has a 16 MiB body limit
  and no rate limit; the only rate limiter counts failed logins[^online].
- Removing a workspace removes its descendants first, unless
  `--keep-children` makes them top-level ([0044](0044-workspace-trees.md)).
  A cross-environment child whose `scopeParent` is removed is swept by the
  controller about a minute later ([0082](0082-environment-scopes-for-children.md)).
- Git state does not block removal: [0010](0010-unsaved-work-detection.md)
  (detecting unsaved work) was rejected, and [0013](0013-cleanup-ignores-git-state.md)
  removes whatever the git state. The app has no call that reports a
  workspace's uncommitted or unpushed work[^no-git-state].
- `fetchEntries` coalesces: a refresh asked for while one runs starts once
  that one ends[^refresh-queue].

## Decision

We will add a **selection mode** to the Agents list and a **bulk bar** that
resumes or removes the selection.

- **Selecting.** `Select` in the All agents heading (desktop and phone)
  enters the mode; Ctrl/⌘-click or Shift-click on a row also enters it. In
  the mode a row click, Space or Enter toggles the row; Shift-click selects
  the range of rows on screen; `Select all` selects every matching row on
  screen; `Done` or Esc leaves. Every row these add brings its descendants
  (see Children). Rows the person chose on their own stay on screen only:
  a filter change, Show hidden off, a collapse or a refresh drops a
  selected row that is no longer shown, unless an ancestor that is kept
  selected it. Needs input is hidden while selecting (its agents are in the
  tree).
- **Eligibility.** Each action has one pure eligibility function built from
  the single-item guards (`EntryPane`, `remote.ts`). Ineligible agents are
  listed under "Skipped" with their reason before anything runs, and the
  action's button counts only the eligible ones; with none eligible it is
  disabled with a visible reason.
- **Children.** Selecting a row selects its whole subtree: its children,
  their children, and so on, including hidden, filtered-out and collapsed
  ones and those on other environments. Unchecking a row removes it and its
  subtree. Checking or unchecking a child never changes its parent, and a
  parent stays checked when some descendants are unchecked. Select all and
  Shift-click ranges bring descendants too. Retry does not: it selects
  exactly the failed and cancelled agents. Descendants that appear after the
  click are not added. A selected agent stays selected while it is on screen
  or while a selected, kept ancestor holds it, so a hidden child chosen
  through its parent survives Show hidden off; an agent selected on its own
  and then filtered out is dropped, as before. The bar says
  `{N} selected ({M} not shown)` and lists every selected agent in a
  `Selected agents` disclosure, where each can be unchecked.
  Remove passes `keepChildren: false` for an agent whose descendants are all
  selected, as the single dialog does by default; a selected agent with a
  selected, removable ancestor of that kind is removed with it and listed
  under it. For an agent with an unselected descendant it passes
  `keepChildren: true`: its selected descendants go first, and its unselected
  direct children become top-level agents, with their own subtrees under
  them (`ws rm --keep-children` reparents only direct children,
  [0044](0044-workspace-trees.md)). Children on another environment can't be
  kept; the controller sweeps them ([0082](0082-environment-scopes-for-children.md)).
  The confirmation says which: `Kept as top-level: {names}` and
  `{n} unselected children are kept and become top-level agents.` An agent
  starts only after the selected agents under it have settled; a failed child
  does not stop its parent, which is then removed with its children kept.
- **Resume order.** Resume acts on the selected, eligible agents in the
  order children first: every selected descendant before its selected
  ancestor, deepest first; siblings and unrelated roots keep tree order. A
  skipped child doesn't block its parent. Items run one at a time and the run
  goes on past failures, so a failed child doesn't stop its parent; the toast
  then adds `{child} failed before its parent {parent} was resumed`. The bar
  shows the current agent: `Resuming… 2 of 5 · {name}`. Retry re-plans with
  the same order.
- **Confirm.** Remove opens one `ConfirmDialog` that lists what goes, says
  every listed workspace is deleted with anything not pushed and that this
  can't be undone, and lists the deleted paths in a disclosure. There is no
  unsaved-work detection (0010 was rejected). Resume needs no confirmation.
- **Running.** A frontend runner calls the single-item command per agent,
  **resume one at a time** (the respawn lock serializes them anyway, and one
  at a time gives per-agent progress) and **remove three at a time**. It
  continues past failures; `Stop` starts no new item and lets running ones
  finish. Progress shows in the bar and on each row. One toast reports the
  result; failures make it an error toast that stays, with the failed names,
  the reasons under Details, and `Retry`, which resumes the failed ones
  again or reopens the remove confirmation with only them. The list is
  refreshed once when the run ends.
- **Backend.** Remove reuses `remove_entry` unchanged. Resume gets one new
  single-item command, `resume_agent { workspaceId, environment }`, which
  runs `ws restore --json -- <id>` and refuses a remote environment, in
  both transports (Tauri and the Workspace Online dispatcher) and the test
  mock. No bulk command is added.

### Why this option

1. *Safety:* removal only happens after a confirmation that names every
   workspace and descendant, covered children are never removed twice, and
   only agents the person chose, or that came with a chosen parent and are
   listed in the panel, are acted on. The weakness: the warning about
   unpushed work is generic, not measured per workspace.
2. *Nothing silent:* skips are shown before the run and counted in the
   result toast.
3. *Failures:* each item settles on its own; Retry is scoped to failures.
4. *Input:* row click toggles on touch with the whole row as the tap target;
   keyboard uses the tree's existing keys (Space, Enter, Esc), so the
   shortcut table doesn't change.
5. *Backend:* remove needs nothing new. Resume can't loop the existing path
   (four terminals at most) and `restore_agents` can't name agents, so one
   single-item command is the smallest addition; a bulk command would only
   save one `claude agents` listing per agent and would hide per-agent
   progress.

## Alternatives

### A bulk command (`remove_entries`, `restore_agents { ids }`)

One call with every id; `ws rm` and `ws restore` already take several.

**Pros**

- One process and one session listing; `ws restore` holds its lock once.

**Cons**

- `ws_items` returns only the first item's error, so per-agent results need
  a new result type in both transports; progress is all-or-nothing; a long
  call (up to 10 s per respawn) blocks one HTTP request.

### Resume by attaching to each agent

Loop the pane's Resume (`openTerminal` attach).

**Pros**

- No backend change.

**Cons**

- Opens a terminal per agent and detaches all but the last four.

### Detect unsaved work before removing

Probe each repo for uncommitted, unpushed and stashed work.

**Pros**

- A precise warning.

**Cons**

- Contradicts [0013](0013-cleanup-ignores-git-state.md); needs a new
  command on every environment; slow for many workspaces.

## Consequences

- People can resume or remove many agents in one step on desktop and web.
- A single resume and remove behave as before; `remove_entry` is unchanged.
- Bulk remove can keep children: when a subtree is partly deselected, the
  unselected direct children become top-level agents. The confirmation lists
  them, so nothing is kept unseen.
- Decision 4 in [design.md §8](../design/bulk-agent-actions/design.md) (only
  rows on screen are selectable) is reversed for the descendants of a selected agent, because the person asked
  for the subtree. A row chosen on its own is still dropped when it leaves
  the screen.
- Resume and remove runs are ordered by the tree, so a run depends on the
  entries at the moment of planning; a refresh during a run doesn't change
  the plan.
- Conformance: unit tests for eligibility, the plan (covered children) and
  the runner (concurrency limit, partial failure, stop, retry), and
  component tests for keyboard and labels; the Rust tests pin the new
  command's arguments, and `dispatch.rs` checks the command list matches
  `generate_handler!`.
- **Unverified:** three concurrent `ws rm` processes running their removal
  passes at once; checked by the whole-branch verifier with a fake `ws`
  and by hand on a real machine before acceptance.
- **Open:** whether a later ADR adds a per-workspace unsaved-work summary.

## References

[^attach]: `desktop/src-tauri/src/pty.rs`, `TermSpec::Attach` doc comment (commit 10b3060). "`claude attach <session_id>`, which also resumes a stopped session."
[^max-attached]: `desktop/src/features/terminals/terminalsSlice.ts` (commit 10b3060), `export const maxAttached = 4;` and "Keys of attach terminals to close so at most maxAttached stay open."
[^restore-lock]: `internal/lifetime/restore.go` (commit 10b3060), `lockRestore`: "waits for the respawn lock, so that one ws restore or ws restart respawns at a time (ADR 0027)"; `docs/tools/ws-restore.md`: "each holds a lock on `state/.respawn.lock` from before it lists the sessions until its last respawn is done, and another run waits for it".
[^restore-agents]: `desktop/src-tauri/src/commands.rs` (commit 10b3060), `restore_agents`: `ws_items(&state.runner, &["restore"])`.
[^remove-entry]: `desktop/src-tauri/src/commands.rs` (commit 10b3060), `remove_entry`, `rm_args` and `ws_items` ("reports first item error" test).
[^locks]: Measured 2026-12-03 at commit 10b3060: `grep -rn "lockfile.Exclusive" internal --include=*.go` lists in `internal/lifetime/` only `restore.go` (respawn) and `continue.go`; `internal/cli/rm.go` takes none.
[^online]: `desktop/src-tauri/src/online/server.rs` (commit 10b3060): `/api/invoke/{command}` with `DefaultBodyLimit::max(16 * 1024 * 1024)`; `online/auth.rs` `RateLimiter`: "Failed logins per client address in a sliding window."
[^no-git-state]: Measured 2026-12-03 at commit 10b3060: `grep -rniE "unpushed|uncommitted|dirty" desktop/src desktop/src-tauri/src` finds only form "dirty" flags and the static warning text in `RemoveDialog.tsx`.
[^refresh-queue]: `desktop/src/features/agents/agentsSlice.ts` (commit 10b3060), `fetchEntries`: "A change made while this fetch ran may be missing from it: fetch again".
