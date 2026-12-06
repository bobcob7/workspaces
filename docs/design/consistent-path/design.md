# Consistent session path: design

Decision: [ADR 0091](../../adrs/0091-session-in-workspace-directory.md)
(supersedes 0028). Measurements and pinned tests:
[constraints.md](constraints.md). Tasks: [tasks.md](tasks.md). Source:
issue #166 and its two follow-up comments.

## Goal

Every Claude agent (fresh `ws claude`, `ws machine spawn` child, review
agent, restored, continued, restarted, respawned) runs in
`/data/ws/workspaces/<id>`, the workspace directory itself, and Claude Code
always trusts it. A one-repo workspace therefore has its repo cloned at that
directory.

## 1. Layout: 0, 1 and N repos

| Repos | Directory | `repos[].path` in `workspace.toml` and JSON | Session cwd |
|---|---|---|---|
| 0 | `<ws>/` empty | none | `<ws>` |
| 1 | `<ws>/` **is** the clone (`<ws>/.git`) | `"."` | `<ws>` |
| N ≥ 2 | `<ws>/<name>/` each | `"<name>"` | `<ws>` |
| 1, legacy (made under 0028) | `<ws>/<name>/` | `"<name>"` | `<ws>/<name>` (kept) |

- `workspace.RootRepoPath = "."`. Every existing join
  `filepath.Join(ws.Path, r.Path)` (review, wiki hub, machine wiki, create)
  gives `ws.Path` for it, unchanged code.
- `Store.build`: with exactly one target, `addRepo` sets
  `Path: RootRepoPath` and clones into `building` itself (`git clone` into
  the existing empty `building` directory works); then `building` is
  renamed into place as today. With N targets, unchanged.
- After the clone of a root repo, `writeExclude(dir string) error` appends,
  once each, these lines to `<dir>/.git/info/exclude` (creating `info/` if
  missing, mode 0644 for the file, keeping existing content and ending with
  a newline):

  ```
  # ws: files ws and its agents write in the workspace (ADR 0091)
  /.ws-artifacts/
  /.ws-wiki/
  /.ws-out/
  ```

  `WSExcludes = []string{"/.ws-artifacts/", "/.ws-wiki/", "/.ws-out/"}` is
  exported so tests and docs use one list. N-repo workspaces need none: the
  root isn't a repo, and those dirs are outside every repo.
- Adding a repo later: no such command exists (`Store` has no `AddRepo`).
  The invariant is written into `Workspace`'s doc comment and the ADR: a
  future add must fail with `workspace <id> holds its one repo at its root;
  start a new workspace with every repo you need` when
  `ws.RootRepo()`.
- `ws list` REPOS column (`internal/cli/list.go` `reposText`): a repo with
  path `"."` is shown as its name (last segment of `ID`), e.g.
  `workspaces@main`, never `.@main`. JSON keeps `"path": "."`.

## 2. Workspace record API (`internal/workspace/record.go`)

```go
// RootRepoPath is the path of a one-repo workspace's repo: the workspace
// directory itself (ADR 0091).
const RootRepoPath = "."

// RootRepo reports whether the workspace's one repo is at its root.
func (ws *Workspace) RootRepo() bool

// LegacySubdir is, for a workspace made under ADR 0028 (exactly one repo,
// whose path is local and isn't "."), that repo's path: the directory its
// session runs in. Empty for every other workspace.
func (ws *Workspace) LegacySubdir() string

// TrustDir is the directory whose Claude Code trust the session needs:
// filepath.Join(ws.Path, ws.LegacySubdir()), i.e. ws.Path except for a
// legacy workspace.
func (ws *Workspace) TrustDir() string
```

`SessionSubdir` and `SessionDir` are deleted (T5) once no caller is left.
`LegacySubdir` is exactly today's `SessionSubdir` body (it already returns
`""` for `"."`). No version bump: a legacy record and a new one differ only
in the repo path value, which is how a legacy record is recognised; an older
ws reading `"."` computes `SessionSubdir() == ""`, which is right.

## 3. Starting a session (`internal/cli/claude.go`)

```go
// agentDir trusts the workspace directory in the config that will run the
// session and returns it (ADR 0091, D4).
func (a *App) agentDir(ctx context.Context, ws *workspace.Workspace) (string, error)
```

- Always calls `a.claude.Trust(ctx, ws.Path, a.paths.Workspaces, record)`,
  for 0, 1 and N repos (a fresh workspace is never legacy).
- `ErrParentUntrusted` → return `ws.Path, nil` quietly; `claude --bg` then
  fails `Workspace not trusted` and `startError` names the root, as today.
- Any other error → append warning `couldn't trust the workspace directory
  <dir> in Claude Code: <err>` and return `ws.Path, nil`.
- `startError(err error, trustErr error)`: when `trustErr` is not nil and
  not `ErrParentUntrusted`, the `claude_untrusted` message names the
  workspace directory and the trust error instead of telling the person to
  trust the root (fixes #166's misleading guidance). `details.directory`
  is that directory.
- `ws shell` (`shell.go`), the ws runner (`runner.go` `Dir:`), and
  environment terminals (`env_agent_terminal.go`) use `ws.Path`. Shell and
  runner sessions don't need Claude Code trust, so they don't call `Trust`.

## 4. Trust before every respawn (`internal/lifetime`)

New dependency of `lifetime.Manager`:

```go
// trustKeeper re-asserts the Claude Code trust a workspace's session needs
// before it is respawned or continued (ADR 0091, D5).
type trustKeeper interface {
	EnsureTrust(ctx context.Context, ws *workspace.Workspace) error
}
```

- `func (m *Manager) SetTrust(k trustKeeper)` sets it after `New` (so the
  many `New` calls in tests don't change); without it, nothing is
  re-asserted.
- Implemented in `internal/cli` as `type trustKeeper struct{ app *App }`
  (new file `internal/cli/trust_keeper.go`):
  `EnsureTrust` calls `a.claude.Trust(ctx, ws.TrustDir(), a.paths.Workspaces,
  record)` with `record = a.workspaces.RecordTrust(ws.ID, dir, created)`.
  `ErrParentUntrusted` is returned too (the respawn will fail and say so).
- Call sites, each right before the Claude Code call, with the workspace in
  hand:
  - `restore.go` `restoreOne`, before `m.claude.Respawn(ctx, s.ID)`.
  - `restart.go` `restartRun.respawn`, before `Respawn`; `restartSession`
    gains the owning `workspace.Workspace` (from `sessionOwners`), and an
    unowned session gets no trust call.
  - `continue.go` `Manager.send`, before `m.claude.Send`.
- A trust error is `m.warn("couldn't re-trust %s for session %s: %v", dir,
  id, err)`; the respawn/send still runs (it is the respawn that decides).
- Because `Pool.Trust` routes by `clientForWorkspace(dir)`, the entry lands
  in the owning overlay's config or the shared one. For a legacy workspace
  `TrustDir` is the repo dir, so legacy one-repo sessions are fixed too.
- Desktop `resume_agent` runs `ws restore -- <id>`, so it is covered with no
  desktop change. Environment agents call the same lifetime manager.

## 5. Lifetime matching (`internal/lifetime/remove.go`, `orphans.go`)

`sessionDirs(ws, dir)` becomes: `[dir]`, plus `filepath.Join(dir,
ws.LegacySubdir())` when `LegacySubdir() != ""`. Same semantics as today for
legacy, only `[dir]` for every new workspace. Doc comments cite ADR 0091 D6.

## 6. Pool routing by ownership (`internal/claude/pool.go`) — issue #166 N1

Today `listAll` routes every id to the base and then to whichever overlay
listed it last; since every config lists every session (shared `jobs/`),
the route is random among overlays, and `Agents` has duplicates.

New behaviour:

```go
// ownerOf is the config directory that owns a session whose cwd is cwd:
// the ConfigDir of the overlay whose WorkspaceDir contains cwd (symlinks
// resolved), else "" for the base.
func ownerOf(overlays []Overlay, cwd string) string
```

- `listAll`: list the base and the overlays as today, then build the result
  so each session id appears **once**: prefer the copy listed by
  `ownerOf(overlays, s.Cwd)`; if the owner's listing failed or lacks it,
  keep the first copy seen (base first). Set `ConfigDir` to the owner
  (`""` for base) and `setRoute(id, owner)` — never the listing config.
  `listOverlay` no longer calls `setRoute`.
- `clientFor`: unchanged shape. A route now is always the owner, so the
  `ErrRouteUnknown` guard means "no listing had the id and some listing
  failed".
- `Start` still routes the new id to `opts.ConfigDir` (that is its owner).
- `Agents` order: base's order, then sessions only overlays listed, in
  overlay order — stable and deterministic.
- Tests (written first, fail today): two overlays A, B whose fake listings
  both return sessions `a` (cwd in A's workspace) and `b` (cwd in B's) and
  `x` (cwd elsewhere); with B's listing made to return *after* A's
  (channel gate in the fake), assert `Agents` returns 3 sessions, `a` with
  `ConfigDir == A`, `b` with B, `x` with `""`, and that `Respawn("a")`
  runs under A's client and `Respawn("x")` under base. Run the same test
  with the gate reversed.

Size: `pool.go` plus `pool_test.go`, about 60 lines changed: **in this
PR** (T2).

## 7. Agent-facing text: reports go to `.ws-out/`

With a root repo, `../report.md` is `/data/ws/workspaces/report.md`, shared
by every workspace. Every guide, role and hint that says `../<file>` changes
to `.ws-out/<file>` (git-excluded, inside the caller's workspace):

- `internal/machine/role/roles/implementer.md:16-17`,
  `reviewer.md:15-16`, `verifier.md:16-17`;
  `internal/machine/role/testdata/implementer.golden:7-8`;
  `internal/machine/role/role_test.go:265`.
- `internal/cli/machine_result.go:95` (Example).
- `internal/cli/guides/ws-machine-result.md:20,67,69,71`, `ws-loop.md:42,45,55-59`,
  `ws-loop-add.md:70,73,83-87`, `ws.md:84`, `ws-machine.md:102`,
  `ws-machine-memory-set.md:43`.
- `e2e/runner/testdata/claude-args.golden:13`.
- Doc copies: `docs/tools/ws-loop.md:138,141,151-155`,
  `docs/tools/ws-machine.md:729`. (`docs/design/*` history is left as is.)

Wording: "Write it in `.ws-out/` in your workspace, such as
`.ws-out/report.md` (`mkdir -p .ws-out` first); ws keeps that directory out
of git."

## 8. Every site that assumes `<ws>/<repo>` or the one-repo special case

Go (code):

| Site | Change | Task |
|---|---|---|
| `internal/workspace/record.go:72-91` `SessionSubdir`, `SessionDir` | add `RootRepoPath`, `RootRepo`, `LegacySubdir`, `TrustDir` (T1); delete the two (T5) | T1, T5 |
| `internal/workspace/create.go:185-195,233-236` | one repo → `Path: "."`, clone into `building`; `writeExclude` | T1 |
| `internal/cli/claude.go:661-697` `agentDir`, `startError`; `:640` call | trust `ws.Path` always; new error text | T3 |
| `internal/cli/shell.go:125` | `Dir: ws.Path` | T5 |
| `internal/cli/runner.go:190` | `Dir: ws.Path` | T5 |
| `internal/cli/env_agent_terminal.go:52` | `dir := ws.Path` | T5 |
| `internal/lifetime/remove.go:120-139` `sessionDirs` | `LegacySubdir` | T5 |
| `internal/lifetime/orphans.go:27` | uses `sessionDirs` (no edit, behaviour follows) | T5 |
| `internal/lifetime/restore.go:198`, `restart.go:356`, `continue.go:188` | `EnsureTrust` first | T4 |
| `internal/lifetime/lifetime.go` (`Manager.trust`, `SetTrust`), `interfaces.go` | `trustKeeper` | T4 |
| `internal/cli/app.go:204` | `lm.SetTrust(trustKeeper{app: a})` | T4 |
| `internal/claude/pool.go:198-247` | ownership routing, dedupe | T2 |
| `internal/cli/list.go:736-742` `reposText` | `.` → repo name | T6 |
| `internal/cli/machine_result.go:95` | `.ws-out/report.md` | T6 |
| `internal/agent/preamble.md:1,7` | "a git repository" → "the workspace directory" wording (true for 0/N) | T6 |
| `internal/cli/review.go:149`, `machine_wiki.go:168`, `wiki/hub/caller.go:49,151` | none: `Join(ws, ".")` is `ws` | — |
| `internal/runner/exec.go:39`, `internal/agent/instructions.go:21` | none: `workDir == Workspace` now, dedupe already handled | — |

Desktop (T6):

| Site | Change |
|---|---|
| `desktop/src-tauri/src/open.rs:182-189` `target_dir` | `(Editor, [repo]) if repo != "." && !repo.is_empty()` joins; else `path` |
| `desktop/src-tauri/src/open.rs:577-596` tests | add `target_dir_is_the_workspace_for_a_root_repo` (repos `["."]` → `/w`); keep the legacy test |
| `desktop/src/features/agents/agentsSlice.ts:128-132` `editorDir` | same rule: `"."` → `entry.path` |
| `desktop/src/features/agents/agentsSlice.test.ts:220-239` | add the `"."` case |
| `desktop/src/features/agents/EntryPane.test.tsx:312-331` | add a root-repo fixture case: `workspaceOpen("editor","/w/fix-login",["."])` |
| `desktop/test/tauri-mock.js:2087-2088` | mock follows the same rule |
| `desktop/src/features/agents/EntryPane.tsx:302,483` `key={r.path}` | use `key={r.id}` (`"."` is fine but id is clearer) |
| `desktop/README.md:43-46` | "Open in editor opens the workspace folder, which is the repo when it has exactly one (or the repo's folder for a workspace made before ADR 0091)" |
| attach/shell cwd (`undo.ts`, `actionsSlice.ts:167`, `reviews/fix.rs:136`, `EntryPane.tsx:126`, `pty.rs`) | none: already `entry.path` |

Docs and `ws llm` text (T6):

- `internal/cli/guides/ws.md:124-125` → "A session always starts in the
  workspace directory. With exactly one repo, that directory is the repo;
  with several, each repo is in a subdirectory named after it."
- `internal/cli/guides/ws.md:129-130` → "`ws` keeps its records in
  `$CONFIG_DIR/state/<id>/`. Inside a workspace it writes only `.ws-artifacts/`,
  `.ws-wiki/` and the `.ws-out/` you write reports to; a one-repo
  workspace's `.git/info/exclude` lists them."
- `internal/cli/guides/ws-shell.md:19-21`, `ws-claude.md:57-61` (drop the
  "marks the repo trusted" paragraph; say `ws` marks the workspace directory
  trusted below a trusted root, at start and before every restore, restart
  and continue), JSON examples with one repo → `"path": "."`:
  `ws-claude.md:94-97`, `ws-list.md:45-50`, `ws-machine-children.md:41`,
  `ws-machine-spawn.md:116-121`, `ws-review-start.md:59`;
  `ws-machine-wiki-scopes.md:28` → `/data/ws/workspaces/orch-1a2b3c4d/docs/wiki`;
  `ws-machine-artifact-get.md:9,27,39`, `ws-machine-artifact.md:22`,
  `ws-machine-wiki-get.md:8,30` (say the dirs are git-excluded).
- `docs/tools/ws-claude.md:15-36,194`, `ws-shell.md:16-18`, `ws-rm.md:22-45`,
  `ws-list.md:38-39,94,118-134`, `ws-restore.md:45-46`, `ws-review.md:352`,
  `docs/tools/README.md:96-100`, `README.md:77-80`, `docs/config.md:46`,
  `docs/state.md:14,27,52,61,64-68,236-248,384-386`, `docs/qa.md:38-46,86-93,225-227`.
- `docs/adrs/README.md:184,194` rows of 0015 and 0025: "(proposed)" 0028
  amendments now "superseded by 0091". Done in the design PR together with
  0028's status.
- `docs/design/ws-open/README.md` and other `docs/design/*`: history, not
  edited.

Tests and e2e (T7): see constraints.md's pinned-tests table, plus
`e2e/runner/scenarios_test.go:251-253` (`repoOf` → `c.Path` for one repo),
`e2e/runner/daemon_test.go:290` (same), `e2e/runner/testdata/claude-args.golden:13`,
`desktop/src-tauri/src/model.rs:659,850` fixtures (repo `path` is only
carried through to the UI, so they stay as they are).

## 9. Migration and compatibility

- **Legacy one-repo workspaces** (record path `<name>`, session cwd
  `<ws>/<name>`): supported. `ws rm`, the removal pass, orphan removal,
  `ws restore`, `ws restart` accept their session dir; before each respawn
  and continue, `EnsureTrust` re-asserts `<ws>/<name>` in the owning
  config. They are never converted (moving the repo would break the
  recorded cwd and transcript; see ADR alternatives). They disappear as
  their workspaces are removed. Their recorded `state/<id>/trust` (dir
  `<ws>/<name>`) keeps being taken back by `Store.Remove`.
- **New zero/N-repo workspaces** now get a `state/<id>/trust` for `ws.Path`
  and `projects[ws.Path]` is removed with the workspace, so they stop
  leaking `false` entries. Existing leaked entries are not cleaned
  (follow-up, issue #166 item 4).
- **Older ws binaries** reading new records: `"."` → `SessionSubdir()==""`,
  everything joins to `ws.Path`; restore by an older ws doesn't re-trust,
  but the entry written at creation is still there.
- **`ws machine wait` reporting a blocked-on-login child as `missing`** and
  cleaning leaked entries: out of scope, follow-ups from #166.

## 10. Out of scope

- Moving or rewriting Claude Code job files.
- A `ws add-repo` command.
- Overlay sign-in after reboot (`secrets.env` token), #166's other bugs.
