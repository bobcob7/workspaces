# 0100. A one-repo workspace holds its repo in a subfolder, and its session starts above it

- Status: Proposed. **Deferred** (2026-12-24): not built, and the user has not
  yet chosen
- Date: 2026-12-24
- Amends: [0091](0091-session-in-workspace-directory.md): replaces D2 for a
  workspace with one repo, and D6's rule for recognising a legacy workspace.
  The rest of 0091 stands.

## Deferred

This is decision 13 of the [spec](../design/notifications/spec.md). It is
deferred, and nothing below is built. A new one-repo workspace keeps the layout
of [0091](0091-session-in-workspace-directory.md): the repo is the workspace
directory. Tasks T5 to T8 of the
[task list](../design/notifications/tasks.md) are not in the first pull request.

Tests showed:

- With the session above the repo, the repo's `.claude/settings.json` (deny
  rules included), `env`, hooks and `.mcp.json` never load.
- `--add-dir` restores none of them, and it needs its own trust entry for the
  repo.
- In the current layout, trusting only the workspace directory is enough.

The user has not yet chosen what to do. The text below is the proposal as it was
written, before these results.

## Context

### Problem

Under 0091 a workspace with one repo *is* that repo: `ws` clones it at the
workspace directory. A git root is a trust boundary in Claude Code, so trusting
the folder that holds every workspace doesn't cover these workspaces. Where
should a single repo go, so that trusting that folder is enough?

### What a solution needs

1. **The workspaces folder's trust covers every new workspace**, whatever its
   repo count.
2. **Existing workspaces keep working**, unchanged: those with the repo at the
   root (0091), and those whose session runs in the repo (0028).
3. **One rule for where a session runs**: the workspace directory.
4. **An agent still finds its repo and its instructions.**

### Relevant facts

- With a trusted parent, Claude Code 2.1.358 refuses an untrusted git repo
  below it and accepts a plain folder[^evidence].
- `Workspace.LegacySubdir` recognises an 0028 workspace "from the data alone":
  exactly one repo whose path isn't `"."`. A repo in a subfolder with the
  session above it has the same data[^code].
- An older `ws` refuses a `workspace.toml` with a version it doesn't know, or
  with an unknown key, and leaves that workspace alone[^code].
- Claude Code documents what it loads from a directory given with `--add-dir`:
  skills, commands and subagents, and from its settings only `enabledPlugins`
  and `extraKnownMarketplaces`. Hooks and permission rules are not in the
  list[^adddir].
- A session can't move to another directory without losing its
  conversation[^0091].

## Decision

**We will clone the repo of a new one-repo workspace into
`<workspace>/<repo name>` and start the session in `<workspace>`,** as already
happens with two or more repos.

1. **Record.** Such a workspace's `workspace.toml` has `session_dir = "."` and
   version 5. The key is written only for a workspace with exactly one repo in
   a subfolder. Any other value is an error.
2. **Reading.** `session_dir = "."` means the session runs in the workspace
   directory. Without the key, a record means what it means today: path `"."`
   is an 0091 workspace, any other single path is an 0028 one. No record is
   rewritten to the new layout.
3. **Version 5 outranks versions 1 to 4.** `hidden`, `parent` and
   `environment` keep their keys and can appear in a version 5 record.
4. **JSON.** `repos[].path` is the repo's name instead of `"."` for new
   workspaces. No field is added or removed.
5. **What the repo gives the session.** `ws` starts Claude with
   `--add-dir <workspace>/<repo>` and an instruction that names the folder and
   says to read its `CLAUDE.md` first. `ws`'s own runner reads `CLAUDE.md`,
   `AGENTS.md` and `.mcp.json` from the repo folder.
6. **`.git/info/exclude`** still lists `ws`'s own folders, because an agent
   that works inside the repo can write `.ws-out/` there.

### Why this option

1. The session's folder is a plain folder, so it inherits trust.
2. Nothing about an existing workspace changes: its record has no
   `session_dir`.
3. The rule is the one 0091 already uses for several repos.
4. Weak: the repo's `.claude/settings.json` hooks and permission rules no
   longer load at start. The user accepted this cost when approving the
   design ([spec](../design/notifications/spec.md), decision 13).

## Alternatives

### Keep the repo at the root and trust each workspace by itself

**Pros**

- The repo stays the project, with its settings and hooks.
- [0101](0101-trust-every-workspace.md) writes that trust anyway.

**Cons**

- Every one-repo session depends on `ws` having written the entry. If that
  write fails, the session is refused even in a trusted workspaces folder.

### Recognise the new layout without a new key

**Pros**

- No version bump, so an older `ws` still reads the record.

**Cons**

- It can't be done: an older or newer `ws` reads the record as an 0028
  workspace, looks for the session in `<workspace>/<repo>`, doesn't find it
  there, and trusts the wrong directory.

## Consequences

- Scripts and prompts that assume the working directory is the repo break for
  new workspaces. `ws`'s own review task, review prompt and implementer role
  change with this ADR; a user's own roles need `cd <repo>`.
- An older `ws` can't read a new one-repo workspace. It says "written by a
  newer ws" and leaves it alone.
- `ws` now reads three layouts of a one-repo workspace. The two old ones go
  when their last workspace is removed.
- **Unverified:** what `--add-dir` restores in a `--bg` session. Task T1 of the
  [task list](../design/notifications/tasks.md) measures it.

## References

[^evidence]: Measured 2026-12-23/24, Linux pod, Claude Code 2.1.358, in a scratch `CLAUDE_CONFIG_DIR`: "A git repo below a trusted parent is refused; a plain folder there is accepted."
[^code]: Read in this repo at e90fa37b: `internal/workspace/record.go` (`LegacySubdir`, `readRecord`, `checkVersion`).
[^adddir]: Anthropic, "Configure permissions," *Additional directories grant file access, not configuration*. <https://code.claude.com/docs/en/permissions> (accessed 2026-12-24). "Adding a directory extends where Claude can read and edit files. It doesn't make that directory a full configuration root".
[^0091]: ADR 0091, *Relevant facts*: "a session can't be moved to another directory without losing its transcript".
