# 0101. `ws` trusts every workspace, whether or not the workspaces folder is trusted

- Status: Proposed
- Date: 2026-12-24
- Amends: [0091](0091-session-in-workspace-directory.md) D4 and D5, which wrote
  trust only below a trusted workspaces folder.

## Context

### Problem

`ws` marks a workspace trusted in Claude Code's config only when the
workspaces folder, or a folder above it, is trusted. On a machine where nobody
has accepted that dialog, every agent is refused. Should `ws` trust its own
workspaces without that first consent?

### What a solution needs

1. **No agent stops at a trust question** the user has already answered by
   asking `ws` for the workspace.
2. **Only `ws`'s own workspaces are trusted**, never the folder above them or
   any other folder.
3. **Nothing is left behind** when the workspace is removed.

### Relevant facts

- In an untrusted folder, `claude --bg` and `claude respawn` without a terminal
  exit 1 with "Workspace not trusted"[^evidence].
- Typing into the trust dialog declined it and ended Claude, 6 of 6
  times[^evidence].
- `ws` already records each trust it adds in `state/<id>/trust` and takes it
  back on removal (0028, 0091).
- Claude Code doesn't pass a parent's trust into a git checkout: with only the
  workspaces folder trusted, a session inside a repo was refused, 8 of
  8[^probe].
- The session folder's own entry is enough while the folder above is untrusted,
  in both layouts[^probe].
- The user decided it: "Yes, make sure that all workspaces are trusted
  automatically."[^user]

## Decision

**We will write `hasTrustDialogAccepted: true` for a workspace's session
directory at creation, and before every restore, restart, continue and typed
message, without looking at the workspaces folder's trust.** `ws` must not rely
on that trust.

- The directory must be the recorded directory of a workspace `ws` made. Its
  resolved path must be below the resolved workspaces folder; otherwise nothing
  is written and the error is `claude.ErrNotWorkspace`.
- A missing config file is created with mode 0600. An unreadable or malformed
  one is left alone, and the write fails.
- An entry that says `false`, which is how Claude Code records trust that was
  removed, is set to `true` again.
- `ErrParentUntrusted` is removed. A failed write is a warning, as today; the
  start then succeeds or is refused by Claude Code itself.

### Why this option

1. The only state that can refuse a session is written before each start.
2. The check is on the workspace's own path, so no other folder can be passed.
3. The record and the removal don't change.

Weak: where the session runs inside the repo, its hooks and settings run without
the user having seen Claude Code's dialog for it. That was already so for every
such workspace with a trust entry. In a new one-repo workspace they don't load
at all[^probe].

## Alternatives

### Trust the workspaces folder itself, once

**Pros**

- One entry, and Claude Code covers every plain folder below it.

**Cons**

- It also trusts anything else put in that folder, and nothing takes it back.
- It doesn't cover one-repo workspaces made before
  [0100](0100-single-repo-in-a-subfolder.md).

### Keep asking the user once

**Pros**

- Consent stays with Claude Code's own dialog.

**Cons**

- The dialog appears only in a terminal, so on a server the first agent fails.

## Consequences

- `claude_untrusted` becomes rare: it means the write failed, or Claude Code no
  longer accepts it.
- `--add-dir <workspace>/<repo>` is refused unless the repo folder has its own
  entry[^probe]. This decision covers the session folder only. Whether `ws`
  writes a second entry is open: task T6 of the
  [task list](../design/notifications/tasks.md) is on hold.

## References

[^evidence]: Measured 2026-12-23/24, Linux pod, Claude Code 2.1.358, scratch `CLAUDE_CONFIG_DIR`.
[^probe]: Measured 2026-12-24, Linux pod, Claude Code 2.1.358, scratch config folders, a fake model server; `ws`'s trust write was imitated.
[^user]: The user's comment on the approved design, artifact `art-13fba756`.
