# ws claude

Create a workspace and start a Claude Code background agent in it.

## Synopsis

```
ws claude [OPTIONS] [<SPEC>...] [-- <CLAUDE ARGS>...]
```

## Description

Creates a workspace from the repo specs ([Creating a
workspace](README.md#creating-a-workspace)), or an empty one when there are
none, then runs, in the workspace directory:

```
claude --bg -n <workspace id> --settings '{"hooks":…,"worktree":{"bgIsolation":"none"}}' <CLAUDE ARGS>...
```

For a workspace on this machine, `hooks` adds one `PermissionDenied` command
hook, `'<ws>' machine hook permission-denied` (`<ws>` is the path of the `ws`
that started it, timeout 10 s). It reads the hook's input, stores a
`blocked_action` item for the person ([ws message](ws-message.md)), prints
nothing and exits 0. A workspace made for another machine gets no hooks. Your
own `--settings` hooks are kept, with `ws`'s after them in each event's list; a
`hooks` that isn't an object of lists is `usage`.

The agent always starts in the workspace directory. With exactly one repo,
the repo is in a subdirectory named after it, such as `buff-bear`
(`"path": "buff-bear"`), and `ws` tells the agent so in an appended system
prompt. An older one-repo workspace keeps the layout it was made with: the
repo is the workspace directory itself, or the session runs inside the repo's
subdirectory ([0100](../adrs/0100-single-repo-in-a-subfolder.md)). A new one's
record is version 5, which an older `ws` refuses as written by a newer `ws`.

Because the repo is below the working directory, Claude Code loads only part
of its configuration:

- `CLAUDE.md` and its imports, `.claude/CLAUDE.md`, rules and
  `CLAUDE.local.md` load once the agent reads or writes a file in the repo.
- Its skills load only after the `Read` or `Write` tool has used a file
  there.
- Its settings (deny rules included), `env`, hooks, `.mcp.json`, slash
  commands and agents never load
  ([issue 203](https://github.com/bobcob7/workspaces/issues/203)).

`ws` marks the workspace directory trusted in Claude Code's global config
(`~/.claude.json`, or `$CLAUDE_CONFIG_DIR/.claude.json`) when it starts the
agent, so no one has to accept a trust prompt. See [Trust](#trust).

Everything after `--` goes to `claude`: the prompt, and options such as
`--model` or `--permission-mode`. They arrive unchanged, with two exceptions:
`--settings`, and the two options that append to the system prompt when `ws`
has text of its own to add (both below). The `bgIsolation` setting makes
Claude edit the workspace's repos directly instead of trying to create its
own worktree ([0015](../adrs/0015-workspace-lifetime-follows-session.md)).
`--settings` can't be among them: Claude Code keeps only the last
`--settings`, so yours would silently replace `ws`'s. Put your settings in a
settings file, such as `~/.claude/settings.json`, instead
([0024](../adrs/0024-claude-code-client.md)).

For a `claude` (background) agent on this machine `ws` passes `--disallowedTools=AskUserQuestion`,
since Claude's own question dialog can't be answered from the apps
([0103](../adrs/0103-claude-questions-through-ws.md)). Your own
`--disallowedTools` is kept: `claude` adds the two up. An agent on an
environment, a loop run or review there included, keeps the tool.

A `claude-headless` agent on this machine gets the same flag, on its first
start and on a resume. It asks the same way: `ws machine ask` without `--wait`,
then it ends its turn, and the answer arrives as a message that starts its next
turn. A top-level agent asks the person; a child asks its parent.

`ws` also appends its own text to the system prompt:

- With exactly one repo, where the repo is.
- For a `claude` agent on this machine, how to ask with
  [`ws machine ask`](ws-machine.md): a top-level agent asks the person, a child
  asks its parent, and a loop run finishes as `BLOCKED`.
- For a `claude` agent on this machine, not to work around a denied action.

`claude` keeps only the last of a repeated option. So `ws` takes your
`--append-system-prompt` and `--append-system-prompt-file` (either spelling,
repeated or not), joins their texts after its own with blank lines, and
passes the result as one `--append-system-prompt-file`: `system-prompt.md`,
mode 0600, in the workspace's state directory, removed with the workspace. A
file's content so never appears in `claude`'s arguments, which other users can
see and `ws` logs and prints in errors. Each file must be a regular file of at
most 64 KiB, so not `/dev/stdin` or a pipe, and a relative path is read from
the workspace directory. `ws` reads it once, at the start. With nothing of its
own to add (an agent on an environment with several repos, none, or an older
layout), `ws` passes both options to `claude` as you wrote them.

- **With a prompt**, `ws` waits only until Claude has accepted the session,
  then prints the workspace id, the Claude session id, and the workspace
  path, and exits. The agent keeps running in the background.
- **Without a prompt**, when Claude reports the session as idle and stdin
  and stdout are a terminal, `ws` prints one line on stderr with the
  workspace id and path (none with `--quiet`), then becomes
  `claude attach <id>` in this terminal; stdout stays empty. Leaving it
  (Ctrl+Z) keeps the session running, and `ws` exits with
  `claude attach`'s status. Without a terminal, with `--json`, or after
  Ctrl-C or a hangup during the start, `ws` prints the result as it does
  with a prompt ([0025](../adrs/0025-ws-claude-session-hand-off.md),
  proposed).

If Claude can't start the session, `ws` removes the workspace and exits
non-zero, so nothing is left behind. Once `claude --bg` has started, Ctrl-C
doesn't stop it, and closing the terminal (SIGHUP) doesn't stop `ws` until
the session is recorded: `ws` waits for its answer, so it never loses track
of a session Claude accepted, then prints the result instead of attaching.
Ctrl-\\ still stops `ws` if `claude --bg` hangs; a session left that way is
removed with its workspace once the workspace counts as abandoned
([0025](../adrs/0025-ws-claude-session-hand-off.md)).

The agent shows up in `claude agents` under the workspace id (`--name "Fix
Login"` lists as something like `fix-login-d8efb24f`; renaming the
workspace with [`ws rename`](ws-rename.md) doesn't change it). Follow it
with `claude logs <id>`, talk to it with `claude attach <id>`, and stop it
with `claude stop <id>`. The workspace stays until the session is deleted
(`claude rm <id>`, agent view, or [`ws rm`](ws-rm.md)), even after the agent
has finished, so the conversation can be reviewed next to the code.

Environment variables set when running `ws claude` don't reach the agent:
Claude Code runs it under its own background service, which has the
environment of whatever started it. To give agents a new environment, run
[`ws restart`](ws-restart.md). The agent's working directory is the
workspace.

## Environments

With `--env <name>`, `ws` asks the environment's agent to create the
workspace and start the agent there, on that machine, and prints the result
([remote environments](../adrs/0072-remote-environments.md); the names are
`ws env list`'s). `--env local`, or no `--env`, runs here. The remote path
never attaches: it returns once the agent has started, and `ws` prints the
result. Both `--runner claude` and `--runner ws` work there, and so do `--name`,
`--hidden`, `--offline`, `--parent` and `--endpoint`. After `--` only a
prompt and `--model <m>` are accepted (`usage` otherwise), and a prompt for a
Claude agent can't start with `-`, since `claude` would read it as a flag
(`usage`).

`--parent` on a remote start is an id on that environment:

- Given with `--env`, the parent must be in that environment's last snapshot
  (`ws list --env <name>`); the agent checks again and is the authority.
  Found only locally or on another environment: `environment_mismatch`
  (exit 4), and nothing is sent. Nowhere: `workspace_not_found` (exit 3).
- Given without `--env`, a parent found in exactly one environment's
  snapshot runs the child there, so children inherit the environment. Found
  in more than one, `usage` asks for `--env`. A parent that is only local
  works as it always has.
- The default parent, the workspace `ws` runs in, is dropped with the warning
  `not a child of <id>: it runs on <name>` when `--env` names a remote
  environment. Only an explicit `--parent` can be a mismatch.

The JSON output is the remote's own `--json` object, with paths on the
remote, and `"environment": "<name>"` added. A local start prints no
`environment`, so its output doesn't change. An error from the agent keeps
its code and exit code, with `details.environment` added. A code this `ws`
doesn't know becomes `internal`, with `details.remote_code`.

A request that gets no answer in time fails `environment_offline` with
details `reason: "timeout"`. The operation may still have run, so check
`ws list --env <name>` before starting again. Its timeout is 10 minutes for
the create, and the agent deduplicates on a request id, so a resent request
doesn't create a second workspace
([0072](../adrs/0072-remote-environments.md), D4).

## Options

| Option          | Description                                                 |
| --------------- | ----------------------------------------------------------- |
| `--name <name>` | Workspace name, shown by `ws list` and changed with [`ws rename`](ws-rename.md); the id derived from it, with a random suffix, also names the session |
| `--offline`     | Don't fetch; use the cache as-is                            |
| `--hidden`      | Hide the workspace from `ws list` (without `-a`) and the desktop app's default views; for helpers started by scripts or agents. See [`ws hide`](ws-hide.md) and [0043](../adrs/0043-hidden-workspaces.md) |
| `--no-peer-tools` | Start the session without Claude Code's own `SendMessage` and `ListAgents`; set by `ws machine spawn` for its children, and by an environment for one started there |
| `--parent <WORKSPACE>\|none` | The workspace this one is removed with ([0044](../adrs/0044-workspace-trees.md)); default: the workspace `ws` runs in, so an agent's helpers are its children; `none` for a top-level workspace |
| `--env <name>`  | Create and run it on this environment (`ws env list`), not here; `local` is this machine. See [Environments](#environments) |
| `--runner claude\|ws\|claude-headless` | Which agent runs it: Claude Code (the default), `ws`'s own runner, or `claude-headless`, headless Claude Code under the daemon (needs a prompt, never attaches, takes no `--endpoint`; see [ws machine](ws-machine.md)) ([0070](../adrs/0070-runner-agents-for-people-and-loops.md)) |
| `--endpoint <name>` | With `--runner ws`, another endpoint from `config.toml`; `usage` without it |
| `--claude-config-dir <mode>` | auto, workspace or shared: the Claude Code config directory the session runs under ([0085](../adrs/0085-per-workspace-claude-config.md)); default: `WS_CLAUDE_CONFIG_DIR`, then `[claude] config_dir`, then `auto`. `usage` with `--env` or `--runner ws` |
| `--project <name>` | Set the new workspace's wiki project (`""` clears it); a name is created if new. Its wiki pages are in that project's scope. See [`ws wiki`](ws-wiki.md) |
| `--json`        | Print `{"id", "session", "path", "parent", "repos", "warnings", "runner", "model", "ws_runner"}`, plus `"environment"` with `--env` |

## Runner agents

With `--runner ws`, the agent runs on `ws`'s own runner, not Claude Code,
and no `claude` process is started for it. The start is the one `ws machine
spawn --runner ws` uses: `ws` checks the endpoint and model with the daemon
first, so a failed check fails the command with its code and creates nothing,
then creates the workspace, and starts the runner with the prompt
([0070](../adrs/0070-runner-agents-for-people-and-loops.md)). A prompt after
`--` is required, and only `--model <m>` may follow it; the agent can't be
attached, so `ws` always prints the result. The model is `--model`, else
`runner.model`. Without `--runner ws`, `ws claude` runs as it always has, with
no daemon and no `[runner]`, `[endpoints]` or `[models]` tables
([0071](../adrs/0071-claude-code-default-runner-as-peer.md)).

The JSON output gains three fields: `runner` (`"claude"` or `"ws"`), `model`
(a Claude agent's `--model`, a ws agent's model id, or `null`), and `ws_runner`
(`null` for a Claude agent, else the alias, endpoint, URL, API, context size
and MCP servers the runner uses).

## Trust

Claude Code refuses to start in a directory you haven't trusted, so `ws`
trusts each workspace itself
([0101](../adrs/0101-trust-every-workspace.md)). You don't have to trust
the workspaces root, `$CONFIG_DIR/workspaces`, or anything else first.

- `ws` writes the trust for the workspace's session directory only, whether
  or not the workspaces root is trusted: at creation, and again before every
  `ws restore`, `ws restart`, `ws continue` and typed message. An entry that
  says `false` is set to `true` again.
- That directory must be a plain directory below the workspaces root. `ws`
  writes nothing for one reached through a symlink below the root.
- The write is made under Claude Code's own lock on the file and changes
  nothing else in it. A missing file is created with mode 0600; one that
  can't be read or parsed is left alone.
- `ws` records the trust it adds in `state/<id>/trust`, and takes it back
  when the workspace is removed, however that happens.
- Trusting a directory lets its `.claude/settings.json` allow rules apply. For
  a new one-repo workspace that is the folder above the repo, so the repo's own
  settings, allow and deny rules included, don't load. The agent still follows
  the repo's `CLAUDE.md` and runs its commands, so start agents only on repos
  you trust.

If `ws` can't write the trust, it warns, and the start goes on. If Claude
Code then refuses the directory, `ws claude` fails with `claude_untrusted`
(exit 1) and removes the workspace. The message says why `ws` couldn't trust
the directory, or, if `ws` had trusted it, asks for a bug report with the
output of `claude --version`. The directory is in the error's
`details.directory` with `--json`.

## Examples

```console
# Hand a task to an agent
$ ws claude --name fix-login buff-bear -- "Find why login fails on empty passwords and fix it"
fix-login-d8efb24f  e8cdf5d8  /Users/me/Library/Application Support/workspaces/workspaces/fix-login-d8efb24f

# Several repos, a model choice, JSON for a calling agent
$ ws claude --json buff-bear@feat/new-thing bobcob7/api@v2.1.0 -- --model opus "Update the client for the new API"
{
  "id": "ws-20261018-k3f9qa",
  "session": "5d8d652c",
  "path": "/Users/me/Library/Application Support/workspaces/workspaces/ws-20261018-k3f9qa",
  "repos": [
    { "id": "github.com/bobcob7/buff-bear", "path": "buff-bear",
      "ref": "feat/new-thing", "ref_kind": "branch", "commit": "3f2a9c1e4b..." },
    { "id": "github.com/bobcob7/api", "path": "api",
      "ref": "v2.1.0", "ref_kind": "tag", "commit": "9b1d22a0c7..." }
  ],
  "warnings": []
}

# ref_kind is branch, tag, commit or cache-branch (a branch published to the
# cache, from the spec <repo>@cache:<name>)

# One repo: the agent starts in .../fix-login-d8efb24f, with the repo in ./buff-bear
$ ws claude --name fix-login buff-bear -- "Fix the login bug"
fix-login-d8efb24f  e8cdf5d8  /Users/me/Library/Application Support/workspaces/workspaces/fix-login-d8efb24f

# An agent in an empty workspace, for work that needs no repo
$ ws claude --name notes -- "Draft release notes from the issues I paste in"
notes  7c41b0e2  /Users/me/Library/Application Support/workspaces/workspaces/notes

# Start a session and work with it interactively; Ctrl+Z leaves it running
$ ws claude --name try-it buff-bear
ws: workspace try-it-91b3f0c4 at /Users/me/Library/Application Support/workspaces/workspaces/try-it-91b3f0c4; attaching to Claude Code session 2af7e501

# Review and remove a finished agent
$ claude attach e8cdf5d8
$ ws rm fix-login-d8efb24f
```

## Errors

See also the [workspace creation errors](README.md#creating-a-workspace).

| Situation                                        | Error code         | Exit |
| ------------------------------------------------ | ------------------ | ---- |
| `--settings` among the arguments after `--` given twice, or not one inline JSON object of at most 64 KiB, or its `hooks` not an object of lists | `usage` | 2 |
| `--append-system-prompt` or `-file` with no value, or, when `ws` appends text of its own, a file that can't be read, isn't a regular file or is over 64 KiB | `usage` | 2 |
| `claude` not on `PATH`                           | `claude_missing`   | 1    |
| `claude` older than 2.1.302                      | `claude_failed`    | 1    |
| Claude Code refused the workspace directory as untrusted (see [Trust](#trust)) | `claude_untrusted` | 1 |
| `claude --bg` failed for another reason; its output is shown | `claude_failed` | 1 |
| `--env` names no environment                     | `environment_unknown` | 3 |
| `--env` names an environment that is offline, or didn't answer in time | `environment_offline` | 1 |
| The environment's `ws` is older than this one needs | `environment_outdated` | 1 |
| The environment's OS has no pseudo-terminals (not Linux, macOS, or Windows 10 1809+), so `agent.send` is refused | `platform_unsupported` | 1 |
| `--parent` is on another environment than `--env`, or a local parent with a remote `--env` | `environment_mismatch` | 4 |
| After `--` anything but a prompt and `--model <m>` with `--env`, or a prompt starting with `-` | `usage` | 2 |

## See also

[`ws rm`](ws-rm.md), [`ws restore`](ws-restore.md),
[0014](../adrs/0014-command-set.md),
[0015](../adrs/0015-workspace-lifetime-follows-session.md),
[0024](../adrs/0024-claude-code-client.md),
[0025](../adrs/0025-ws-claude-session-hand-off.md),
[0101](../adrs/0101-trust-every-workspace.md)

## Scopes

`ws claude --env-scope <name>[,<name>...]` grants the agent it starts a set of
environments it may start children on, besides its own. Without the flag,
`[environments] default_scope` in `config.toml` applies. Names are resolved
when granted; an unknown name is `environment_unknown`. Inside a workspace,
`--env-scope` and `--env` are refused with `usage`: an agent never grants a
scope or picks an environment with `ws claude`; it starts children with
`ws machine spawn --env`.

`--env-scope` naming only the agent's own environment (for example
`--env=linux-server --env-scope=linux-server`) grants nothing more and skips
`default_scope`.
