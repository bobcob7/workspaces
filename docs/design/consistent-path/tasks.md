# Consistent session path: tasks

> Historical task breakdown of the build; it is not maintained.

Design: [design.md](design.md) (the source of every rule, name and string
below). Decision: [ADR 0091](../../adrs/0091-session-in-workspace-directory.md).
Environment, measurements and the pinned tests: [constraints.md](constraints.md)
— **read it first, in every task.**

## Order and parallel groups

```
wave 1:  T1 ∥ T2 ∥ T6          (disjoint files; T6 is text/desktop only)
wave 2:  T3 ∥ T4               (both need T1; disjoint files)
wave 3:  T5                    (needs T3, T4)
wave 4:  T7                    (needs T1–T6)
```

Merge note: after T1 alone, a real one-repo `ws claude` would start in a
git root that nothing trusts yet (constraints.md row 1/8): the unit tests
use fakes and stay green, but don't ship T1 without T3. Merge T1 and T3
into `feat/consistent-path` in the same round.

| File | Owner |
|---|---|
| `internal/workspace/record.go`, `record_test.go`, `create.go`, `create_test.go`, `exclude.go`, `exclude_test.go` | T1 (record.go again in T5: deletes `SessionSubdir`/`SessionDir`; different wave) |
| `internal/claude/pool.go`, `pool_test.go` | T2 only |
| `internal/cli/claude.go`, `claude_test.go` (only the `agentDir`/`startError`/start cases) | T3 (claude_test end-to-end cases again in T7) |
| `internal/lifetime/interfaces.go`, `lifetime.go`, `restore.go`, `restart.go`, `continue.go`, their `_test.go`, `moq_test.go`; `internal/cli/trust_keeper.go`, `trust_keeper_test.go`, `internal/cli/app.go` | T4 only |
| `internal/cli/shell.go`, `runner.go`, `env_agent_terminal.go`, `internal/lifetime/remove.go`, `orphans.go` and their tests | T5 |
| `internal/cli/guides/**`, `internal/machine/role/**`, `internal/cli/machine_result.go`, `internal/cli/list.go` (`reposText`), `internal/agent/preamble.md`, `docs/tools/**`, `docs/state.md`, `docs/qa.md`, `docs/config.md`, `README.md`, `desktop/**` | T6 |
| `internal/cli/list_test.go` (T6 adds only the `reposText` case; wave 1), `rm_test.go`, `claude_test.go` end-to-end cases, `e2e/**` | T7 |

**Never touch**: any ADR, `docs/design/**` other than ticking this file,
`internal/claude/trust.go` (its `Trust`/`Untrust` are reused unchanged),
`internal/workspace/trust.go`, `internal/claude/overlay.go`.

## Rules for every task

- Read [constraints.md](constraints.md) first. Branch
  `feat/consistent-path-tN` from `feat/consistent-path`; commit and push
  after each step and before the slowest suite. No Claude/Anthropic
  trailer in commit messages (the repo forbids it).
- **Tests first**: write the listed tests, run them, and paste in your
  report that they **fail** before the fix (or don't compile because the
  new name doesn't exist yet, which counts), then make them pass.
- Heavy checks one at a time: `go test -p 2 <touched packages>`; the cli
  package takes about 60 s. Desktop: `cargo test -j 2` and
  `npm test -- --maxWorkers=2` on touched files only.
- Regenerate mocks with `go generate ./internal/<pkg>/`; never hand-edit
  `moq_test.go`.
- Never wait on a permission prompt: list refused or unrunnable commands
  under `## Not run here`. Never loop on `pgrep -f`; no background job
  running before `ws machine result`.
- Never run `ws restore`, `ws restart`, `ws continue`, `ws rm` (agents use
  only `ws machine`). Real Claude Code trust is not needed by any task: the
  unit tests use the fakes.
- Common verify tail for Go tasks:
  `gofmt -l <touched files>` (empty) and `go vet ./internal/<pkg>/...` and
  `go tool golangci-lint run ./internal/<pkg>/...` (if the tool is
  missing, say so under `## Not run here`).

---

## T1 — One repo at the workspace root; record helpers (∥ T2, T6)

Depends on: none. Not small (6 files, all in `internal/workspace`).
Read: constraints.md; design.md §1, §2.

Files: `internal/workspace/record.go`, `record_test.go`, `create.go`,
`create_test.go`, new `exclude.go`, new `exclude_test.go`.

Add (exact signatures):

```go
const RootRepoPath = "."
var WSExcludes = []string{"/.ws-artifacts/", "/.ws-wiki/", "/.ws-out/"}
func (ws *Workspace) RootRepo() bool        // len(Repos)==1 && filepath.Clean(Repos[0].Path)=="."
func (ws *Workspace) LegacySubdir() string  // today's SessionSubdir body
func (ws *Workspace) TrustDir() string      // filepath.Join(ws.Path, ws.LegacySubdir())
func writeExclude(repoDir string) error     // exclude.go
```

Keep `SessionSubdir` and `SessionDir` (T5 removes them); make
`SessionSubdir` return `ws.LegacySubdir()`. In `build`, pass
`len(targets)==1` to `addRepo` (new param `root bool`): `Path:
RootRepoPath` when true, else `id.Name`; after a root clone call
`writeExclude(filepath.Join(dir, r.Path))`. `writeExclude` appends the
comment line `# ws: files ws and its agents write in the workspace (ADR
0091)` and each `WSExcludes` line not already present, to
`<repoDir>/.git/info/exclude` (mkdir `info` 0755 if missing, file 0644,
add a trailing newline to existing content that lacks one). Document the
"no second repo" invariant on `Workspace` (design §1, exact message).

Tests first (must fail before):
- `TestWorkspace_RootRepo`, `TestWorkspace_LegacySubdir` (0 repos "", one
  "." → "", one "buff-bear" → "buff-bear", one "../x" → "", two → ""),
  `TestWorkspace_TrustDir` (same table, joined), in `record_test.go`;
  rewrite `TestWorkspace_SessionDir` (line 257) to the new expectations
  (one "." → `ws.Path`).
- `TestStore_Create`: a one-repo case asserts `Repos[0].Path == "."`, the
  clone is at `ws.Path` (`<ws>/.git` exists, no `<ws>/<name>`), and
  `.git/info/exclude` contains every `WSExcludes` line; a two-repo case is
  unchanged (`<ws>/<name>` each, no `<ws>/.git`).
- `TestWriteExclude`: missing file, existing file without trailing
  newline, idempotent second call (no duplicate lines), missing `info/`.

Acceptance: all above pass; `go test -p 2 ./internal/workspace/...` green;
callers elsewhere still compile.

Verify:
```bash
go test -p 2 ./internal/workspace/... && go vet ./internal/workspace/... && gofmt -l internal/workspace
go build ./...
```

---

## T2 — Pool routes sessions by ownership (∥ T1, T6) `small`

Depends on: none. Read: constraints.md; design.md §6; issue #166 "New lead".

Files: `internal/claude/pool.go`, `internal/claude/pool_test.go`.

Add `func ownerOf(overlays []Overlay, cwd string) string` (ConfigDir of the
overlay whose resolved `WorkspaceDir` contains resolved `cwd`, via the
existing `withinDir`/`resolved`; else ""). Change `listAll` to dedupe by id
and route by owner as design §6 says; remove `setRoute` from `listOverlay`.

Tests first (in `pool_test.go`; must fail before):
- `TestPool_Routing` new case "a session is routed to the overlay that owns
  its cwd, not the one that listed it": listings `base: []`,
  `a: []`, `b: [{"id":"a1","cwd":"<A workspace>/x"...}]` → after `Agents`,
  `Stop("a1")` logs `<A config> stop a1`. (Today: B.)
- "a session outside every overlay's workspace goes to the base even when
  an overlay lists it": `a` lists `z1` with cwd `/elsewhere` → `<base> stop z1`.
- `TestPool_Agents` new case "every session once": base, a and b all list
  `a1`(cwd in A), `b2`(cwd in B), `x`(cwd elsewhere) → 3 sessions, with
  `ConfigDir` A, B, "" respectively, in base order.
- Update existing cases whose fake sessions have no `cwd` and expect overlay
  routing ("stop goes to the overlay that listed the id"): give them a cwd
  under that overlay's `WorkspaceDir` (fixture: `root/workspaces/a`, `/b`).

Acceptance: `Agents` never returns a duplicate id; routes never depend on
listing order; `ErrRouteUnknown` cases still pass.

Verify:
```bash
go test -p 2 -race ./internal/claude/... && go vet ./internal/claude/... && gofmt -l internal/claude
```

---

## T3 — Start every Claude session in the workspace dir, trusted (∥ T4)

Depends on: T1. `small` (2 files). Read: constraints.md (findings, "What ws
must write"); design.md §3.

Files: `internal/cli/claude.go`, `internal/cli/claude_test.go`.

Change `agentDir(ctx, ws) string` to: always
`a.claude.Trust(ctx, ws.Path, a.paths.Workspaces, record)` and return
`ws.Path` (0, 1 and N repos). Keep `ErrParentUntrusted` quiet; other errors
add the warning `couldn't trust the workspace directory %s in Claude Code:
%v`. Keep the trust error in a local (or return it) so `startError` can
say, when it isn't `ErrParentUntrusted`: `the workspace was removed: Claude
Code doesn't trust %s, and ws couldn't trust it: %v` with
`details.directory` = that dir. The root message is unchanged otherwise.

Tests first (must fail before), in `claude_test.go`:
- Rewrite "trusts the one repo's directory below the workspace root"
  (:549) → "trusts the workspace directory for one repo": `TrustCalls()[0].Dir
  == "/cfg/workspaces/x"`.
- New "trusts the workspace directory with no repos" and "…with two repos"
  (1 call each, Dir `/cfg/workspaces/x`). (Today: 0 calls.)
- Rewrite "starts the session in the one repo's directory under the
  workspace's id" (:578) → `StartCalls()[0].Opts.Dir == ws.Path`.
- "starts in the workspace, with a warning, when trusting fails" (:568):
  warning text as above.
- New "untrusted names the workspace directory when ws couldn't trust it".

Acceptance: no reference to `SessionSubdir`/`SessionDir` left in
`claude.go`; cases above pass.

Verify:
```bash
go test -p 2 ./internal/cli/ -run 'TestApp_Claude|TestAgentDir|TestStartError|Claude' && go vet ./internal/cli/ && gofmt -l internal/cli/claude.go internal/cli/claude_test.go
go test -p 2 ./internal/cli/      # full package, ~60 s, last
```

---

## T4 — Re-assert trust before every respawn and continue (∥ T3)

Depends on: T1 (`TrustDir`). Not small. Read: constraints.md (rows 1, 2,
8, 12; "What ws must write" item 2); design.md §4.

Files: `internal/lifetime/interfaces.go` (add `trustKeeper` to the
`//go:generate` list and the interface), `lifetime.go` (field `trust
trustKeeper`, `func (m *Manager) SetTrust(k trustKeeper)`), `restore.go`,
`restart.go` (`restartSession` keeps the owner `workspace.Workspace`),
`continue.go`, `restore_test.go`, `restart_test.go`, `continue_test.go`,
`lifetime_test.go` (fixture sets a `trustKeeperMock` and records calls),
regenerated `moq_test.go`; new `internal/cli/trust_keeper.go`:

```go
type trustKeeper struct{ app *App }
func (k trustKeeper) EnsureTrust(ctx context.Context, ws *workspace.Workspace) error
```

and `internal/cli/trust_keeper_test.go`; `internal/cli/app.go:204` adds
`lm.SetTrust(trustKeeper{app: a})`.

Behaviour: a private helper `func (m *Manager) ensureTrust(ctx, ws
*workspace.Workspace, sessionID string)` calls `m.trust.EnsureTrust` when
`m.trust != nil`; an error is `m.warn("couldn't re-trust %s for session %s:
%v", ws.TrustDir(), sessionID, err)` and never stops the respawn/send.
Called right before `Respawn` in `restoreOne` and `restartRun.respawn`
(only for a session with an owner), and before `Send` in `Manager.send`
(continue's `send` needs the workspace: pass it down).

Tests first (must fail/not compile before):
- `TestManager_restoreOne`: "re-trusts the workspace before respawning a
  stopped session" — the keeper's call happens before `RespawnCalls` (use
  a shared ordered log in the fakes); "a trust error is a warning and the
  session is still respawned"; "a running session is neither re-trusted
  nor respawned"; dry run makes no trust call.
- `TestManager_Restart`: "re-trusts each owned session before respawning
  it"; an unowned session gets no trust call.
- `TestManager_Continue`: "re-trusts before sending continue".
- A legacy workspace (`Repos: [{Path: "buff-bear"}]`) passes a workspace
  whose `TrustDir()` is `<ws>/buff-bear` (assert on the argument).
- `trust_keeper_test.go`: `EnsureTrust` calls `claude.Trust` with
  `ws.TrustDir()` and `paths.Workspaces`, and its record callback writes
  `state/<id>/trust` (use the existing claudeClient moq and a temp store).

Acceptance: every `Respawn`/`Send` path in `internal/lifetime` is preceded
by `ensureTrust`: `grep -n "Respawn(\|Send(" internal/lifetime/*.go | grep
-v _test` shows 3 sites, each with `ensureTrust` on the line(s) before.

Verify:
```bash
go generate ./internal/lifetime/ && go test -p 2 ./internal/lifetime/... && go vet ./internal/lifetime/...
go test -p 2 ./internal/cli/ -run 'TrustKeeper' && go vet ./internal/cli/
gofmt -l internal/lifetime internal/cli/trust_keeper.go internal/cli/app.go
```

---

## T5 — Retire `SessionSubdir`/`SessionDir`; legacy-only matching

Depends on: T3, T4. Not small (mechanical). Read: constraints.md (pinned
counts); design.md §2, §5, §8.

Files: `internal/workspace/record.go` (delete `SessionSubdir`,
`SessionDir`), `record_test.go` (drop `TestWorkspace_SessionDir`),
`internal/cli/shell.go:125`, `runner.go:190`, `env_agent_terminal.go:52`
(→ `ws.Path`), `internal/lifetime/remove.go` (`sessionDirs` uses
`LegacySubdir`, comments cite ADR 0091 D6), and tests
`internal/cli/shell_test.go` (:238, :295), `internal/cli/runner_test.go`
(:94), `internal/cli/env_agent_terminal_test.go` (if it asserts the dir),
`internal/lifetime/remove_test.go` (`TestManager_checkSessionDir`),
`internal/lifetime/orphans_test.go:29`, `internal/runner/setup_test.go`
(only if it calls the deleted methods).

Tests first (must fail before):
- shell: "runs the shell in the workspace directory, with one repo too"
  (`Dir == ws.Path` for a one-repo record with `Path: "."` **and** for a
  legacy `Path: "buff-bear"`).
- runner: "a workspace with one repo runs the agent in the workspace
  directory".
- `TestManager_checkSessionDir`: a new-layout one-repo workspace accepts
  only `dir`, refuses `dir/buff-bear`; a legacy one accepts both (kept).

Acceptance: `grep -rn "SessionSubdir\|SessionDir()" --include=*.go internal`
prints nothing (constraints.md pinned count 11 → 0).

Verify:
```bash
go build ./... && go vet ./internal/...
go test -p 2 ./internal/workspace/... ./internal/lifetime/... ./internal/runner/...
go test -p 2 ./internal/cli/      # ~60 s, last
```

---

## T6 — `ws llm` text, roles, docs, desktop (∥ T1, T2)

Depends on: none (text describes the ADR). Not small, but each file is a
mechanical edit; desktop part is `small`. Read: constraints.md; design.md
§7, §8 (Desktop, Docs tables — the exact list of files and lines).

Files: every file listed in design.md §7 and the "Desktop" and "Docs and
`ws llm` text" parts of §8, plus `internal/cli/list.go` `reposText` and
`internal/cli/list_test.go` only for the REPOS-column case.

Tests first (must fail before):
- `internal/machine/role/role_test.go:265` expects `--file .ws-out/report.md`;
  update `testdata/implementer.golden`.
- `internal/cli/llm_test.go`: new case "the ws guide says every session
  starts in the workspace directory": `ws llm` output contains `A session
  always starts in the workspace directory.` and does not contain `in its
  repo's directory when the workspace has exactly one repo`, and no guide
  contains `../report.md` (loop over the embedded `guides/*.md`).
- `internal/cli/list_test.go`: `reposText` shows `workspaces@main` for
  `{ID: "github.com/bobcob7/workspaces", Path: ".", Ref: "main"}`.
- Desktop: `open.rs` `target_dir_is_the_workspace_for_a_root_repo`
  (`["."]` → `/w`); `agentsSlice.test.ts` `editorDir` with `"."` →
  `/w/fix-login`; `EntryPane.test.tsx` root-repo open case.

Acceptance: `grep -rn '\.\./report\.md\|\.\./review\.md\|\.\./verify\.md\|\.\./question\.md\|\.\./seen\.txt' internal/cli/guides internal/machine/role internal/cli/machine_result.go docs/tools e2e/runner/testdata`
prints nothing; guides say "`.ws-out/`" as design §7 words it.

Verify:
```bash
go test -p 2 ./internal/machine/... && go test -p 2 ./internal/cli/ -run 'Llm|LLM|Guide|ReposText|List' && go vet ./internal/cli/ ./internal/machine/...
cd desktop/src-tauri && cargo test -j 2 open:: && cd ..
npm test -- --maxWorkers=2 src/features/agents/agentsSlice.test.ts src/features/agents/EntryPane.test.tsx
```
(Node 22 / cargo availability: see constraints.md; if missing, list under
`## Not run here`.)

---

## T7 — End-to-end and e2e tests for the new layout

Depends on: T1–T6. Not small. Read: constraints.md (pinned tests table);
design.md §8 "Tests and e2e", §9.

Files: `internal/cli/claude_test.go` (end-to-end cases :425, :461, :469,
:534), `internal/cli/list_test.go` (:349, :366, :375), `internal/cli/rm_test.go`
(:197, :208, :221, :231), `e2e/runner/scenarios_test.go:251-253`
(`repoOf` → `c.Path` when the workspace has one repo),
`e2e/runner/daemon_test.go:290`, `e2e/runner/testdata/claude-args.golden`
(only if T6 didn't already update it).

Tests first (must fail before T1–T6 are merged; record by running them on
`feat/consistent-path` before merging the wave, or by reasoning when the
branch already has the fixes — say which):
- "end to end: starts the session in the one-repo workspace's directory,
  which is the repo, and records it": cwd `ws.Path`, `<ws>/.git` exists,
  trust record `dir == ws.Path`.
- "end to end: a zero-repo agent's trust goes with its workspace" (new:
  `projects[ws.Path]` created and removed — fixes the #166 leak for new
  workspaces).
- rm/list trust cases: the trust dir is `ws.Path`; a legacy workspace
  fixture (record `path = "buff-bear"`, trust record `<ws>/buff-bear`) is
  still untrusted on removal and its session in `<ws>/buff-bear` is still
  matched.
- e2e runner: one-repo scenarios find the repo at `c.Path`.

Acceptance: full suites green.

Verify (one at a time):
```bash
go test -p 2 ./internal/...
make e2e-runner     # if it needs tools not present, list under "Not run here"
go vet ./... && gofmt -l .
```
