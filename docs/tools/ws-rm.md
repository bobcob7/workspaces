# ws rm

Remove workspaces and their sessions now.

## Synopsis

```
ws rm [--env <name>] [OPTIONS] <WORKSPACE>...
```

## Description

Each workspace named is removed with its **descendants**, the workspaces
started from it ([0044](../adrs/0044-workspace-trees.md)), deepest first,
each as below. If one can't be removed, it and its ancestors are kept,
the ancestors with `child_kept`, while other branches still go. With
`--keep-children`, the workspace's children become top-level instead and
only the workspace is removed. Every workspace removed is an item in the
output, a descendant with its `parent`; the text marks it `└ `.

For an **agent workspace**, first checks that the recorded session is the
workspace's: if `claude agents --json --all` lists it, its working
directory must be the workspace's directory, or, for a workspace made before
ADR 0091 with one repo in a subdirectory, that repo's directory, with
symlinks resolved ([0091](../adrs/0091-session-in-workspace-directory.md)).
If it's listed in another directory, `ws rm` touches neither the session
nor the workspace and fails that item with `session_mismatch`. Otherwise
it runs `claude stop <id>` and `claude rm <id>`, then deletes the workspace
and its state; a session Claude Code no longer has counts as already
gone. The conversation transcript stays available through
`claude --resume`. `--dry-run` makes the same check.

For a **shell workspace**, refuses while the shell, or anything started from
it, is running. Exit the shell instead; that removes it.

For a workspace whose session **isn't recorded**, refuses while `ws claude`
or `ws shell` is still handing it over (its lock is held); otherwise runs
`claude rm` on each Claude Code session whose working directory is exactly
the workspace (or a legacy one-repo workspace's repo directory), then deletes it
([0025](../adrs/0025-ws-claude-session-hand-off.md)).

If `ws` trusted the workspace directory in Claude Code's config, that
trust is removed with the workspace; if it can't be, `ws rm` warns and
removes the workspace anyway
([0091](../adrs/0091-session-in-workspace-directory.md)).

Git state is ignored: uncommitted changes, unpushed commits, and stashes go
with the workspace ([0015](../adrs/0015-workspace-lifetime-follows-session.md)).
Only directories recorded in a valid `$CONFIG_DIR/state/<id>/workspace.toml`,
directly under the workspace root, are ever deleted
([0012](../adrs/0012-workspace-layout.md)).

You don't need `ws rm` after `claude rm` or deleting the session in agent
view: the workspace is removed, with its descendants, at the start of a later `ws` command (checked
at most once a minute). If that check, at the start of `ws rm` itself,
removes a workspace named on the command line, it is reported as removed
([0026](../adrs/0026-removal-pass-timing.md), proposed).

## Options

| Option      | Description                                   |
| ----------- | --------------------------------------------- |
| `--env <name>` | Remove the workspaces on this environment (`ws env list`), not here; one `workspace.rm` call each. `--dry-run` is refused with it. A remote id given without `--env` is `workspace_not_found`, and the message names the environment |
| `--dry-run` | Print what would be removed, descendants included; `ws rm` itself changes nothing |
| `--keep-children` | Make the workspace's children top-level instead of removing them |
| `--json`    | Print `{"workspaces": [{"id", "parent", "removed", "error"}], "warnings"}`, plus `"environment"` with `--env` |

## Examples

```console
$ ws rm fix-login-d8efb24f
removed  fix-login-d8efb24f  e8cdf5d8

$ ws rm e8cdf5d8          # by Claude session id

$ ws rm --dry-run api-bump-5c01e7a2
would remove  api-bump-5c01e7a2
```

With `--dry-run`, `removed` is `false` for a workspace that would be
removed, and `error` says why one wouldn't. `--dry-run` doesn't stop the
removal pass that every command runs first: a named workspace that pass
removes is reported as removed, with `removed` `true`.

## Errors

| Situation                                     | Error code            | Exit |
| --------------------------------------------- | --------------------- | ---- |
| Workspace not found                           | `workspace_not_found` | 3    |
| Shell workspace with a running shell          | `shell_running`       | 4    |
| Workspace still being handed to its session   | `workspace_busy`      | 4    |
| Its session is listed in another directory; nothing is touched | `session_mismatch` | 4 |
| `claude rm` refused or failed; the workspace is kept | `claude_failed` | 1    |
| Its recorded directory isn't its own under the workspace root; nothing is deleted ([0012](../adrs/0012-workspace-layout.md)) | `internal` | 1 |

With several workspaces, the others are still removed, each result carries
its own `error`, and the exit code is that of the first failure.

## See also

[`ws list`](ws-list.md),
[0012](../adrs/0012-workspace-layout.md),
[0015](../adrs/0015-workspace-lifetime-follows-session.md),
[0026](../adrs/0026-removal-pass-timing.md)
