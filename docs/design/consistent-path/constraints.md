# Consistent session path: constraints

Read this before any task in [tasks.md](tasks.md). It holds what was
measured, what the environment can and can't do, and the tests and counts
that pin today's paths. Design: [design.md](design.md). Decision:
[ADR 0091](../../adrs/0091-session-in-workspace-directory.md).

## Environment

- Measured 2026-12-06 in the ws-online pod: Linux 6.18.63-talos, Claude Code
  2.1.337, git 2.47.3, go 1.27.3, base commit `77f76bf7`, about 128 GB RAM
  (about 100 GB available). The 8 GB memory lesson in the handbook does not
  bite here, but still run heavy suites one at a time with `-p 2`.
- Workspaces root `/data/ws/workspaces` (not a symlink), trusted in
  `~/.claude.json` (`projects["/data/ws/workspaces"].hasTrustDialogAccepted =
  true`). `CLAUDE_CONFIG_DIR` is unset, so the shared config is
  `~/.claude.json`.
- `ws machine spawn --claude-config-dir workspace` fails with
  `claude_signed_out`; `auto` falls back to shared. **Always pass
  `--claude-config-dir shared`** to scratch children. No new overlay can be
  made here, so the overlay paths below are verified by code reading only.
- Timings at `77f76bf7`: `go test -p 2 ./internal/workspace/
  ./internal/claude/ ./internal/lifetime/` about 2 s;
  `go test -p 2 ./internal/cli/` about 60 s (52 s in the package). All pass.
- Mocks are made by `go tool moq` (`go generate ./internal/<pkg>/`); the
  `//go:generate` lines are in `internal/cli/interfaces.go`,
  `internal/workspace/interfaces.go` and `internal/lifetime/interfaces.go`.
  Regenerate, never hand-edit, `moq_test.go`.

## Empirical findings: what Claude Code 2.1.337 trusts

Method: two scratch children of this workspace, spawned with
`ws machine spawn --claude-config-dir shared --hidden` and no repos, model
haiku. `probe-gitroot` ran `git init` and an empty commit in its own
workspace directory `G`; `probe-nongit` didn't. Then `claude stop` /
`claude respawn <id>` on their sessions, and fresh
`claude --bg -n probe-x --settings '{"worktree":{"bgIsolation":"none"}}'
--model haiku "reply OK" </dev/null` from chosen directories. Trust entries
were set and removed in `~/.claude.json` under Claude Code's lock
(`mkdir .claude.json.lock`, re-read, temp file, rename), the way
`internal/claude/trust.go` does. Each row ran once. Every scratch session,
workspace and `projects[...]` entry the probes made was removed afterwards.

| # | Session directory | Entries in `projects` | Command | Result |
|---|---|---|---|---|
| 1 | `G` (git root, made by the agent after start) | `G: false` (written by Claude Code when the session first ran), root `true` | `claude respawn` | **refused**: `Workspace not trusted. Run \`claude\` in G once and accept the trust prompt, then retry.` exit 1 |
| 2 | `G` | `G: true` | `claude respawn` | started |
| 3 | `G/sub` (inside the repo) | `G: true` | `claude --bg` | started |
| 4 | `G/sub` | `G` absent, `G/sub: true` | `claude --bg` (run twice) | started |
| 5 | `G/sub` | `G: false`, `G/sub: true` | `claude --bg` | started |
| 6 | `G/sub/deeper` | `G: false`, `G/sub: true` | `claude --bg` | started |
| 7 | `G/sub/deeper` | `G: false`, nothing below | `claude --bg` | **refused**, names `G/sub/deeper` |
| 8 | `G` | `G: false` | `claude --bg` and `claude respawn` | **refused** |
| 9 | non-git workspace dir `N` | `N: false`, root `true` | `claude respawn` | started |
| 10 | `N/sub` (non-git) | none of its own | `claude --bg` | started |
| 11 | non-git dir outside the root (`~/.cache/…`) | none up to `/` | `claude --bg` | **refused** |
| 12 | `G` after row 2 plus a respawn | `G: true` | read `~/.claude.json` | still `true`: Claude Code doesn't reset a trust ws wrote |

What `needs` said: after each refused `claude respawn`, `jobs/<id>/state.json`
kept `state: "done"`, `needs: null`, the same `cwd`, and the session had no
process. The refusal shows only on the respawn's stderr and exit code;
nothing in `state.json` records it. (After a successful respawn `needs` was
also `null`.)

### Answers

- **What is checked:** the session's cwd and its parents, walking up, and
  the walk **stops at the git root** (rows 4–7: an entry on the cwd or on
  any directory between it and the git root is enough, even with the root
  itself `false` or absent; row 7: nothing at or below the root refuses).
  Outside a repo the walk goes all the way up (rows 9–11). The public docs'
  "keys the trust on the git repository root" is the effective rule for a
  session started *at* the git root, which is the only case ws will have.
- **Does a repo at the workspace root inherit from the trusted
  `/data/ws/workspaces`?** No (rows 1, 8). A git root is a trust boundary.
- **An explicit `false` doesn't block inheritance** for a non-git dir
  (row 9); it only means "not trusted here".
- **The check runs on `claude --bg` and on `claude respawn`** (rows 1, 8).
  Not measured: whether `claude attach` of a stopped session (what
  `ws continue`'s `Send` does) checks too. Assume it does.
- **Claude Code writes `projects[<cwd or git root>] = {hasTrustDialogAccepted:
  false, …}` itself** the first time a session runs there (seen for `G`,
  `N`, `N/sub`). So when ws trusts a directory *before* the first session
  there, the entry doesn't exist yet and ws records `created_entry = true`;
  removal then deletes the whole entry, including what Claude Code added.
  This is also why zero- and multi-repo workspaces leak `false` entries
  today (issue #166): ws never trusted them, so never recorded them.

### What ws must write, and when

1. **At creation** (`ws claude`, `ws machine spawn`, `ws review start`'s
   agent), before `claude --bg`: `projects[<workspace dir, symlinks
   resolved>].hasTrustDialogAccepted = true` in the config that will run the
   session (the overlay's `.claude.json`, or the shared one), only when the
   workspaces root or a parent is already trusted there, recorded first in
   `state/<id>/trust` (unchanged ADR 0028 mechanism). Do it for **every**
   Claude workspace, whatever its repo count: required with one repo at the
   root (row 1), harmless without, covers an agent that runs `git init` in
   its workspace (row 1 again), and lets removal delete the entry Claude
   Code would otherwise leak.
2. **Before every respawn or attach-to-continue** (`ws restore`,
   `ws restart`, `ws continue`, the desktop's `resume_agent`, which runs
   `ws restore`): re-assert the same entry in the config that owns the
   workspace (overlay whose `WorkspaceDir` contains the directory, else the
   shared one). Idempotent: no write when already `true`. For a legacy
   workspace (one repo in a subdirectory) the directory is the repo's,
   where its session runs.
3. **At removal**: unchanged, `Store.Remove` → `untrust` from
   `state/<id>/trust`.

Not needed: entries for subdirectories of a root repo (row 3), or for the
N-repo subdirectories (sessions never run there).

## Environment limits (unverified here)

- Overlay (`--claude-config-dir workspace`) behaviour: can't create an
  overlay (`claude_signed_out`). Overlay seeding and `Pool.Trust` routing
  are code-read only (`internal/claude/overlay.go` `keptProjects`,
  `internal/claude/pool.go` `clientForWorkspace`).
- Reboot and the real `ws restore`/`ws continue`/`ws restart` commands:
  agents must not run them. Covered by unit tests with fakes only.
- `claude attach` trust check (used by `Client.Send`): not measured.
- macOS (`/var` → `/private/var` symlinks): not available; `Trust` already
  resolves symlinks and has tests for it.

## Tests and sites that pin today's paths

These assert the one-repo subdirectory or ADR 0028 behaviour and must
change (task in brackets):

| File | Test | Today asserts | Task |
|---|---|---|---|
| `internal/workspace/record_test.go:257` | `TestWorkspace_SessionDir` | one repo → `<ws>/<repo>` | T1 (rewrite as `TestWorkspace_LegacySubdir`, `TestWorkspace_TrustDir`) |
| `internal/workspace/create_test.go` | creation cases checking `Repos[i].Path` and the clone dir | `Path == name` for one repo | T1 |
| `internal/cli/claude_test.go:425` | "end to end: starts the session in the workspace's one repo and records it" | cwd `<ws>/buff-bear` | T3 |
| `internal/cli/claude_test.go:534,549,557,568,578` | agentDir cases ("trusts the one repo's directory…", "starts in the workspace, quietly, when the root isn't trusted", "…with a warning…", "starts the session in the one repo's directory under the workspace's id") | `TrustCalls()[0].Dir == "/cfg/workspaces/x/buff-bear"`; no trust for 0/N repos | T3 |
| `internal/cli/claude_test.go:639` | "untrusted names the workspace root to trust" | message names the root | T3 |
| `internal/cli/shell_test.go:238,295` | shell runs "in its one repo" | `Dir == <ws>/<repo>` | T5 |
| `internal/cli/runner_test.go:94` | "a workspace with one repo runs the agent in the repo's directory" | `Dir == <ws>/<repo>` | T5 |
| `internal/runner/setup_test.go:211,227` | session-directory names | only the name `SessionDirectory`; check, likely unchanged | T5 |
| `internal/lifetime/remove_test.go:230` | `TestManager_checkSessionDir` | both dirs for one repo | T5 (legacy only) |
| `internal/cli/list_test.go:349,366,375` | abandoned/gone agent "or its one repo"; trust goes with workspace | repo-dir trust | T7 |
| `internal/cli/rm_test.go:197,208,221,231` | trust taken back on removal | trust dir `<ws>/<repo>` | T7 |
| `internal/claude/pool_test.go:335` | `TestPool_Trust` | routing by dir (keep) | T2 (extend) |
| `internal/cli/env_ops_conformance_test.go:121` | `TrustFunc` stub | nil (keep) | none |

Pinned counts at `77f76bf7` (re-count before and after; a task that changes
them says so):

- `grep -rn "SessionSubdir\|SessionDir()" --include=*.go internal | grep -v _test | wc -l` → 11 lines
  (record.go ×5 incl. doc comments, claude.go ×2, env_agent_terminal.go, shell.go, runner.go,
  lifetime/remove.go). After T5: 0 (T1 and T3 change it in between; re-count).
- Test files mentioning `SessionSubdir|SessionDir|sessionDirs|RecordTrust|Trust(|ErrParentUntrusted|agentDir`:
  9 (`runner/setup_test.go` 2, `workspace/trust_test.go` 8, `workspace/record_test.go` 2,
  `claude/pool_test.go` 4, `claude/trust_test.go` 21, `cli/env_ops_conformance_test.go` 12,
  `cli/moq_test.go` 22, `cli/claude_test.go` 1, `lifetime/remove_test.go` 7).
- Go sites that join a workspace path with `Repo.Path` (all stay correct
  with `Path == "."` because `filepath.Join(ws, ".") == ws`):
  `internal/cli/review.go:149`, `internal/cli/machine_wiki.go:168`,
  `internal/wiki/hub/caller.go:49,151`, `internal/workspace/create.go:235`.
- Files ws writes inside a workspace (contradicting "ws writes nothing
  inside a workspace"): `<ws>/.ws-artifacts/<id>/r<n>/`
  (`internal/cli/machine_artifact.go:274`) and `<ws>/.ws-wiki/<scope>/…`
  (`internal/cli/machine_wiki.go:22,175`).
