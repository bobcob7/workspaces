# ws claude

```
ws claude [--runner claude|ws|claude-headless] [--endpoint <name>] [--claude-config-dir auto|workspace|shared] [--name <name>] [--offline] [--hidden] [--parent <id>|none] [--project <name>] [--env <name>] [--env-scope <name>[,<name>...]] [--context <dir>] [--json] [<spec>...] [-- <claude args>...]
```

Creates a workspace from the repo specs, or an empty one with none, then
starts a Claude Code background session in it. This is how to hand work to another agent.

`ws claude` is for people and the desktop app. Agents use
`ws machine spawn` to start a helper; see `ws llm machine spawn`.

## When to use it

- To give a task to a new agent in its own copy of the repos. Put the
  prompt after `--`.
- Run inside a workspace, the new one is that workspace's child and is
  removed with it; `--parent none` makes it top-level.
- Remove it with `ws rm` once its work is pushed.

With a prompt, `ws` returns as soon as Claude Code has accepted the
session; the agent keeps working in the background. Without a prompt, on a
terminal and without `--json`, `ws` attaches the terminal to the idle
session (`claude attach`), which is for people. With `--json` or without a
terminal it prints the result instead, leaving the session idle.

With `--runner ws`, the agent runs on `ws`'s own runner instead of Claude
Code, started as `ws machine spawn --runner ws` starts one (ADR 0070). It
needs a prompt after `--`, takes only `--model` after it, and never attaches.
The output is the same, with `runner`, `model` and `ws_runner` filled in.

`--runner claude-headless` runs the agent as `ws machine spawn --runner
claude-headless` does (`claude -p` held by the `ws` daemon; see `ws llm machine
spawn`). Like `ws`, it needs a prompt after `--`, takes only `--model` after
it, never attaches, and takes no `--endpoint`. Only `--runner claude` attaches.

With `--env <name>`, the workspace and its agent are created on that
environment (`ws env list`), by `ws` running there, not on this machine. It
returns once the agent has started and never attaches. After `--` only a
prompt and `--model <m>` are accepted (`usage` otherwise). `--env local` is
the same as no `--env`. A workspace's `--parent` is an id on one
environment: given without `--env`, a parent found only on one environment
runs the child there; found on several, pass `--env`. The default parent
(the workspace `ws` runs in) isn't used when `--env` names a remote environment.

`--env-scope <name>[,<name>...]` grants the new workspace a scope: the
environments it may start children on, besides its own. Each name is `local`
or an enrolled environment (`ws env list`). Without it the scope is
`[environments] default_scope` in config.toml, and with neither the workspace
is on this machine alone. A workspace started with `--parent`, or inside a
workspace, inherits its parent's scope instead. Inside a workspace, `--env`
and `--env-scope` are refused (`usage`): an agent starts children on another
environment with `ws machine spawn --env`, and never grants a scope.

`--env-scope` naming only the agent's own environment (for example
`--env=linux-server --env-scope=linux-server`) grants nothing more and skips
`default_scope`.

Everything before `--` is a repo spec, so the prompt must come after `--`.
Everything after `--` goes to `claude`: the prompt, and options such as
`--model opus` or `--permission-mode`, unchanged but for two. `ws` passes its own
`--settings` (`{"worktree":{"bgIsolation":"none"}}`), so you may give one inline
JSON object, merged with it (objects merge, `ws`'s value wins on a clash). A
second `--settings`, a value that isn't one JSON object, a settings file path,
or a value over 64 KiB is refused (`usage`).

A `claude` (background) agent on this machine also gets `--disallowedTools=AskUserQuestion`, since
Claude's own question dialog can't be answered from the apps: it asks with `ws
machine ask` instead (`ws llm machine ask`). A `--disallowedTools` of yours is
kept, and the two add up. An agent on an environment, a loop run or review
there included, keeps the tool.

A `--runner claude-headless` agent on this machine gets the same flag, on its
first start and on a resume. It asks the same way: `ws machine ask` without
`--wait`, then it ends its turn, and the answer arrives as a message that
starts its next turn. A top-level agent asks the person; a child asks its
parent.

`ws` also appends its own text to the system prompt:

- With exactly one repo, where the repo is.
- For a `claude` agent on this machine, how to ask: a top-level agent asks the person,
  a child asks its parent, and a loop run finishes as `BLOCKED`.
- For a `claude` agent on this machine, not to work around a denied action.

So `ws` takes your `--append-system-prompt` and `--append-system-prompt-file`
and passes their texts, after its own, in a
private file kept in the workspace's state. There each file must be a regular
file of at most 64 KiB (so not `/dev/stdin`), a relative one read from the
workspace directory, or it is `usage`. With nothing of its own to add (an agent
on an environment with several repos or none), both options reach `claude` as
you wrote them. The session is named after the
workspace id, and its working directory is the workspace directory. With
exactly one repo, the repo is in a subdirectory named after it, which is its
`path`. An older one-repo workspace keeps the layout it was made with: the
repo is the workspace directory itself, or the session runs inside the repo's
subdirectory. `ws` marks the
workspace directory trusted in Claude Code's config, whether or not the
workspaces root is trusted, when it starts the agent and before every
restore, restart, continue and typed message, so no person has to accept a
trust prompt. It writes no trust for a directory reached through a symlink
below the workspaces root. A warning says when it couldn't trust the
directory.

Creating the workspace: each spec is resolved, cloned into the cache or
fetched, and its ref checked out. If anything fails, including Claude Code
refusing to start, the workspace is removed, so nothing is left behind.

After it starts, follow the agent with `claude logs <session>`, talk to it
with `claude attach <session>`, and stop it with `claude stop <session>`.
Its workspace stays, even after it finishes, until the session is deleted
(`claude rm <session>` or `ws rm <id>`).

## Flags

| Flag            | Meaning                                                     |
| --------------- | ----------------------------------------------------------- |
| `--name <name>` | Name the workspace. The name is shown by `ws list` and can be changed with `ws rename`; the id is made from it once: lowercased, accents dropped, other characters become `-`, and 8 random hex digits added (`"Fix Login"` → `fix-login-d8efb24f`). Without it the id is generated, like `ws-20261018-k3f9qa` |
| `--offline`     | Don't fetch; use the cache as it is. Uncached repos and refs fail |
| `--hidden`      | Hide the workspace: `ws list` shows it only with `-a`, and the desktop app keeps it in a collapsed Hidden group that doesn't count as waiting for input. For helpers the user needn't follow; see `ws llm hide` |
| `--no-peer-tools` | Start the session without Claude Code's own `SendMessage` and `ListAgents`; set by `ws machine spawn` for its children, and by an environment for one started there |
| `--parent <id>\|none` | The workspace this one is removed with; default: the workspace you run `ws` in, so a helper you start is yours. `none` for work meant to outlive you |
| `--project <name>` | Set the wiki project of the new workspace, creating the project if needed; `--project ""` clears it. Local workspaces only |
| `--env <name>` | Run it on this environment (`ws env list`); default: local, or the parent's. See above |
| `--env-scope <name>[,<name>...]` | The environments it may start children on (`ws env list`, or `local`); repeatable. See above |
| `--runner claude\|ws\|claude-headless` | Which agent runs it: Claude Code (the default), `ws`'s own runner, or headless Claude Code under the daemon (see `ws llm machine spawn`). A `ws` or `claude-headless` agent needs a prompt and can't be attached; after the prompt only `--model <alias or id>` is accepted |
| `--endpoint <name>` | With `--runner ws`, another endpoint from config.toml   |
| `--claude-config-dir <mode>` | The Claude Code config directory the session runs under: `auto` (own directory when signed in there, else shared with a warning), `workspace` (own directory, else `claude_signed_out`) or `shared` (yours). Default: `WS_CLAUDE_CONFIG_DIR`, then `[claude] config_dir`, then `auto`. Linked entries (hooks, skills, agents, commands, plugins, credentials) are shared read-write with your config |
| `--context <dir>` | Copy `<dir>/trusted.md` and `<dir>/untrusted.md` (regular files, at most 1 MiB each; see `ws review context`) into the new workspace's `.ws-context/` (mode 0700, files 0600) before Claude starts. Local `--runner claude` only |
| `--json`        | Print the result as JSON                                    |

## JSON output

```json
{
  "id": "fix-login-d8efb24f",
  "session": "e8cdf5d8",
  "path": "/Users/me/Library/Application Support/workspaces/workspaces/fix-login-d8efb24f",
  "repos": [
    {"id": "github.com/bobcob7/buff-bear", "path": "buff-bear",
     "ref": "main", "ref_kind": "branch", "commit": "3f2a9c1e4b…"}
  ],
  "warnings": [],
  "runner": "claude", "model": null, "ws_runner": null
}
```

- `id`: the workspace id. `session`: the Claude Code session id, for
  `claude logs`, `claude attach`, `claude stop`, and `claude rm`.
- `path`: the workspace; each repo is in `path/<repo path>`.
- `ref_kind`: `branch`, `tag`, `commit`, or `cache-branch` (a branch
  published to the cache, from the spec `<repo>@cache:<name>`). `ref` is the
  default branch's name when the spec gave none.

- `environment`: only with `--env` (or a parent on an environment): the
  environment's name. The other fields are the remote's, so `path` is a
  path on that machine.

Without `--json`: `<id>  <session>  <path>` on one line, with `  (on <name>)`
added for an environment.

## Exit codes

| Situation                                              | Error code         | Exit |
| ------------------------------------------------------ | ------------------ | ---- |
| An unparsable spec, the same repo twice, two repos with the same name, or a repo named `.claude`, `.ws-out`, `.ws-wiki`, `.ws-context` or `.ws-artifacts` (any case) | `usage`, `spec_invalid` | 2 |
| `--settings` after `--` given twice, not one inline JSON object, a file path, over 64 KiB, or with `hooks` that isn't an object of lists | `usage` | 2 |
| `--append-system-prompt` or `-file` after `--` with no value, or, when `ws` appends text of its own, a file that can't be read, isn't a regular file or is over 64 KiB | `usage` | 2 |
| `--runner` other than claude, ws or claude-headless; `--runner ws` or `claude-headless` with no prompt after `--`, or other arguments after it; `--endpoint` without `--runner ws` | `usage` | 2 |
| `--context` with a missing, symlinked, non-regular or oversized file, or with `--env` or a `--runner` other than claude | `usage` | 2 |
| `--claude-config-dir` with `--env` or `--runner ws`, or a value other than `auto`, `workspace` or `shared` | `usage` | 2 |
| `--endpoint` not in config.toml                        | `endpoint_unknown` | 3    |
| `--model` not served by the endpoint                   | `model_not_served` | 3    |
| Endpoint unreachable, or the model can't use tools     | `endpoint_unreachable`, `model_without_tools` | 1 |
| The runner wrote no status in time                     | `runner_failed`    | 1    |
| The daemon isn't available                             | `daemon_unavailable` | 1  |
| `[runner]`, `[endpoints]` or `[models]` is invalid     | `config_invalid`   | 1    |
| `--name` has no letters or digits, or a control character | `name_invalid`  | 2    |
| Repo not found, or a short name matches several        | `repo_not_found`, `repo_ambiguous` | 3 |
| Ref not found                                          | `ref_not_found`    | 3    |
| No free id after several random suffixes               | `workspace_exists` | 4    |
| Fetch or clone failed                                  | `fetch_failed`, `clone_failed`, `git_failed` | 1 |
| `claude` isn't on `PATH`                               | `claude_missing`   | 1    |
| Claude Code refused the workspace directory as untrusted: `ws` couldn't write the trust, or Claude Code didn't accept it; `details.directory` is that directory | `claude_untrusted` | 1 |
| Claude Code isn't signed in for the workspace's own config directory, with `--claude-config-dir workspace` (or `claude.config_dir = "workspace"`) | `claude_signed_out` | 1 |
| `--env` or `--env-scope` names no environment          | `environment_unknown` | 3 |
| `--env` or `--env-scope` inside a workspace            | `usage`            | 2    |
| `--env` with a `--parent` found nowhere                | `workspace_not_found` | 3 |
| `--parent` found on several environments without `--env` | `usage`          | 2    |
| The environment is offline, or the daemon hasn't heard from it; `details.environment` | `environment_offline` | 1 |
| The environment's `ws` is too old for the operation    | `environment_outdated` | 1  |
| The environment's OS has no pseudo-terminals (not Linux, macOS, or Windows 10 1809+), so `agent.send` is refused | `platform_unsupported` | 1 |
| `--parent` is local or on another environment than `--env`, or a remote `--parent` with `--env local` | `environment_mismatch` | 4 |
| An error on the environment (for example `repo_not_found`) keeps its code, with `details.environment`; a code this `ws` doesn't know is `internal` with `details.remote_code` | as the remote's | |
| `claude` is older than 2.1.302, or `claude --bg` failed; `details.stderr` has its output | `claude_failed` | 1 |

On `claude_untrusted`, give the person the error message; don't try to work
around it, and don't ask them to run `claude` in `details.directory`, which
is removed with the workspace. The message says why `ws` couldn't trust the
directory (for example, Claude Code's config can't be read or parsed), so
they can fix that and run the command again. If it says `ws` had trusted the
folder, they should report a bug, with the output of `claude --version`.

## Examples

```console
# Hand off a task; keep the session id
$ ws claude --json --name fix-login buff-bear -- "Find why login fails on empty passwords and fix it"

# An agent in an empty workspace, for work that needs no repo
$ ws claude --json --name notes -- "Draft release notes from these issues: ..."

# Several repos at given refs, with a model choice
$ ws claude --json buff-bear@feat/new-thing bobcob7/api@v2.1.0 -- --model opus "Update the client for the new API"

# Follow it, then remove it once its work is pushed
$ claude logs e8cdf5d8
$ ws rm --json fix-login-d8efb24f
```
