# 0092. Removed workspaces keep their done steps in their ancestors' rollups, `ws machine progress reset` forgets them, and one `ProgressBar` primitive draws every determinate bar

- Status: Proposed
- Date: 2026-12-06

## Context

### Problem

Two defects in the progress feature of [0077](0077-agent-progress-reporting.md):

1. **The bar is gone.** Since the UI overhaul ([0089](0089-ui-design-system.md), PR #162), an Agents list row shows progress as the text `X/Y` with no bar. `StepProgress` puts a MUI `LinearProgress` with `flex: 1; min-width: 0` into `ListRow`'s `trailing` slot, which is `flex: none` (`desktop/src/ui/List.module.css` `.trailing`), so the bar gets zero width and only the count is left[^measured-ui].
2. **The rollup goes down when a child is removed.** A rollup is computed from the live workspace list only (`machine.ProgressTree`, called by `progressTreeOf` in `internal/cli/machine_progress.go`). An orchestrator with four children of four steps each shows `16/16` when they finish; once it removes one finished child with `ws machine rm` (as the [multi-agent procedure](https://docs.bobcob7.com/doc/procedure-multi-agent-feature-build-Q593wbigCg) tells it to), the rollup becomes `12/12`. Work that was done disappears.

How should a removed workspace count in its ancestors' rollups, how does a person or agent clear that on purpose, and how should the desktop draw progress so every place looks and behaves the same?

### What a solution needs

1. **Done never goes down on removal.** Removing a workspace, by any path (`ws machine rm`, `ws rm`, the desktop, `claude rm` then a later sweep), never lowers an ancestor's `done`, and never lowers its `fraction`.
2. **No double counting** when a workspace with the same id comes back (a remote snapshot that drops out and returns, a restore).
3. **An explicit reset** that clears retained steps on purpose, without letting an agent write a live agent's record ([0077](0077-agent-progress-reporting.md): "an agent writes only its own record").
4. **Old state loads.** Existing `progress.toml`, `result.toml`, `spawn.toml` and `scopes.json` files work unchanged, and an older `ws` still reads what a newer one writes.
5. **One bar everywhere**, following `docs/ui/`: tokens, light/dark and the three schemes, `role="progressbar"` with values and a name, reduced motion, 3:1 non-text contrast.

### Relevant facts

- A child's machine records live under its **root**, `state/<root>/machine/<child>/`, and outlive the child's workspace; only `state/<child>/` is deleted on removal (`internal/workspace/remove.go`; `docs/state.md` row `state/<root>/machine/<child>/`). So a removed child's `progress.toml` and `result.toml` are still on disk while its root lives.
- `spawn.toml` and `result.toml` already carry `ancestors`, nearest first (`machine.Ancestors`, `internal/machine/result.go`). `progress.toml` does not, and a child spawned with a prompt instead of `--role` has no `spawn.toml`.
- Readers ignore unknown TOML keys (`BurntSushi/toml` decode), but `readTOML` refuses `version > FormatVersion` (1) as `ErrNewer`. So adding a key is compatible both ways; bumping the version breaks an older `ws`.
- The scope ledger `CONFIG_DIR/environments/scopes.json` is decoded strictly (`DisallowUnknownFields`, `version` must equal 1; `internal/envscope/ledger.go`), so a new key there breaks an older `ws`. The controller drops a ledger entry in `dropEntry` when its sweep (every minute, `sweepInterval` in `internal/environment/scope.go`) finds the remote child gone, and from then on the child counts nowhere.
- `scope.children` replies are decoded with plain `json.Unmarshal` (`remoteChildrenOf`, `internal/cli/machine_remote.go`): an added result field is ignored by an older caller.
- Progress is drawn in four places today, and two more draw determinate bars of their own[^measured-ui]:

  | Place | File | Today |
  | --- | --- | --- |
  | Agents list / tree row (also the Repos pane, which reuses `EntryRow`) | `desktop/src/features/agents/EntryRow.tsx` → `StepProgress` in `ListRow` `trailing` | text only: the bar has zero width |
  | Children card rows in the detail pane | `desktop/src/features/agents/ChildrenCard.tsx` → `StepProgress` | bar shown (`min-width: 120px`) |
  | Root rollup in the detail pane, with the latest note | `desktop/src/features/agents/RootProgress.tsx` (in `EntryPane.tsx`) → `StepProgress` | bar shown |
  | Run card: a `ws` runner's step budget | `desktop/src/features/agents/RunCard.tsx` | text `step N of M`: a budget, not ADR 0077 progress |
  | Bulk resume/remove bar ([0090](0090-bulk-agent-actions.md)) | `desktop/src/features/agents/BulkBar.tsx` → MUI `LinearProgress` | bar shown, MUI colours and timing |
  | Artifact uploads | `desktop/src/features/artifacts/ArtifactsList.tsx` → MUI `LinearProgress` | bar shown, MUI colours and timing |

  Indeterminate indicators (`AddRepoPanel` cloning, `ReportView` refresh, `Spinner`) are a different pattern and stay as they are. The tray and the Rust model pass `rollup` through without drawing it.
- With the track on `--color-surface-sunken`, `--color-accent-solid` and `--color-danger-solid` reach at least 3.65:1 in every theme × scheme; on `--color-surface-hover` the danger fill is 2.77:1 in dark/default and dark/graphite[^measured-contrast].

## Decision

### D1. Removed workspaces keep their done steps

A **removed workspace** is one with a directory under `state/<root>/machine/` (not `remote/`) whose id is not in the live workspace list. It stays a node of its tree: its parent is the first of its `ancestors` that is a node (live or removed); with none, it is left out.

- **What it keeps: its done steps, as both done and total.** Its own steps contribute `{total: done, done: done}`, where `done` is its `progress.toml` `done`, or, with no record, 1 if its result passed and 0 otherwise (the implicit step of 0077). Its removed descendants do the same, so a removed subtree keeps exactly the steps it finished.
- **A child removed before finishing** keeps its done steps; its undone steps leave the total. A removed agent will never do them, and the usual next move is to respawn a replacement that plans them again, so counting them would block the bar below 100% and double count the plan. With this rule removal never lowers `done` and never lowers `fraction` (`D / (T − undone) ≥ D / T`). The example above stays `16/16`; an unfinished `2/4` child removed from `10/16` gives `10/14`.
- **Same id again: one node per id.** A removed workspace whose id becomes live again is a live node, counted once from its own record; nothing is added twice.
- **Detaching is not removal.** `ws rm --keep-children` makes children top-level: they are live and in another tree, so their steps leave with them. `ws machine rm --keep-children` re-parents them to the caller, inside the same tree, so nothing changes.
- `rollup` gains **`retained`**: how many of its `done` steps come from removed workspaces (`0 ≤ retained ≤ done`). `fraction` stays `done / total` over everything, retained included, and `null` (a null rollup in `ws list`) while `total` is 0.
- `ws machine progress show` lists removed nodes in `tree` with `"removed": true`; `wait`, `children` and `ws list` only see them through the rollups.
- **Where `ancestors` comes from:** `progress.toml` gains `ancestors` (nearest first), written by every `set`, `step` and `reset`; then `result.toml`'s, then `spawn.toml`'s. An old removed child with none of the three is not retained.

### D2. Remote children are retained by the controller

A child on another environment is a root there, so its records vanish with it. The controller keeps a new file, `CONFIG_DIR/environments/retained.json` (its own lock, `retained.lock`; `version: 1`, strict, at most 4096 entries per list):

```json
{"version": 1,
 "seen":     [{"environment": "<env id>", "workspace": "w-1", "done": 3, "seen_at": "2026-12-06T10:00:00Z"}],
 "retained": [{"environment": "<env id>", "workspace": "w-1", "parent": {"environment": "local", "workspace": "orch-1"},
               "done": 3, "removed_at": "2026-12-06T10:05:00Z"}]}
```

- The sweep refreshes `seen` from each kept ledger entry's snapshot rollup (only when `done` changed). When `dropEntry` drops an entry because the child is gone (absent from the snapshot, or its environment unenrolled), the entry moves to `retained` with its last `seen.done`; when it drops one because the **parent** is gone, nothing is retained. Steps done in the last minute before a remote removal can be missed.
- `envscope.Merger` adds each retained entry under its parent as `{total: done, done: done, retained: done}`, unless the same `(environment, workspace)` is in the ledger or a snapshot again (D1's one-node-per-id rule). `ws list` rollups get it through `mergeRollups`, and `scope.children` returns it in a new `retained` array (`[{"environment": "<name>", "workspace", "parent", "done"}]`), which `show`, `wait` and `children` add as removed leaves. Both additions are optional fields: no protocol bump.
- A remote environment's own removed workspaces are handled there by D1, so its snapshot rollups already include them; `envscope.Steps` decodes their `retained`.

### D3. `ws machine progress reset`

```
ws machine progress reset [--own] [--removed]
```

- `--own` sets the caller's `done` to 0 and clears its `note`; `name` and `total` stay. Without a record it does nothing.
- `--removed` forgets every removed workspace below the caller, at any depth, including those under live descendants: each gets `forgotten.toml` (`version = 1`, `forgotten_at`, `by`), and it then contributes nothing. On the controller it also deletes the `retained.json` entries whose parent is the caller or any workspace below it. A caller on a remote environment can't reach the controller's file: its remote-retained steps stay, with a warning.
- **All or nothing.** The reset first works out what it will forget, then does its local writes (the `forgotten.toml` of each removed workspace, `--own`'s `progress.toml`, deleting the caller's own `forgotten.toml`), each recording how to undo itself, and deletes the `retained.json` entries last: that is one atomic file write and the only step that can't be undone cheaply. An error at any step rolls the earlier local writes back, so the failed call changes nothing and a retry reports the same `forgotten` count. If an undo fails too, the error says the reset is partly applied; running it again converges, because every local step repeats safely.
- Neither flag means both. A live descendant's own record is never touched: it belongs to that agent.
- A forgotten workspace counts again only if it writes a newer record (its `progress.toml` `updated_at` or `result.toml` `recorded_at` after `forgotten_at`); `set`, `step` and `reset` on a live workspace delete its own `forgotten.toml`.
- **With `set --total`:** independent. Retained steps never enter the caller's own `total` or `done`, so `set --total` and the `done ≤ total` rule are unchanged; after `reset --own` any `--total` is accepted.
- Output is the `set`/`step` object plus `"reset": {"own": true, "forgotten": 3}` (`forgotten` counts workspaces and remote entries). Errors: `outside_workspace` (2), as for every `ws machine` command; a write that fails is `internal` (1). No new error code.

People and the desktop use the hidden **`ws progress reset [--own] [--removed] [--] <workspace>`**, which does the same for a local workspace as if it ran it; an unknown id is `workspace_not_found` (3). It has no `--env`.

### D4. Formats and compatibility

- `progress.toml`, `result.toml`, `spawn.toml` keep `version = 1`; `progress.toml` only gains the optional `ancestors` key. `forgotten.toml` and `retained.json` are new files that older `ws` never reads. `scopes.json` is unchanged. No migration step: every old file loads, and old removed children that have `ancestors` in a result or spawn record are retained as soon as the new `ws` reads them, so an existing root's rollup can rise once after upgrading. A downgrade ignores the new files, and the rollups fall back to live children.
- Limits: at most 4096 removed workspaces are read per root (in name order, with a warning past that), `ancestors` is cut at 64, and a removed workspace whose files don't parse is skipped with a warning rather than failing the tree.

### D5. One `ProgressBar` primitive

`desktop/src/ui/ProgressBar.tsx` and `ProgressBar.module.css` replace `StepProgress` and the two determinate `LinearProgress` uses (BulkBar, ArtifactsList):

```ts
interface ProgressBarProps {
  readonly label: string;               // accessible name, e.g. "fix-login progress"
  readonly value: number;               // clamped to 0..max
  readonly max: number;                 // nothing rendered unless finite and > 0
  readonly valueText?: string;          // aria-valuetext; default "{value} of {max} steps, {pct}%"
  readonly caption?: string | null;     // visible text beside the bar; default "{value} of {max} steps"; null hides it
  readonly tone?: "accent" | "danger";  // danger for a failing verdict
  readonly size?: "sm" | "md";          // 4px track (rows, cards) or 6px (root summary, bulk bar)
}
```

- Plain elements, no MUI: a `div role="progressbar"` with `aria-label`, `aria-valuemin=0`, `aria-valuemax`, `aria-valuenow`, `aria-valuetext` (which says "failed" for the danger tone), holding a fill drawn with `transform: scaleX()`. The bar is not focusable and not a target; it needs no tap size.
- Tokens only: the track is `--color-surface-sunken`, the fill `--color-accent-solid` or `--color-danger-solid` (both pairs are added to `docs/ui/contrast.mjs`), corners `--radius-xs`, gap `--space-2`, caption `--font-size-2xs` in `--color-text-muted` with tabular numbers, transition `transform var(--duration-base) var(--ease-standard)`. `tokens.css` sets durations to 0 under `prefers-reduced-motion: reduce`, so the bar jumps instead of sliding with no extra code ([motion](../ui/motion.md)).
- **Rows** draw it below the secondary line, across the text column, as the [agents mockup](../ui/mockups/agents.html) shows (`agents-list`), never in `trailing`. `ListRow` gains a `footer?: ReactNode` slot for it.
- The caption is always shown beside the bar, so the value never depends on colour or bar length. `RootProgress` adds "Includes N steps from removed agents" when `rollup.retained > 0`, with a **Forget** button that runs `ws progress reset --removed <id>` through a new desktop command `reset_progress` and confirms with a toast ("Forgot N steps from removed agents"). It shows only for local workspaces; for a remote one the button is disabled with the reason "Only for agents on this machine". No dialog: the action is not destructive to work, only to a count ([feedback](../ui/feedback.md)).
- `RunCard`'s `step N of M` stays text: it is the runner's step budget, which has no end to reach.

Guides followed: [`docs/ui/components.md`](../ui/components.md) (primitives in `desktop/src/ui/`), [`docs/ui/tokens.md`](../ui/tokens.md) and [`docs/ui/tokens.css`](../ui/tokens.css) (`--radius-xs` is for progress bars), [`docs/ui/color-and-theming.md`](../ui/color-and-theming.md) and [`docs/ui/contrast.md`](../ui/contrast.md) (3:1 non-text, measured by `contrast.mjs`), [`docs/ui/motion.md`](../ui/motion.md) (durations, reduced motion), [`docs/ui/accessibility.md`](../ui/accessibility.md), [`docs/ui/feedback.md`](../ui/feedback.md) ("Long task with known progress"), [`docs/ui/terminology.md`](../ui/terminology.md) ("agent", past-tense toasts), [`docs/ui/checklist.md`](../ui/checklist.md), and the [agents mockup](../ui/mockups/agents.html).

### Why this option

- **Done never goes down (1).** Retention is derived from records that removal already leaves behind, so every removal path is covered without a hook in each; only remote children need new state, kept by the one process that sees them go. Weak spot: a remote child's last minute of steps can be missed.
- **No double counting (2).** Nodes are keyed by id, live wins over removed, and a retained remote entry is skipped while its key is live again.
- **Reset (3).** An agent clears only its own record and steps that no live agent owns.
- **Compatibility (4).** Only optional keys and new files; no version bump that an older `ws` would refuse.
- **One bar (5).** A primitive on tokens fixes the zero-width bug by construction (the bar owns its width) and gives the six places one look.

## Alternatives

### High-water mark per workspace

Store the highest `done` and `total` each rollup has ever shown, and print `max(now, stored)`.

**Pros**

- One number per workspace; no tree changes.

**Cons**

- Needs a write on every read (`ws list` runs every few seconds), or a hook in every removal path.
- `total` and `done` drift apart: a lowered plan (`set --total` down) or a respawned child can never lower the stored total, so a bar can stick below 100% forever.
- Can't say which steps are retained, so reset can't be selective.

### Keep the whole planned total of a removed child

Retain `{total, done}` as it was.

**Pros**

- The literal "preserve done and total".

**Cons**

- A child removed at `2/4` and respawned counts its plan twice; the root can't reach 100% without a reset after every respawn, which is the normal recovery in the multi-agent procedure.

### Snapshot the subtree into the parent at removal time

`ws machine rm` adds the removed subtree's rollup to a `retained` field in the parent's `progress.toml`.

**Pros**

- One file, explicit.

**Cons**

- Five removal paths (`ws rm`, `ws machine rm`, desktop, `claude rm` sweeps, remote sweeps) each need the hook, and a missed one loses steps silently.
- Writes another workspace's record, which 0077 forbids.
- Re-adding an id double counts unless the parent also keeps every id.

## Consequences

- An orchestrator's bar ends at 100% after it cleans up its children. `ws machine progress show` shows removed children; agents that want a fresh bar run `reset`.
- `docs/state.md` gains the `forgotten.toml` and `retained.json` rows and `progress.toml`'s `ancestors`; `ws llm machine progress` and the new `ws llm machine progress reset` describe retention and reset; `docs/tools/ws-machine.md` and `docs/tools/ws-list.md` describe `retained` and `removed`.
- `StepProgress` is deleted; `docs/ui/components.md` lists `ProgressBar` and `docs/ui/feedback.md` names it for determinate progress. Review rejects a new `LinearProgress variant="determinate"`.
- How we'll know: Go tests for removal at each depth, re-added ids, forget and resurrect, and old files without `ancestors`; a Vitest test that a row's bar has a non-zero width style and the ARIA values; the screenshot child checks the bar in rows at 1440px and 390px in both themes.
- Unverified: how often remote children are removed within a minute of their last step; how a person reads "Includes N steps from removed agents".

## References

[^measured-ui]: Measured 2026-12-06 on `main` at `0488f50b`: `grep -rn "LinearProgress\|StepProgress\|RootProgress" desktop/src --include=*.tsx`, and read `List.module.css` (`.trailing { flex: none }`) against `StepProgress.module.css` (`.bar { flex: 1; min-width: 0 }`). The zero width follows from the flex rules; it was not measured in a browser.
[^measured-contrast]: Measured 2026-12-06 on `main` at `0488f50b` with a scratch copy of `docs/ui/contrast.mjs` that adds `ui("--color-accent-solid", [...])` and `ui("--color-danger-solid", [...])` on `--color-surface-hover`, `--color-surface-selected` and `--color-surface-sunken`, run as `node c.mjs tokens.css --all` (Node 20.19.2). On sunken the lowest was 3.65 (danger, dark/default and dark/graphite); on hover the danger fill was 2.77 and on selected 2.49 in those two themes.
