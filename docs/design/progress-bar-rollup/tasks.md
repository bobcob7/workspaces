# progress-bar-rollup: tasks

Design: [ADR 0092](../../adrs/0092-progress-bar-primitive-and-retained-rollups.md).
Environment, commands, pinned values and limits: **[constraints.md](constraints.md)**
(every task reads it first). Branch base: `feat/progress-bar-rollup`.

Rules for every task:

- Write the listed tests **first** and see them fail, then implement. Before
  reporting, mutate each new test's target on a scratch copy (flip a
  comparison, drop a line) and confirm a test fails; report survivors.
- Commit and push after each file. No `Co-Authored-By` trailer.
- Run heavy checks one at a time (`go test -p 2`, `npx vitest run --maxWorkers=2 --testTimeout=60000`).
- Never wait on a permission prompt; list refused or unrunnable commands
  under `## Not run here` and record `PASS` if everything that could run passed.
- Never wait with a loop on `pgrep -f <pattern>`. Before `ws machine result`,
  make sure no background job of yours is still running.

## Order and parallelism

| Task | Side | Depends on | Parallel with | Size |
| --- | --- | --- | --- | --- |
| T1 Removed workspaces in the progress tree | Go (`internal/machine`) | — | T3 ∥ T5 | small (2 files + 1 test file, and a one-line caller fix) |
| T2 CLI: retained rollups, `reset`, docs | Go (`internal/cli`, docs) | T1 | T3, T5 | normal |
| T3 Controller keeps removed remote children | Go (`internal/envscope`, `internal/environment`, `internal/envproto`) | — | T1 ∥ T5, T2 | normal |
| T4 CLI: remote retained steps | Go (`internal/cli`) | T2, T3 | T6 | normal |
| T5 `ProgressBar` primitive everywhere | Frontend (`desktop/src`, `docs/ui`) | — | T1 ∥ T3, T2, T4 | normal |
| T6 Desktop "Forget" action | Desktop Rust (`desktop/src-tauri`) + frontend + mock | T2, T5 | T4 | normal |

Waves: **T1 ∥ T3 ∥ T5**, then **T2**, then **T4 ∥ T6**. The file sets of
tasks in one wave are disjoint.

---

## T1 — Removed workspaces in the progress tree

- **Side:** Go only, package `internal/machine`. **Size:** small.
- **Depends on:** nothing. **Parallel:** T3, T5.
- **Read:** [constraints.md](constraints.md); ADR 0092 D1 and D4;
  `internal/machine/progress.go`, `internal/machine/store.go`,
  `internal/machine/result.go` (`Spawn`, `Result`, `Record.Outcome`, `Ancestors`).
- **Files:** `internal/machine/progress.go`, `internal/machine/store.go`,
  `internal/machine/progress_test.go`; one-argument fix in `internal/cli/machine_progress.go` (`ProgressTree(..., nil)`).

### Changes

```go
// progress.go
type Progress struct {
	// … existing fields unchanged …
	// Ancestors is the workspace's parent, its parent, … up to its root,
	// written by set, step and reset (ADR 0092). Optional: old records lack it.
	Ancestors []string `toml:"ancestors,omitempty"`
}

const (
	forgottenFile = "forgotten.toml"
	MaxRemoved    = 4096 // removed workspaces read per root
	MaxAncestors  = 64
)

// Forgotten is forgotten.toml: a removed workspace that reset dropped (ADR 0092 D3).
type Forgotten struct {
	Version     int       `toml:"version"`
	ForgottenAt time.Time `toml:"forgotten_at"`
	By          string    `toml:"by"`
}
func (f *Forgotten) fileVersion() int { return f.Version }

// WriteForgotten writes child's forgotten.toml with Version = FormatVersion.
func (s *Store) WriteForgotten(root, child string, f *Forgotten) error
// RemoveForgotten deletes child's forgotten.toml; a missing file is nil.
func (s *Store) RemoveForgotten(root, child string) error

// Removed is a workspace that is gone from the list but whose records remain
// under its root's machine directory.
type Removed struct {
	ID        string
	Ancestors []string  // nearest first, at most MaxAncestors
	Progress  *Progress // nil without progress.toml
	Outcome   Outcome   // "" without result.toml
	Forgotten bool
}

// Steps is what r keeps in its ancestors' rollups: its done steps as both
// total and done, all retained; none when Forgotten. Done is Progress.Done,
// or with no record 1 when Outcome is OutcomePass and 0 otherwise.
func (r *Removed) Steps() Rollup

// RemovedUnder reads every directory under <state>/<root>/machine/ except
// "remote" and names starting with "." whose id is not in live, in name
// order, at most MaxRemoved (truncated reports more). A directory whose
// files don't parse, or whose progress fails Check, is in skipped instead.
// Ancestors come from progress.toml, else result.toml, else spawn.toml, cut
// to MaxAncestors; an entry with none is in skipped. Forgotten is true when
// forgotten.toml exists and its ForgottenAt is not before both the progress
// UpdatedAt and the result RecordedAt (zero when missing). A missing machine
// directory is no error.
func (s *Store) RemovedUnder(root string, live map[string]bool) (removed []Removed, skipped []string, truncated bool, err error)

type Rollup struct {
	Total    int
	Done     int
	Retained int // the part of Done that removed workspaces keep (ADR 0092)
}
// Add: Total and Done as today (saturating through envscope.Steps.Add), and
// Retained = min(r.Retained+o.Retained, sum.Done). Compute Retained here;
// don't rely on a Retained field in envscope.Steps (T3 adds one in parallel).

type ProgressNode struct {
	// … existing fields …
	Removed bool
}

// ProgressTree gains removed: each becomes a node whose parent is the first
// of its Ancestors that is a node (an id in list, or another removed id); one
// with no such ancestor is left out. A removed node's own rollup is
// r.Steps(); its children add up as today. An id in list is never also a
// removed node (live wins). Cycles end as today (seen set).
func ProgressTree(list []workspace.Workspace, id string, progress map[string]*Progress,
	outcomes map[string]Outcome, removed []Removed) *ProgressNode
```

Fix the existing callers of `ProgressTree` in `internal/cli` only by passing
`nil` for `removed` (one line each, in `machine_progress.go`); T2 wires it.
`AddRemote` keeps working; it now also adds `Retained` through `Add`.

### Tests (write first, in `progress_test.go`)

1. `TestRemoved_Steps`: record `{Total:4, Done:4}` → `{4,4,4}`; `{Total:4, Done:2}` → `{2,2,2}`; no record + pass → `{1,1,1}`; no record + fail → `{0,0,0}`; Forgotten → `{0,0,0}`.
2. `TestStore_RemovedUnder`: with a temp state dir, records for `a` (live), `b` (progress + result), `c` (only spawn with ancestors), `d` (progress with bad TOML), `e` (no ancestors anywhere), and `remote/` and `.tmp/` dirs: returns `b`, `c`; skipped `d`, `e`; `remote` and `.tmp` ignored; ancestors priority progress > result > spawn; forgotten.toml newer than both records → `Forgotten`, older than the progress `updated_at` → not; 65 ancestors cut to 64; `MaxRemoved+1` dirs → `truncated` (use a smaller loop by temporarily testing the cut through a helper, or create 4097 empty-ish dirs; both fine).
3. `TestProgressTree_removed`: the ADR example: root `o` with live `c1..c3` and removed `c4`, each `{4,4}` → root rollup `{16,16,4}` (the same `{16,16}` as with `c4` live); with every child at `{Total:4, Done:2}` the live tree is `{16,8,0}` and after `c4` is removed it is `{14,8,2}` (done unchanged, fraction 8/14 not lower than 8/16); removed grandchild under a removed child attaches to it; removed child whose nearest ancestor is missing but the next is live attaches to the next; an id both live and removed counts once; removed node with no known ancestor is left out; `Removed` set on removed nodes only.
4. `TestRollup_Add_retained`: retained sums and stays `<= Done` at saturation.

### Acceptance

- `go test -count=1 ./internal/machine` passes; old tests unchanged except the new `ProgressTree` argument.
- No change to `FormatVersion`; a `progress.toml` without `ancestors` still reads.

### Verify

```
go build ./...
go test -count=1 ./internal/machine
go test -count=1 -run 'Progress' ./internal/cli
make lint
```

---

## T2 — CLI: retained rollups, `ws machine progress reset`, `ws progress reset`, docs

- **Side:** Go (`internal/cli`) and docs. **Size:** normal.
- **Depends on:** T1. **Parallel:** T3, T5 (disjoint files).
- **Read:** [constraints.md](constraints.md); ADR 0092 D1, D3, D4;
  `internal/cli/machine_progress.go`, `internal/cli/list.go` (`listedWorkspaces`,
  `workspaceProgress`), `internal/cli/hide.go` (person-command pattern),
  `internal/cli/app.go` (command registration, lines ~290-320),
  `internal/cli/guides/ws-machine-progress*.md`.
- **Files:**
  - `internal/cli/machine_progress.go`, `internal/cli/machine_progress_test.go`
  - `internal/cli/progress_reset.go` (new), `internal/cli/progress_reset_test.go` (new)
  - `internal/cli/list.go` (only `listedWorkspaces`/`workspaceProgress`)
  - `internal/cli/app.go` (register `a.newProgressCmd()` next to `a.newMachineCmd()` on line ~317)
  - `internal/cli/llm.go` (topic `"machine progress reset"` after `"machine progress show"`), `internal/cli/llm_test.go`
  - `internal/cli/guides/ws-machine-progress.md`, `ws-machine-progress-show.md`, `ws-machine-progress-set.md`, `ws-machine-progress-step.md`, `ws-machine-progress-reset.md` (new), `ws-machine.md` (synopsis `[set | step | show | reset]`), `ws.md` (add the `ws llm machine progress reset` line after line 233)
  - `docs/tools/ws-machine.md` (synopsis, `## ws machine progress` section, errors table row), `docs/tools/ws-list.md` (line 184), `docs/state.md` (machine row)

### Changes

1. **Wiring.** `progressTreeOf` becomes a method and takes the removed list:

   ```go
   // removedUnder is machine.RemovedUnder for root, with every id in list as
   // live; skipped ids and truncation become warnings (a.warnOnce).
   func (a *App) removedUnder(store *machine.Store, root string, list []workspace.Workspace) []machine.Removed
   func progressTreeOf(store *machine.Store, root string, list []workspace.Workspace, id string, removed []machine.Removed) (*machine.ProgressNode, error)
   ```

   `callerProgress`, `childProgress` and `workspaceProgress` call `removedUnder`
   once per root; `listedWorkspaces` keeps a `map[string][]machine.Removed` per
   root so `ws list` reads each root's directory once. A `RemovedUnder` error
   is a warning and an empty list, never a failed command.
2. **JSON.** `rollupJSON` gains `Retained int \`json:"retained"\``; `rollupInfo`
   copies it. `progressNodeJSON` gains `Removed bool \`json:"removed"\``.
   Example `ws machine progress show` node for a removed child:
   `{"id":"c4-…","progress":{"name":"t4","total":4,"done":4,"note":null,"updated_at":"…"},"rollup":{"total":4,"done":4,"fraction":1,"retained":4},"removed":true,"children":[]}`.
3. **Ancestors on write.** `updateProgress` sets `p.Ancestors = machine.Ancestors(list, caller)` (cut to `machine.MaxAncestors`) and calls `store.RemoveForgotten(root, caller)`.
4. **Reset.** New file `progress_reset.go`:

   ```go
   type progressResetJSON struct {
   	progressUpdateJSON
   	Reset progressResetInfo `json:"reset"`
   }
   type progressResetInfo struct {
   	Own       bool `json:"own"`       // the caller's own record was reset
   	Forgotten int  `json:"forgotten"` // removed workspaces (and, from T4, remote entries) forgotten
   }
   func (a *App) newMachineProgressResetCmd() *cobra.Command // "reset [--own] [--removed]", Args: noArgs
   func (a *App) newProgressCmd() *cobra.Command             // hidden "progress", one subcommand:
   func (a *App) newProgressResetCmd() *cobra.Command        // "reset [--own] [--removed] [--] <workspace>", cobra.ExactArgs(1)
   // resetProgress does the work for id under root: --own sets Done=0 and
   // Note="" (name, total kept; ancestors refreshed; UpdatedAt now) when a
   // record exists; --removed writes forgotten.toml (ForgottenAt now, By id)
   // for every node with Removed in id's tree that isn't Forgotten yet. Neither
   // flag means both. Then it prints progressResetJSON for id.
   func (a *App) resetProgress(ctx context.Context, id, root string, own, removed bool) error
   ```

   `ws machine progress reset` uses `a.caller()` and `machine.Root`; `ws progress reset <workspace>` uses `a.workspaces.Find(arg)` (errors through `domainError`, so an unknown id is `workspace_not_found`, exit 3) and always prints JSON. Register `newMachineProgressResetCmd` in `newMachineProgressCmd`. Leave a comment `// T4: forget remote retained entries here` in the `removed` branch.
5. **Docs.** `ws-machine-progress-reset.md`: heading, synopsis, what each flag does, "neither means both", that a live descendant's record is never touched, interaction with `set --total`, the JSON example `{"id":"orch-1a2b3c4d","progress":{…"done":0…},"rollup":{"total":4,"done":0,"fraction":0,"retained":0},"reset":{"own":true,"forgotten":2},"warnings":[]}`, `## Exit codes` (`outside_workspace` 2; `usage` 2 for an argument), `## Examples`. In `ws-machine-progress.md` add to Rules: "A removed workspace keeps its done steps in your rollup, as done and total; its undone steps leave the total. `retained` says how many. `reset --removed` forgets them." and list `reset` under Subcommands. `show` guide: `removed` nodes. `set`/`step` JSON examples gain `"retained": 0`. Mirror the same in `docs/tools/ws-machine.md`; `docs/tools/ws-list.md` line 184 becomes `{"total", "done", "fraction", "retained"}`; `docs/state.md` machine row adds `progress.toml`'s `ancestors` and `forgotten.toml` (`version`, `forgotten_at`, `by`; written by `reset --removed`, deleted by the workspace's own `set`/`step`/`reset`).

### Tests (write first)

- `machine_progress_test.go`: after a child with `{4,4}` is removed from the fake list (records kept), the caller's `show` rollup is unchanged and the child appears with `"removed": true`; `set` writes `ancestors`; `set` deletes an existing `forgotten.toml`.
- `progress_reset_test.go`: `reset` with no flags zeroes own `done` and forgets removed children (rollup drops by their retained steps, `reset.forgotten` counts them); `--own` leaves removed children; `--removed` leaves own `done`; a live child's `progress.toml` is byte-identical after the parent's reset; `reset` twice forgets nothing the second time; a forgotten child that writes a newer record counts again; `ws progress reset <unknown>` exits 3 with `workspace_not_found`; `ws progress reset <id>` acts on that workspace.
- `llm_test.go`: `assert.Contains(t, progress, "removed")` in the `machine progress` guide block (line ~205).

### Acceptance

- `ws machine progress set/step/show/reset`, `wait`, `children` and `ws list --json` all show `retained`; no new error code; `TestGuideTopics` passes.

### Verify

```
go build ./...
go test -count=1 -run 'Progress|LLM|Guide|List|Wait|Children|Result' ./internal/cli
go test -count=1 ./internal/machine
make lint
go build -o bin/ws ./cmd/ws && ./bin/ws llm machine progress reset | head -20
```

---

## T3 — The controller keeps removed remote children

- **Side:** Go (`internal/envscope`, `internal/environment`, `internal/envproto`). **Size:** normal.
- **Depends on:** nothing (concepts from ADR 0092 D2). **Parallel:** T1, T5, T2.
- **Read:** [constraints.md](constraints.md) (limits section); ADR 0092 D2;
  `internal/envscope/ledger.go` (locking and strict decode pattern),
  `internal/envscope/file.go` (`decodeStrict`), `internal/envscope/rollup.go`,
  `internal/environment/scope.go` lines 380-470 and 500-620, `internal/envproto/scope.go` lines 100-160.
- **Files:** `internal/envscope/retained.go` (new), `internal/envscope/retained_test.go` (new),
  `internal/envscope/rollup.go`, `internal/envscope/rollup_test.go`,
  `internal/envproto/scope.go`, `internal/environment/scope.go`, `internal/environment/scope_test.go`,
  and the `Controller` constructor where `ledger` is set (find it with `grep -n "ledger:" internal/environment/*.go`).

### Changes

```go
// envscope/rollup.go
type Steps struct {
	Total    int `json:"total"`
	Done     int `json:"done"`
	Retained int `json:"retained,omitempty"` // ADR 0092; 0 from an older ws
}
// Add: Retained = min(s.Retained+o.Retained, Done after saturation).
// Valid: 0 <= Retained <= Done <= Total <= MaxRollupSteps.

// WithRetained adds entries as leaf children of their parents in Below and
// Of, each as Steps{Total: Done, Done: Done, Retained: Done}, except one whose
// (Environment, Workspace) is listed or is a ledger entry (live wins).
func (m *Merger) WithRetained(entries []RetainedEntry) *Merger

// envscope/retained.go: CONFIG_DIR/environments/retained.json, lock retained.lock.
type Seen struct {
	Environment string    `json:"environment"`
	Workspace   string    `json:"workspace"`
	Done        int       `json:"done"`
	SeenAt      time.Time `json:"seen_at"`
}
type RetainedEntry struct {
	Environment string    `json:"environment"`
	Workspace   string    `json:"workspace"`
	Parent      Parent    `json:"parent"`
	Done        int       `json:"done"`
	RemovedAt   time.Time `json:"removed_at"`
}
type RetainedStore struct{ path, lock string }
func NewRetainedStore(environmentsDir string) *RetainedStore
// Load reads the file: missing is empty; over 1 MiB, a bad entry, or more
// than MaxLedgerEntries in a list is ErrInvalid; a version other than 1 is
// ErrRetainedVersion (callers warn and treat it as empty; nothing rewrites it).
func (r *RetainedStore) Load() (seen []Seen, retained []RetainedEntry, err error)
// See records done for a live remote child; no write when done is unchanged.
func (r *RetainedStore) See(ctx context.Context, env, ws string, done int, at time.Time) error
// Drop removes ws's Seen; when retain, parent != nil and its last Done > 0,
// it adds (or replaces) a RetainedEntry.
func (r *RetainedStore) Drop(ctx context.Context, env, ws string, parent *Parent, retain bool, at time.Time) error
// Forget deletes every RetainedEntry whose Parent is (parentEnv, w) for w in
// parents, and returns how many.
func (r *RetainedStore) Forget(ctx context.Context, parentEnv string, parents []string) (int, error)
```

File shape (ADR 0092 D2): `{"version":1,"seen":[…],"retained":[…]}`. Write
through a temp file and rename (as `Ledger.write`), mode 0o600.

```go
// envproto/scope.go
type ScopeRollup struct {
	Total    int `json:"total"`
	Done     int `json:"done"`
	Retained int `json:"retained,omitempty"`
}
type ScopeChildrenResult struct {
	Children []ScopeChild    `json:"children"`
	Retained []ScopeRetained `json:"retained,omitempty"`
}
// ScopeRetained is a removed cross-environment child whose done steps its parent keeps (ADR 0092).
type ScopeRetained struct {
	Environment string `json:"environment"` // name
	Workspace   string `json:"workspace"`
	Parent      string `json:"parent"`
	Done        int    `json:"done"`
}
```

`environment/scope.go`:

- `Controller` gets `retained *envscope.RetainedStore`, built from the same environments directory as the ledger.
- `sweepEntry`: when it keeps an entry (the final `!gone` return), call `c.seeEntry(ctx, e)`: find `e.Workspace` in `c.listedWorkspaces(&rec)` and `c.retained.See(…, base.Done, now)`; log and continue on error.
- `dropEntry(ctx, e, retain bool)`: when `retain`, first `c.seeEntry` if the snapshot still lists it, then `c.retained.Drop(ctx, e.Environment, e.Workspace, e.Parent, retain, now)`, then remove the ledger entry as today. Call sites: unknown or unenrolled environment → `true`; `absentFromSnapshot` → `true`; after the parent-gone `forward(...OpWorkspaceRm...)` → `false`; line ~523 (after a caller's `scope.child` `rm`) → `true` with `Parent: &envscope.Parent{Environment: caller, Workspace: a.Parent}`.
- `rollupMerger`: load `c.retained` (warn and use none on error) and return `NewMerger(...).WithRetained(retained)`. `rollupOf` copies `Retained` into `ScopeRollup`.
- `scopeChildren`: append each `RetainedEntry` whose `Parent.Environment == caller` and parent workspace is in `parents`, and that is not live in the ledger, to `Retained` (name from `c.store.ByID`; skip unknown environments).

### Tests (write first)

- `retained_test.go`: load missing → empty; round trip; `See` twice with the same done writes once (compare file mtime or content); `Drop` with retain moves Seen to Retained, without retain or with done 0 doesn't; `Forget` counts and deletes only matching parents; version 2 → `ErrRetainedVersion`; 4097 entries, a bad id, done over `MaxRollupSteps`, an unknown key, a file over 1 MiB → `ErrInvalid`.
- `rollup_test.go`: `WithRetained` adds `{d,d,d}` under the parent in `Of` and `Below`; skipped when the key is listed or in the ledger; `Steps.Add` keeps `Retained <= Done` at saturation; `ListedOf` decodes `retained` from a snapshot rollup and rejects `retained > done`.
- `scope_test.go` (use the existing fixtures around line 842): a swept entry absent from the snapshot is retained with its last seen done; a parent-gone sweep retains nothing; `scope.children` returns the retained entry for the right caller and parent only; a rollup through `rollupMerger` includes it.

### Acceptance

- `scopes.json` format unchanged; `retained.json` only appears once a remote child has been seen.
- `go test -race ./internal/environment` passes (`make test-race`).

### Verify

```
go build ./...
go test -count=1 ./internal/envscope ./internal/envproto
go test -count=1 -p 2 ./internal/environment
make test-race
make lint
```

---

## T4 — CLI: remote retained steps in rollups and reset

- **Side:** Go (`internal/cli`). **Size:** normal.
- **Depends on:** T2, T3. **Parallel:** T6.
- **Read:** [constraints.md](constraints.md); ADR 0092 D2, D3;
  `internal/cli/machine_remote.go` (lines 40-130, 330-420, 510-560),
  `internal/cli/list_rollup.go`, `internal/cli/progress_reset.go` (from T2).
- **Files:** `internal/cli/machine_remote.go`, `internal/cli/machine_remote_test.go`,
  `internal/cli/list_rollup.go`, `internal/cli/list_rollup_test.go`,
  `internal/cli/progress_reset.go`, `internal/cli/progress_reset_test.go`,
  `internal/cli/machine.go` and `internal/cli/machine_wait.go` (call sites only).

### Changes

1. `remoteChild` gains `removed bool`. `remoteChildrenOf` also turns each
   `ScopeChildrenResult.Retained` item into `remoteChild{env, envID, id, parent, removed: true, rollup: &Steps{Total: d, Done: d, Retained: d}}` (same scope check and warning as live ones).
2. `remoteChildren` and `listRemoteChildren` return `(live, removed []remoteChild, …)`:

   ```go
   func (a *App) remoteChildren(ctx context.Context, caller string, descendants []string) (live, removed []remoteChild, warnings []string)
   func (a *App) listRemoteChildren(ctx context.Context, caller string, descendants []string) (live, removed []remoteChild)
   ```

   Every existing user keeps using `live` (rm targets, wait and children items). Where a slice goes into `childProgress` (machine.go ~472 and ~545, machine_wait.go ~157 and ~434), pass `append(live, removed...)`. `nestRemoteProgress` adds removed ones as leaves with `Removed: true` and their rollup, without calling the `record` op.
3. `rollupSteps`/`remoteSteps`/`rollupInfo` carry `Retained`; `stepsOf` and `rollupOfSteps` in `list_rollup.go` carry it too.
4. `mergeRollups`: load `envscope.NewRetainedStore(a.paths.Environments).Load()` (an error is `a.warnOnce`, then none) and use `NewMerger(...).WithRetained(retained)`.
5. `resetProgress` `--removed` branch: if `envscope.LedgerExists(a.paths.Environments)`, call `Forget(ctx, envscope.Local, ids)` with `id` and every node id in its tree (live and removed), and add the count to `reset.forgotten`; otherwise, when the caller's environment isn't local (`a.selfRef()` succeeds and its `ID != envscope.Local`), add the warning `retained steps of removed children on other environments are kept: only the controller can forget them`.

### Tests (write first)

- `machine_remote_test.go` (`remoteChildrenOf` test near line 186): a reply with `retained` yields one removed child with `{d,d,d}`; an older reply without the key yields none; out-of-scope retained items warn.
- `list_rollup_test.go`: a local root whose ledger child was dropped and retained shows the retained done in `ws list` rollup with `retained`; retained ignored when the same key is listed again.
- `progress_reset_test.go`: on a controller fixture, `reset --removed` deletes the retained entries under the caller's tree only and counts them; on a non-controller fixture with a remote self, it warns.

### Acceptance

- `ws machine children`, `wait`, `progress show` and `ws list --json` include remote retained steps; `rm` and `wait` never target a removed remote child.

### Verify

```
go build ./...
go test -count=1 -p 2 -run 'Remote|Rollup|Progress|Wait|Children|List' ./internal/cli
make lint
```

---

## T5 — The `ProgressBar` primitive, used everywhere

- **Side:** frontend only (`desktop/src`, `docs/ui`). No Go, no Rust. **Size:** normal.
- **Depends on:** nothing. **Parallel:** T1, T3, T2, T4.
- **Read:** [constraints.md](constraints.md) (Desktop CSS, Contrast, Mockups rules); ADR 0092 D5;
  `docs/ui/components.md`, `docs/ui/motion.md` (Reduced motion), `docs/ui/tokens.md`;
  `desktop/src/features/agents/StepProgress.tsx` (being replaced), `desktop/src/ui/List.tsx`, `List.module.css`;
  the agents mockup row at `docs/ui/mockups/agents.html` lines 90-125.
- **Files:**
  - new: `desktop/src/ui/ProgressBar.tsx`, `desktop/src/ui/ProgressBar.module.css`, `desktop/src/ui/ProgressBar.test.tsx`
  - `desktop/src/ui/List.tsx`, `desktop/src/ui/List.module.css`, `desktop/src/ui/List.test.tsx` (`footer` slot)
  - `desktop/src/features/agents/EntryRow.tsx`, `EntryRow.test.tsx`
  - `desktop/src/features/agents/ChildrenCard.tsx`, `ChildrenCard.module.css`, `ChildrenCard.test.tsx`
  - `desktop/src/features/agents/RootProgress.tsx`, `RootProgress.module.css`, `RootProgress.test.tsx`
  - `desktop/src/features/agents/BulkBar.tsx`, `desktop/src/features/artifacts/ArtifactsList.tsx` (determinate `LinearProgress` → `ProgressBar`, `caption={null}`, same `aria-label`s)
  - delete: `desktop/src/features/agents/StepProgress.tsx`, `StepProgress.module.css`, `StepProgress.test.tsx`
  - docs: `docs/ui/components.md` (a `ProgressBar` entry; the BulkBar row says `ProgressBar`), `docs/ui/feedback.md` (lines 91 and 101: determinate progress is `ProgressBar`), `docs/ui/contrast.mjs` (+2 lines), `docs/ui/contrast.md` (regenerated table)

### Changes

```tsx
// desktop/src/ui/ProgressBar.tsx
export interface ProgressBarProps {
  readonly label: string;
  readonly value: number;
  readonly max: number;
  readonly valueText?: string;
  readonly caption?: string | null;
  readonly tone?: "accent" | "danger";
  readonly size?: "sm" | "md";
}
/** A determinate bar with a visible count (ADR 0092 D5); null unless max is finite and > 0. */
export const ProgressBar = (props: ProgressBarProps): JSX.Element | null;
```

- Markup: `<div className={styles.wrap} data-size={size}>` → `<div role="progressbar" aria-label aria-valuemin={0} aria-valuemax={max} aria-valuenow={clamped} aria-valuetext={…} className={styles.track} data-tone={tone}>` → `<span className={styles.fill} style={{ transform: \`scaleX(${clamped / max})\` }} />`, then `<span className={styles.caption}>` unless `caption === null`.
- `clamped` = `Number.isFinite(value) ? Math.min(Math.max(value, 0), max) : 0`.
- Default caption `` `${clamped} of ${max} steps` ``; default `aria-valuetext` `` `${clamped} of ${max} steps, ${Math.round(100 * clamped / max)}%` ``, with `, failed` appended when `tone === "danger"`.
- CSS (tokens only): `.wrap { display: flex; align-items: center; gap: var(--space-2); min-width: 0; }`; `.track { position: relative; flex: 1 1 auto; min-width: var(--space-10); height: 4px; overflow: hidden; border-radius: var(--radius-xs); background: var(--color-surface-sunken); }` with `[data-size="md"] .track { height: 6px; }`; `.fill { position: absolute; inset: 0; transform-origin: left center; background: var(--color-accent-solid); transition: transform var(--duration-base) var(--ease-standard); }`; `.track[data-tone="danger"] .fill { background: var(--color-danger-solid); }`; `.caption { flex: none; color: var(--color-text-muted); font-size: var(--font-size-2xs); font-variant-numeric: tabular-nums; }`. Comment the 4px/6px heights ("no size token covers a bar this thin") as StepProgress did; `noLiterals.test.ts` allows px sizes.
- `ListRow` gains `readonly footer?: ReactNode`, rendered as `<div className={styles.footer}>{footer}</div>` **inside** `.text`, after `secondary` (`.footer { min-width: 0; margin-top: var(--space-1); }`).
- `EntryRow`: the bar moves from `trailing` to `footer` (`size="sm"`, `tone={isFailed(entry) ? "danger" : "accent"}`, label `` `${entry.name} progress` ``); `trailing` keeps only the bulk mark.
- `ChildrenCard`: `ProgressBar` in place of `StepProgress`, same label; keep the `.progress` wrapper.
- `RootProgress`: `ProgressBar size="md"` with the same label and the default caption (was `x/y steps`, now `x of y steps`); the note stays.
- `contrast.mjs`: after line 49 add `ui("--color-accent-solid", ["--color-surface-sunken"]);` and `ui("--color-danger-solid", ["--color-surface-sunken"]);`, then `node docs/ui/contrast.mjs --markdown` and replace the table in `docs/ui/contrast.md`.

### Tests (write first)

- `ProgressBar.test.tsx`: role, name, `aria-valuemin/max/now`, `aria-valuetext` (and `, failed` for danger); default caption `3 of 12 steps`; `caption={null}` renders no caption; clamping above max and below 0; `NaN` value → 0; `max` 0 or `NaN` renders nothing; `data-tone="danger"`; the fill's inline `transform` is `scaleX(0.25)` for 3 of 12.
- `List.test.tsx`: `footer` renders inside the text column, after `secondary`, and not inside the trailing slot.
- `EntryRow.test.tsx`: the row's `progressbar` is **not** inside the trailing element and is inside the text column (query by `closest`); failed entry → `data-tone="danger"` (replaces the `MuiLinearProgress-colorError` assertion at line 84).
- `ChildrenCard.test.tsx` lines 84-85 and `RootProgress.test.tsx` line 39: assert `data-tone` instead of MUI classes; RootProgress caption `1 of 4 steps` style.
- BulkBar and ArtifactsList existing tests still find their progressbar by name.

### Acceptance

- No `StepProgress` and no determinate `LinearProgress` left: `grep -rn "StepProgress\|variant=\"determinate\"" desktop/src` prints nothing.
- Typecheck, the listed Vitest dirs, `noLiterals` and `layoutRules` pass; contrast gate and mockup check pass.

### Verify

```
cd desktop && npm ci --no-audit --no-fund && npm run typecheck
cd desktop && npx vitest run --maxWorkers=2 --testTimeout=60000 src/ui src/features/agents src/features/artifacts src/styles
node docs/ui/contrast.mjs --self-test && node docs/ui/contrast.mjs --check
node docs/ui/mockups/shoot.mjs --check
grep -rn "StepProgress\|variant=\"determinate\"" desktop/src || echo none
```

---

## T6 — Desktop "Forget" action for removed agents' steps

- **Side:** desktop Rust (`desktop/src-tauri`) **and** frontend, plus the committed Tauri mock. **Size:** normal.
- **Depends on:** T2 (the `ws progress reset` JSON and `rollup.retained`), T5 (`ProgressBar` in `RootProgress`). **Parallel:** T4.
- **Read:** [constraints.md](constraints.md) (Screenshots, pinned values); ADR 0092 D5;
  `desktop/src-tauri/src/commands.rs` (`set_hidden_args`, `set_workspace_hidden`, `refuse_remote`, their tests near line 1110),
  `desktop/src-tauri/src/model.rs` lines 90-112, `desktop/src-tauri/src/online/dispatch.rs` lines 90-110 and 240-290,
  `desktop/src-tauri/src/lib.rs` `generate_handler!`, `desktop/src/api.ts` (`EntryRollup`, `setWorkspaceHidden`),
  `desktop/src/features/agents/agentsSlice.ts` (`setEntryHidden`), `desktop/test/tauri-mock.js` (entries near lines 700-930).
- **Files:**
  - Rust: `desktop/src-tauri/src/model.rs`, `desktop/src-tauri/src/commands.rs`, `desktop/src-tauri/src/lib.rs`, `desktop/src-tauri/src/online/dispatch.rs`
  - Frontend: `desktop/src/api.ts`, `desktop/src/features/agents/agentsSlice.ts`, `desktop/src/features/agents/RootProgress.tsx`, `RootProgress.module.css`, `RootProgress.test.tsx`, `desktop/src/features/agents/agentsSlice.test.ts`
  - Mock: `desktop/test/tauri-mock.js`
  - Docs: `docs/ui/components.md` (RootProgress line), `docs/ui/mockups/agents.html` (detail pane `progress-summary` block near line 489: add the retained line and **Forget** button)

### Changes

Rust:

```rust
// model.rs: WsRollup gains
#[serde(default)]
pub retained: u64,

// commands.rs
/// `ws progress reset --removed -- <id>` (ADR 0092 D3).
pub fn reset_progress_args(workspace_id: &str) -> Vec<String>;   // ["progress","reset","--removed","--",id]
#[derive(Debug, Deserialize, Serialize, PartialEq)]
pub struct ProgressResetInfo { pub own: bool, pub forgotten: u64 }
#[derive(Debug, Deserialize, Serialize, PartialEq)]
pub struct ProgressReset { pub id: String, pub reset: ProgressResetInfo }
/// Forgets the steps removed agents keep in a local workspace's rollup.
#[cfg_attr(feature = "desktop", tauri::command)]
pub async fn reset_progress(state: State<'_, AppState>, workspace_id: String, environment: Option<String>) -> CmdResult<ProgressReset>;
// first line: refuse_remote(environment.as_deref(), "Forgetting removed agents' steps")?;
```

Register in `lib.rs` `generate_handler!` and in `online/dispatch.rs` (the command list and a `"reset_progress"` match arm shaped like `"set_workspace_hidden"`). Fix any `WsRollup { … }` literal the compiler reports with `retained: 0`.

Frontend:

```ts
// api.ts
export interface EntryRollup { readonly total: number; readonly done: number; readonly fraction: number; readonly retained: number }
export interface ProgressReset { readonly id: string; readonly reset: { readonly own: boolean; readonly forgotten: number } }
resetProgress: async (workspaceId: string, environment = "local"): Promise<ProgressReset> =>
  call<ProgressReset>("reset_progress", { workspaceId, environment }),

// agentsSlice.ts, shaped like setEntryHidden
export const forgetRemovedSteps = createAppThunk<void, { readonly entry: Entry }>("agents/forgetRemovedSteps", …);
// success: noticeShown({ severity: "success", message: `Forgot ${retained} steps from removed agents` }) where retained is entry.rollup.retained before the call;
// failure: noticeShown({ severity: "error", message }); finally fetchEntries().
```

`RootProgress`: when `rollup.retained > 0`, below the bar a line `Includes {n} steps from removed agents` (`--font-size-sm`, `--color-text-muted`) and a small text `Button` **Forget** (MUI `Button size="small"`, `min-height: var(--hit-target-min)` in the CSS module so it is 44px on phones). For `entry.environment !== "local"` the button is disabled with `DisabledReason` text "Only for agents on this machine" (use `desktop/src/ui/DisabledReason.tsx`). While the thunk runs the button shows `loading`. Singular: `1 step`.

Mock (`desktop/test/tauri-mock.js`): give the root entry near line 723 `rollup: { total: 16, done: 7, fraction: 7/16, retained: 4 }`, add `retained: 0` to every other rollup object and to `leafRollup`, and handle `reset_progress` by setting that entry's `retained` to 0 and `done`/`total` down by the retained count, returning `{ id, reset: { own: false, forgotten: 1 } }`.

### Tests (write first)

- Rust (`commands.rs` tests): `reset_progress_args("-x")` is `["progress","reset","--removed","--","-x"]`; a fake `ws` (like `set_workspace_hidden_runs_ws_hide`) returns the JSON and it parses into `ProgressReset`; a remote environment is refused; `WsRollup` deserializes with and without `retained`. `online/dispatch.rs`: `reset_progress` is dispatched (copy the shape of an existing dispatch test).
- `RootProgress.test.tsx`: no retained line when `retained` is 0; the line and an enabled **Forget** when local and `retained > 0`; disabled with the reason for a remote entry; clicking dispatches `resetProgress` with the workspace id (mock the api through the test store, as the existing agents tests do).
- Slice test: success shows the toast text and refetches; failure shows the error.

### Acceptance

- In the browser with the mock, the root's detail pane shows the bar, `7 of 16 steps`, "Includes 4 steps from removed agents" and **Forget**; clicking it shows the toast and the line disappears.

### Verify

```
cd desktop && npm run typecheck
cd desktop && npx vitest run --maxWorkers=2 --testTimeout=60000 src/features/agents src/api.test.ts
cd desktop/src-tauri && cargo test -j 8 reset_progress && cargo test -j 8 ws_rollup
cd desktop/src-tauri && cargo test --no-default-features --features online -j 8 reset_progress
cd desktop/src-tauri && cargo clippy --all-targets -j 8 -- -D warnings
node docs/ui/mockups/shoot.mjs --check
```

---

## After the tasks (for the orchestrator, not a task)

- Whole-branch verifier `CHECKS`: `make lint; make test; make test-race; make desktop-test; node docs/ui/contrast.mjs --self-test && node docs/ui/contrast.mjs --check; node docs/ui/mockups/shoot.mjs --check; go build -o bin/ws ./cmd/ws && ./bin/ws llm machine progress reset`.
- Screenshot child: the shot list in [constraints.md](constraints.md#screenshots-for-the-screenshot-child-not-a-task).
- CLI smoke (in a scratch workspace with the fresh `./bin/ws`): `progress set --total 4`, spawn and finish a child with 4 steps, `ws machine rm` it, check `show` still has `done` 4 and `retained` 4; `progress reset --removed` drops it.
