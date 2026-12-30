# ws machine spawn

```
ws machine spawn [--runner claude|ws|claude-headless] [--endpoint <name>] [--claude-config-dir auto|workspace|shared] [--name <name>] [--offline] [--hidden]
                 [--env <name>] [--env-scope <name>[,<name>...]]
                 [--role <name> [--var KEY=VALUE]...] [--result-schema PATH|-] [<spec>...] -- "<prompt>" [<claude args>... | --model <m>]
```

Creates a workspace from the repo specs, or an empty one with none, and
starts an agent in it, as your child: a Claude Code background agent, as
`ws claude --json --parent <your workspace>` does, or with `--runner ws`
`ws`'s own runner (see Runners). Removing your workspace removes it.

## When to use it

- To give a task to a helper agent in its own copy of the repos. Keep the
  returned `id`, wait for it with `ws machine wait <id>` as a background
  command, and follow it with `ws machine logs <id>`.
- With `--role`, to start a child from a stored role: `implementer`,
  `reviewer`, `verifier`, or one the user added (`ws machine roles`). The
  role gives the prompt, the model, and the verdicts the child records
  with `ws machine result`.
- With `--result-schema <file|->` (or a role's `result_schema`), to have the
  child's verdict come with data that matches a JSON Schema: `spawn` checks
  the schema first, and the child records the data with `ws machine result`.
- Remove it with `ws machine rm` once you've used its result.
- Not to run something yourself: work in your own workspace instead.

Everything before `--` is a repo spec. Everything after `--` goes to
`claude` unchanged; the first argument is the prompt, so `spawn` never
attaches a terminal. Options for `claude`, such as `--model opus`, follow
the prompt. `--settings` is refused there. `ws machine spawn` returns as
soon as Claude Code has accepted the session; the agent keeps working in
the background.

Without `--role`, the prompt is required. Ask the child to finish with
`ws machine result PASS --file -` (the report on stdin) or `--file <path>`,
or `FAIL` in place of `PASS`, so `ws machine wait` can tell you how it went.
Copy this into the prompt: "As your last step run
`printf '<one-line report>\n' | ws machine result PASS --file -`, or `FAIL` if
you could not finish." The report is never an argument. For a child that runs
long, also ask it to run `ws machine progress set --name <short name> --total <n>`
and `ws machine progress step`, so `ws machine wait` and `children` show its progress.

## Environments

Your scope is the environments you may start children on: `ws machine envs`
lists it. A child started without `--env` (or with your own environment's
name) runs on this machine, and its scope is yours, or narrowed with
`--env-scope`. It can't be wider than yours. With `--env <name>` for another
environment in your scope, the child runs there, and the output says so:
`environment` is its name and `scope` the environments it may use. Its scope
always contains its own environment. `--env local` from a remote environment
isn't supported yet. A child can't grant itself a wider scope: a person grants
it with `ws claude --env-scope` or `[environments] default_scope`.

## Roles

With `--role <name>`, the role's prompt template is rendered with each
`--var KEY=VALUE`, and is the prompt. `ws machine roles show <name>` lists
its `vars`: each `{{.Vars.KEY}}` in its prompt must be given, and a key it
doesn't list is refused. The prompt after `--` is then optional; when
given, it's appended after a blank line, for example review feedback to
address. `claude` gets the role's `--model` and arguments before yours, so
a `--model` after the prompt overrides the role's. To pass `claude`
arguments without an extra prompt, give an empty one: `-- "" --model opus`.

## Runners

A child runs on Claude Code (`claude`, the default) or on `ws`'s own
runner (`ws`), which drives another model, such as one served by LM
Studio, Ollama or llm-router. `--runner` chooses. Without it, `runner.roles.<role>.runner`
in `config.toml` chooses for `--role`, and otherwise it's `claude`. Your
output's `runner` says which one started, and `model` which model.

A `ws` child uses `--model <m>` after the prompt, a model name from
`config.toml` such as `qwen9b`, or a model id as the endpoint lists it
(`qwen/qwen3.5-9b`), or else the role's or the default model;
no other `claude` arguments are accepted. `--endpoint` sends it to another
configured endpoint. Before anything is created, spawn checks that the
endpoint answers, serves the model, and, when the endpoint can say, that
the model supports tools. A failure is an error and nothing is started
in its place; `ws` never switches a child to another runner, before or
during its run. Decide yourself, for example by spawning the task again
with `--runner claude`. A `claude` child (the default) never needs the
daemon or an endpoint. When a `ws` child's endpoint fails
mid-run, it re-reads `config.toml` before each retry and moves to the
endpoint its model now names there, after the same checks. `ws`'s background service, the `ws`
daemon, starts and watches the child; spawn starts the daemon when it isn't
running.

A `claude-headless` child runs Claude Code too, but as `claude -p` with
stream-json, with the `ws` daemon holding its pipes, not as a `--bg` session:
`claude agents`, `claude attach` and `claude logs` don't show it. Read its
log with `ws machine logs <id>`. It needs Claude Code 2.1.337 or newer
(`claude_too_old` below that). It uses a minimal profile (no `CLAUDE.md`, user
hooks, MCP servers or skills of yours), runs unattended with a permission policy,
and is resumed when the daemon restarts (a turn cut off then is recorded as interrupted). It uses `--model <m>` after the
prompt, as a `ws` child does, and no other `claude` arguments. Its credential
is `ANTHROPIC_API_KEY` or `CLAUDE_CODE_OAUTH_TOKEN` in the daemon's
environment, else the file `WS_CLAUDE_TOKEN_FILE` names, else
`CONFIG_DIR/state/.claude-oauth-token` (mode 0600), else the Claude Code login
of the config dir. Its permission policy is `strict` unless a role says otherwise: only a short
allow list of exact commands (`git status`, `go test`, `make test`, ...) runs,
a chained command runs only if every part is allowed, and the config dir and
every path outside the workspace are denied, so a denied call is an event, not
a prompt: choose another way. `strict` guards against accidents, not a hostile
model: a test file or `Makefile` you write runs with `go test` or `make test`.
A child under `strict` can't pass `--permission-mode`, `--dangerously-skip-permissions`,
`--add-dir`, `--permission-prompt-tool`, `--settings` or similar flags to `spawn`
(`usage`). The policy is in `permission_policy` of `spawn`,
`children` and `wait`. A role sets it with `claude_policy` (`auto`, `accept-edits`
and `bypass` do not enforce the allow list and warn), `claude_allow`,
`claude_deny` and `claude_tools` under `[runner.roles.<role>]`. When it can't go
on, `ws machine wait` ends with the block's reason as `outcome`: `approval`,
`input`, `signed_out`, `limited`, `failed` or `interrupted` (a turn a daemon
restart or a dead `claude` cut off; its message is not resent). A recorded
verdict wins over these, and a child stopped on purpose with no verdict is
`missing`; see `ws llm machine wait`.

A `ws` child records its own verdict, or `ws` records a fail verdict for
it with a report whose first line gives the reason, such as `ws runner:
looping`. Read its log with `ws machine logs <id>`, not `claude logs`. It
can't be attached to. It reads the messages you send it before its next
request, and asks you with its `ask` tool, which waits for your reply
(`ws machine wait` returns with `outcome: "input"`); `send_message` tells you
something without waiting. A `claude-headless` child asks with
`ws machine ask parent` and ends its turn, and your reply starts its next one.

## Flags

| Flag                | Meaning                                                     |
| ------------------- | ----------------------------------------------------------- |
| `--name <name>`     | Name the workspace and derive its id from the name, as for `ws claude` (`"Fix Login"` → `fix-login-d8efb24f`) |
| `--offline`         | Don't fetch; use the cache as it is. Uncached repos and refs fail |
| `--hidden`          | Hide the workspace from `ws list` and the desktop app's default views. Off by default: children show in the tree |
| `--role <name>`     | Start the child from this role                              |
| `--var KEY=VALUE`   | A value for the role's prompt; repeatable; only with `--role` |
| `--runner claude\|ws\|claude-headless` | Which agent runs the child; default from `config.toml` for the role, else `claude` |
| `--endpoint <name>` | An endpoint from `config.toml` instead of the model's own; only with the `ws` runner |
| `--claude-config-dir <mode>` | The Claude Code config the child runs under: `auto`, `workspace` or `shared` (ADR 0085). `usage` with `--env` or `--runner ws` |
| `--env <name>` | Start the child on this environment (`ws machine envs` lists yours); default: this machine. See Environments |
| `--env-scope <name>[,<name>...]` | Narrow the child's scope to these environments; repeatable. Each must be in your scope. See Environments |

Output is always JSON; `--json` changes nothing.

## JSON output

```json
{
  "id": "fix-login-d8efb24f",
  "session": "e8cdf5d8",
  "path": "/…/workspaces/fix-login-d8efb24f",
  "parent": "plan-auth-1a2b3c4d",
  "repos": [
    {"id": "github.com/bobcob7/buff-bear", "path": "buff-bear",
     "ref": "main", "ref_kind": "branch", "commit": "3f2a9c1e4b…"}
  ],
  "warnings": [],
  "role": null,
  "runner": "claude",
  "model": "opus",
  "ws_runner": null
}
```

`repos[].ref_kind` is `branch`, `tag`, `commit` or `cache-branch` (a branch
published to the cache, from the spec `<repo>@cache:<name>`).

For a `claude-headless` child, `session` is its own `rn-…` id, kept by
`children`, `wait` and `ws list` and across daemon restarts, and
`conversation_id` is Claude's conversation uuid (the key is left out for
other children). For a `ws` child, `session` is the runner's id (`rn-…`) and:

```json
"runner": "ws",
"model": "qwen/qwen3.5-9b",
"ws_runner": {"model_alias": "qwen9b", "endpoint": "gpu", "url": "http://gpu-a.inference.svc:1234",
              "api": "openai", "context_tokens": 65536, "mcp_servers": []}
```

`ws claude --json`'s object; `parent` is your workspace's id, `role` the
role's name or `null`, `runner` `claude`, `ws` or `claude-headless`, `model` the model it
runs (for Claude, the `--model` it was started with, or `null` for the
default), and `ws_runner` the model's endpoint for a `ws` child, else
`null`.

## Exit codes

| Situation                                              | Error code         | Exit |
| ------------------------------------------------------ | ------------------ | ---- |
| Run outside a workspace                                | `outside_workspace` | 2   |
| No prompt after `--` without `--role`, or `--settings` after it; from a `strict` claude-headless child, a permission-widening flag after the prompt | `usage`   | 2    |
| `--var` without `--role`, a var the role doesn't list, a key given twice, or a role prompt that doesn't render with the vars given | `usage` | 2 |
| No role has the name                                   | `role_unknown`     | 3    |
| An unparsable spec, the same repo twice, or two repos with the same name | `spec_invalid` | 2 |
| `--name` has no letters or digits, or a control character | `name_invalid`  | 2    |
| Repo not found, or a short name matches several        | `repo_not_found`, `repo_ambiguous` | 3 |
| Ref not found                                          | `ref_not_found`    | 3    |
| No free id after several random suffixes               | `workspace_exists` | 4    |
| Fetch or clone failed                                  | `fetch_failed`, `clone_failed`, `git_failed` | 1 |
| `claude` isn't on `PATH`                               | `claude_missing`   | 1    |
| `claude` is older than 2.1.337, with `--runner claude-headless` | `claude_too_old` | 1 |
| Claude Code refused the workspace directory as untrusted: `ws` couldn't trust it, or Claude Code didn't accept the trust | `claude_untrusted` | 1 |
| Claude Code isn't signed in, with `--claude-config-dir workspace` | `claude_signed_out` | 1 |
| `claude --bg` failed; `details.stderr` has its output  | `claude_failed`    | 1    |
| `--env` or `--env-scope` names an environment outside your scope | `environment_out_of_scope` | 4 |
| `--env` or `--env-scope` names an enrolled environment that `ws env rm` removed, or not enrolled, within the scope | `environment_unknown` | 3 |
| `--env` names an environment that is offline, or its agent is too old | `environment_offline`, `environment_outdated` | 1 |
| `--runner` isn't `claude`, `ws` or `claude-headless`; `--endpoint` with `claude` or `claude-headless`; an argument other than `--model` after a `ws` or `claude-headless` child's prompt | `usage` | 2 |
| The endpoint isn't in `config.toml`; `details.endpoints` lists them | `endpoint_unknown` | 3 |
| No model configured for a `ws` child, or a bad `[models]` or `[endpoints]` entry | `config_invalid` | 1 |
| The endpoint didn't answer; `details.url`, `details.cause` | `endpoint_unreachable` | 1 |
| The endpoint doesn't serve the model; `details.models` | `model_not_served` | 3 |
| The model doesn't support tools; `details.capabilities` | `model_without_tools` | 1 |
| The runner didn't start; `details.log`                  | `runner_failed`    | 1    |
| The `ws` daemon isn't running and couldn't be started; `details.log` | `daemon_unavailable` | 1 |

On `endpoint_unreachable`, `model_not_served`, `model_without_tools` or
`daemon_unavailable`, tell a person, or spawn the child with `--runner
claude`.

`ws` trusts every child's workspace in Claude Code itself, whether or not
the workspaces root is trusted, but not a directory reached through a symlink
below that root. On `claude_untrusted`, give a person the error message,
which says why `ws` couldn't trust the directory or asks for a bug report.
Don't ask them to run `claude` in `details.directory`: it is removed with the
workspace.

## Examples

```console
$ ws machine spawn --name fix-login buff-bear -- "Fix the login bug, push a branch, and open a PR"
$ ws machine spawn buff-bear@feat/new-thing -- "Write tests for the new parser" --model opus
$ ws machine spawn --name t1-impl --role implementer --var TASK=T1 --var TASKS=docs/design/x/tasks.md \
    --var BASE=feat/x --var BRANCH=feat/x-t1 buff-bear@feat/x
$ ws machine spawn --name t1-review --role reviewer --var TASK=T1 --var TASKS=docs/design/x/tasks.md \
    --var BASE=feat/x buff-bear@feat/x-t1
$ ws machine spawn --name x-verify --role verifier --var BRANCH=feat/x --var CHECKS="make lint; make test" buff-bear@feat/x
$ ws machine spawn --runner ws --name x-verify --role verifier --var BRANCH=feat/x --var CHECKS="make test" buff-bear@feat/x
$ ws machine spawn --runner ws --endpoint gpu --name t2-impl --role implementer --var TASK=T2 \
    --var TASKS=docs/design/x/tasks.md --var BASE=feat/x --var BRANCH=feat/x-t2 buff-bear@feat/x -- "" --model qwen9b-think
```
