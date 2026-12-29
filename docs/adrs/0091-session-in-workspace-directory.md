# 0091. Every session runs in the workspace directory; a one-repo workspace is that repo, and `ws` trusts the workspace directory at creation and before every respawn

- Status: Proposed; one-repo layout amended by [0100](0100-single-repo-in-a-subfolder.md), trust by [0101](0101-trust-every-workspace.md) (2026-12-25)
- Date: 2026-12-06
- Supersedes: [0028](0028-single-repo-session-directory.md)

## Context

### Problem

[0028](0028-single-repo-session-directory.md) starts a one-repo workspace's
session in `<ws>/<repo>`, a fresh clone that Claude Code doesn't trust
through the trusted workspaces root, so `ws claude` writes a trust entry for
it. Issue #166 found agents refused as untrusted "sometimes, after a
restore, with exactly one repo". The cause is unreproduced, but two code
defects sit on that path: `ws restore`, `ws restart` and `ws continue`
respawn without re-asserting trust, and `claude.Pool` routes a session to
whichever overlay config listed it last, so a respawn can run under a config
that has no entry for the repo. The session's directory also differs
between one-repo and other workspaces, which every consumer (lifetime
checks, the desktop's editor and terminal, docs, tests) has to special-case.

Where should every session run, and what must `ws` write so Claude Code
always trusts it, on creation, restore, continue, restart and respawn?

### What a solution needs

1. **One rule**: every Claude session, fresh, child, restored, continued or
   restarted, runs in `<root>/<id>`, the workspace directory, never below it.
2. **Trust never depends on timing or on which config listed a session**:
   the entry the session needs is written before every start and respawn,
   in the config that owns the workspace.
3. **The repo is the project** in a one-repo workspace: its `CLAUDE.md`
   and `.claude/` load as the project, as 0028 wanted.
4. **Existing workspaces keep working** across the upgrade, including
   stopped sessions whose recorded cwd is `<ws>/<repo>`.
5. **Trust stays the person's decision** and nothing is left behind
   (0028's criteria 2, 3 and 5, kept).

### Relevant facts

- Measured on Claude Code 2.1.337: a session whose cwd is a git root
  below the trusted workspaces root is refused by `claude --bg` and by
  `claude respawn` (`Workspace not trusted …`, exit 1) unless that git root,
  or a directory between the cwd and it, has
  `hasTrustDialogAccepted: true`; the walk up stops at the git root.
  A non-git directory inherits from any trusted parent, even with its own
  entry `false`[^probe].
- After a refused respawn, `jobs/<id>/state.json` keeps `needs: null` and
  its old state; only the command's stderr and exit code show it[^probe].
- Claude Code writes a `projects[<dir>]` entry (`false`) itself the first
  time a session runs in a directory, and leaves a `true` that ws wrote
  alone[^probe].
- `claude respawn` and job state keep the session's original cwd; a session
  can't be moved to another directory without losing its transcript
  (`projects/<cwd-slug>/<session>.jsonl`)[^probe].
- Every overlay symlinks `jobs` to the base's, so every config lists every
  session (issue #166, verified there).
- ws already writes `.ws-artifacts/` and `.ws-wiki/` inside the workspace
  directory (`internal/cli/machine_artifact.go`, `machine_wiki.go`).

## Decision

**D1. Session directory.** `ws claude`, `ws machine spawn`, `ws shell`, the
ws runner and environment terminals start every session in `ws.Path`.
`Workspace.SessionSubdir` and `Workspace.SessionDir` are removed.

**D2. Layout.** With exactly one repo, `ws` clones it at the workspace
directory itself; its record and JSON `path` is `"."`. With two or more,
each is in `<ws>/<repo name>` as today. With none, the directory is empty.
The set of repos is fixed at creation; there is no command to add one, and
any future one must refuse a workspace whose repo path is `"."` with a
clear error (`workspace <id> holds its one repo at its root; start a new
workspace with every repo you need`). `ws list`'s REPOS column shows such a
repo by its name, not `.`.

**D3. Files ws writes in a workspace.** `ws` writes only `.ws-artifacts/`,
`.ws-wiki/`, `.ws-out/` (where guides tell agents to write reports,
replacing `../report.md`, which would now land in the shared root) and, added
by Ask phase 1, `.ws-context/` (the files `ws claude --context` copies in,
0700 directory, 0600 files). For a
root repo, creation appends `/.ws-artifacts/`, `/.ws-wiki/`, `/.ws-out/` and
`/.ws-context/` to `<ws>/.git/info/exclude`, so they never show as
untracked or get committed. Nothing is written to tracked files.

**D4. Trust at creation.** Before `claude --bg`, `ws` trusts `ws.Path`
(symlinks resolved) for **every** Claude workspace, whatever its repo count,
through the existing `Trust`: in the owning config (the overlay whose
`WorkspaceDir` contains it, else the shared one), only below a trusted
workspaces root, recorded in `state/<id>/trust` before the write, taken back
by `Store.Remove`. A root that isn't trusted fails the start with today's
`claude_untrusted` naming the root; any other trust failure is a warning
and the start goes on (Claude Code then refuses a root repo and the error
names the workspace directory and the trust error).

**D5. Trust before every respawn.** `ws restore`, `ws restart` and
`ws continue` (and so the desktop's `resume_agent`, which runs
`ws restore`) call the same trust for the workspace's trust directory before
`Respawn` or `Send`. It is idempotent and writes nothing when the entry is
already `true`. A failure is a per-workspace warning, and the respawn still
runs.

**D6. Legacy workspaces.** A record with exactly one repo whose path isn't
`"."` was made under 0028: its session runs in `<ws>/<repo>`. It stays
supported until removed: lifetime checks still accept that directory
(`Workspace.LegacySubdir`), and its trust directory (`Workspace.TrustDir`)
is the repo's, re-asserted before every respawn by D5. It is recognised
from the data alone; `workspace.toml`'s version is unchanged, since an
older `ws` reads a `"."` repo path correctly (its `SessionSubdir` returns
`""` for it). No legacy record is ever written again.

**D7. Pool routing by ownership.** `Pool` routes each session to the config
that owns it: the overlay whose `WorkspaceDir` contains the session's cwd,
else the base, independent of listing order. `Pool.Agents` returns each
session once, from its owner's listing (falling back to any listing when the
owner's failed). `ErrRouteUnknown` is kept only for an id no listing has.

### Why this option

1. One directory for every session: no special case left, except reading
   legacy records, which age out.
2. The only directory a session runs in is trusted explicitly, in the
   owning config, at every start and respawn (D4, D5, D7), so the
   failure modes in #166 can't apply: neither listing order nor a lost
   entry matters.
3. The repo is at the cwd, so Claude Code loads it as the project. Weak: in
   a multi-repo workspace the session's project is still the non-git
   workspace dir, as before.
4. Legacy sessions keep their recorded cwd and get trust re-asserted, which
   fixes them as well. Weak: two directory rules live on in lifetime code
   until no legacy workspace is left.
5. Trust is still only written below a trusted root and still taken back.
   Trusting the workspace dir for 0 and N repos also lets removal delete the
   `false` entries Claude Code adds, which leak today.

## Alternatives

### Keep 0028 and only fix restore and routing

**Pros**

- Smallest change.

**Cons**

- Keeps two session directories and every consumer's special case; the
  user asked to remove it.

### Trust only when the workspace dir is a git repo

**Pros**

- Fewer entries written.

**Cons**

- An agent that runs `git init` in a zero-repo workspace is refused on
  its next respawn (measured, row 1 of the probes); 0/N workspaces keep
  leaking `false` entries.

### Migrate legacy workspaces by moving the repo to the root

**Cons**

- Claude Code keeps the session's cwd and its transcript under a path
  derived from it; moving the repo breaks the respawn or loses the
  conversation. Editing Claude Code's job files is not ours to do.

### Fail legacy restores with a message

**Cons**

- Every one-repo agent stopped by the upgrade's reboot would be lost.

## Consequences

- `ws` writes inside a root-repo's `.git/info/exclude` (local, untracked).
  This amends [0012](0012-workspace-layout.md)'s layout and supersedes
  0028; 0015's and 0025's "or its one repo" session rule becomes
  legacy-only.
- Guides and role prompts stop using `../report.md`; reports go to
  `.ws-out/`.
- The desktop opens a one-repo workspace's editor at the workspace dir,
  which is the repo; its shell and attach already use the workspace dir.
- Conformance: `internal/workspace` tests the layout, `LegacySubdir`,
  `TrustDir` and the exclude file; `internal/cli` tests that every start
  trusts `ws.Path` and starts there; `internal/lifetime` tests trust before
  every respawn and send, and legacy matching; `internal/claude` tests
  ownership routing and dedupe.
- **Unverified**: whether `claude attach` of a stopped session (used by
  `ws continue`) checks trust (assumed yes); overlay behaviour (no overlay
  can be made in the measuring environment); a real reboot.

## References

[^probe]: Measured 2026-12-06 in the ws-online pod, Linux 6.18.63-talos, Claude Code 2.1.337, git 2.47.3. Two zero-repo scratch workspaces from `ws machine spawn --claude-config-dir shared`, one with `git init` in its directory, then `claude stop`/`claude respawn` and `claude --bg` from chosen directories while setting `projects[...]` entries under Claude Code's lock. Twelve cases, one run each (one repeated). Table in [docs/design/consistent-path/constraints.md](../design/consistent-path/constraints.md).
