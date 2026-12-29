# Configuration

Where `ws` keeps its files, what `config.toml` may contain, and how both are
found and checked. The decisions behind this are in
[0011](adrs/0011-config-dir.md) (locations),
[0007](adrs/0007-repo-spec-syntax-and-resolution.md) (what the keys do),
[0019](adrs/0019-https-upstream-urls.md) (why there's no protocol key), and
[0054](adrs/0054-settings-all.md) (changing it with `ws config`),
[0061](adrs/0061-hosts-in-config-toml.md) (the `[[hosts]]` list), and
[0085](adrs/0085-per-workspace-claude-config.md) (each agent's Claude Code
config directory).

## The config directory

Everything `ws` stores lives under one directory, `CONFIG_DIR`. It's chosen
in this order:

1. `--config-dir <path>`
2. the `WS_CONFIG_DIR` environment variable
3. the platform default: `os.UserConfigDir()/workspaces`

| Platform | Default `CONFIG_DIR`                                        |
| -------- | ----------------------------------------------------------- |
| macOS    | `~/Library/Application Support/workspaces`                  |
| Linux    | `$XDG_CONFIG_HOME/workspaces`, else `~/.config/workspaces`  |

- An empty value counts as unset: `WS_CONFIG_DIR=` and `--config-dir ""`
  fall through to the next choice, as `XDG_CONFIG_HOME` does.
- A relative path is made absolute against the current directory.
- If none of the three gives a directory (no home directory, for example),
  the command fails and asks you to set `WS_CONFIG_DIR`.

To run `ws` fully isolated, for tests or a sandboxed agent, point it at a
fresh directory:

```console
$ WS_CONFIG_DIR="$(mktemp -d)" ws list
```

### Layout

```
CONFIG_DIR/
  config.toml          settings; see below
  cache/               one bare clone per upstream repo (0008)
  workspaces/          one directory per workspace, your repos and files (0012)
    CLAUDE.md          tells agents to run `ws llm` (0014)
  state/<id>/          ws's records and locks per workspace
    claude/            the agent's own Claude Code config directory (0085)
  reviews/             submitted reviews, by repo and commit (0039)
  review/profiles/     your review profiles, <name>.md (0038, 0042)
  loops/               agent loops, <name>.toml (0048)
  machine/roles/       your ws machine roles, <name>.md (0050)
  artifacts/           files people and agents share, and their comments (0078)
  wiki/                the wiki's local and project pages, caches and conversation records (0088)
  environments/        this ws's remote environments: CA, records, revocations (0074, 0075)
  environment/         on an agent only: its certificate and key (0075)
```

What `ws` keeps under `state/` and `reviews/`, and when, is described in
[Workspace state](state.md). `review/profiles/` is yours: `ws` reads it,
and writes it only when you run `ws review profiles add`, `edit`, or `rm`
([0042](adrs/0042-review-profile-management.md));
[`ws review`](tools/ws-review.md#ws-review-prime) describes the files.
`machine/roles/` is yours too: `ws` writes it only for `ws machine roles
add`, `edit`, and `rm`
([0050](adrs/0050-machine-wait-results-and-roles.md));
[`ws machine`](tools/ws-machine.md#ws-machine-roles) describes the files.

`CONFIG_DIR` and `config.toml` are created by the first command that needs
them. The other entries are created by the commands that use them. On
macOS, `cache/` and `workspaces/` are excluded from Time Machine when
they're created. `tmutil` takes several seconds, so it runs in the
background; a failure shows only with `-v`. The cache
and workspaces must share a filesystem so that workspace clones can hard-link
the cache's objects ([0009](adrs/0009-workspace-repository-remotes.md)),
which is why they're siblings.

## When the config is read

Every command reads `config.toml` before doing anything else, except:

- `ws llm`, `ws help`, `ws completion`, `--help`, and `--version`, which
  never touch `CONFIG_DIR`
- a command whose arguments are wrong: usage errors (exit 2) are reported
  first, so a mistyped command creates nothing on disk

## The generated file

If `config.toml` doesn't exist, `ws` writes this one:

```toml
# ws configuration. Edit it by hand, or with ws config set; ws keeps your comments.

[defaults]
# Owners to try, in order, for a bare repo name that isn't cached,
# for example ["your-name", "your-org"].
owners = []

# Hosts for repo specs without one, such as "owner/name", tried in order;
# the first is the primary host. With none, github.com is used.
# kind is auto, github, or forgejo (read by the desktop app's Reviews).
# Edit with ws config set hosts github.com git.example.com=forgejo
# [[hosts]]
# name = "github.com"
# kind = "auto"

# [review]
# How long ws review wait waits for a review by default.
# timeout = "60m"
#
# Remove a review's agent and workspace once every reviewer has reported;
# its findings are kept.
# remove_finished = true
#
# Override a review profile's when (always, auto, or off), and pin its model.
# [review.profiles.security]
# when = "always"
# model = "opus"
#
# Run some agents on other models (ws llm machine spawn).
# [runner]
# model = "qwen9b"
#
# [endpoints.gpu]
# url = "http://localhost:1234"
# api = "openai"             # OpenAI-compatible chat completions (LM Studio, Ollama, llm-router, vLLM)
#
# [models.qwen9b]
# endpoint = "gpu"
# id = "qwen/qwen3.5-9b"     # as the endpoint lists it; on Ollama: qwen3.5:9b
# context_tokens = 65536     # must match the server's context length for this model
# reasoning = "none"         # thinking off; "" leaves the server's default
#
# [runner.roles.verifier]
# runner = "ws"
```

- **Only `ws config` changes it.** Edit it freely. Apart from creating
  it, `ws` writes it only when you run `ws config set` or `ws config
  unset`, and then changes only the lines of the key you named, keeping
  every comment and other line (see below). To get the default back,
  delete it.
- **It appears whole or not at all.** `ws` writes a temporary file in
  `CONFIG_DIR` and links it into place, so two `ws` commands starting at once
  can't leave a partial file, and neither replaces a file that's already
  there.

## Changing it with `ws config`

[`ws config`](tools/ws-config.md) lists, reads, sets and unsets the keys
below. It is also how the desktop app and Workspace Online edit them in
Settings ([0054](adrs/0054-settings-all.md)).

```console
$ ws config set defaults.owners platform platform/tools me
$ ws config set review.timeout 90m
$ ws config unset review.profiles.security.model
$ ws config list --json
```

A change is checked with the rules below before anything is written. It
is made under a lock on `CONFIG_DIR/config.lock`, and written to a temp
file that is renamed into place, so a reader never sees half a file. A
key written in a form `ws config` doesn't edit, such as a dotted key or
an inline table, fails with `config_uneditable` and leaves the file as
it was.

## Schema

`config.toml` is [TOML](https://toml.io/en/v1.0.0). Every key is optional;
a missing key takes its default, and an empty file means all defaults.

### `[defaults]`

How short repo specs resolve
([0007](adrs/0007-repo-spec-syntax-and-resolution.md)).

| Key      | Type             | Default        | Used for |
| -------- | ---------------- | -------------- | -------- |
| `host`   | string           | `"github.com"` | the old single-host form of [`[[hosts]]`](#hosts). Read as the primary host when `[[hosts]]` isn't set; setting both is an error |
| `owners` | array of strings | `[]`           | for a bare `name`: preferred when it matches cached repos under several owners, and tried in order on each host when it isn't cached |

Rules, checked every time the file is read:

- **`host`** must be a bare host name: not empty, and without spaces, `/`,
  `@`, or `:`. `github.com` and `gitlab.example.com` are fine;
  `https://github.com` and `git@github.com` aren't.
- **Each owner** must be non-empty and without spaces, `@`, or `:`. `/`
  is allowed for nested groups (`gitlab-org/api`), but not at either end or
  twice in a row.
- **Both are lowercased**, since repo ids are lowercase (0007). Repeated
  owners are dropped, keeping the first.

Example, for someone whose repos are mostly on a company GitLab:

```toml
[defaults]
owners = ["platform", "platform/tools", "me"]

[[hosts]]
name = "gitlab.example.com"
```

### `[[hosts]]`

The hosts that repo specs without a host, such as `owner/name`, are tried
on, in order ([0061](adrs/0061-hosts-in-config-toml.md)). Each table is one
host:

| Key    | Type   | Default  | Used for |
| ------ | ------ | -------- | -------- |
| `name` | string | required | a host as it appears in repo ids: letters, digits, `.`, `-`, and an optional `:<port>` (1–65535), such as `git.example.com:3000` |
| `kind` | string | `"auto"` | the forge the desktop app's Reviews uses for this host: `auto`, `github`, or `forgejo`, exactly as written. `ws` checks it and otherwise ignores it |

Rules, checked every time the file is read:

- **`name`** is lowercased, then must be a bare host name with an optional
  port. It can't have a scheme, user, path or spaces.
- **`kind`** must be `auto`, `github` or `forgejo`.
- **A name can be listed once.** A repeated name, after lowercasing, is an error.
- **No other keys.** A `token` is an unknown key, and the error says tokens
  go in `WS_FORGEJO_TOKEN_<HOST>` or Settings › Forges, never in this file.
- **`hosts = []`** is allowed and means not set.

The **effective list** is the `[[hosts]]` tables when there are any;
otherwise `defaults.host` alone, as `auto`; otherwise `github.com`. Its first
entry is the **primary host**. A short spec is tried on each host in this
order. Setting both `defaults.host` and `[[hosts]]` is an error that says to
move the host into the list.

Example, for someone who uses GitHub and a Forgejo server:

```toml
[[hosts]]
name = "github.com"
kind = "github"

[[hosts]]
name = "git.example.com:3000"
kind = "forgejo"
```

### `[review]`

How `ws review` runs reviews ([0038](adrs/0038-review-fans-out-to-profile-subagents.md),
[0039](adrs/0039-ws-review-command.md)).

| Key       | Type     | Default | Used for |
| --------- | -------- | ------- | -------- |
| `timeout` | duration | `"60m"` | how long [`ws review wait`](tools/ws-review.md#ws-review-wait) waits without `--timeout`; a Go duration such as `"90m"` or `"2h"` |
| `remove_finished` | bool | `true` | whether the removal pass removes a review's agent and workspace once its agent is idle or stopped and every profile has submitted ([0045](adrs/0045-finished-reviews-are-removed.md)); the findings are kept either way |

### `[review.profiles.<name>]`

One table per review profile you want to change; `ws review profiles`
lists the names. `ws review start`'s `--profile` and `--auto` replace the
set these choose, but a profile they name still takes its `model` from
here unless the flag gives one.

| Key     | Type   | Default            | Used for |
| ------- | ------ | ------------------ | -------- |
| `when`  | string | the profile's own  | `always`: every review; `auto`: a review whose changed files match the profile's patterns; `off`: only when asked for with `--profile` |
| `model` | string | `""`, the session's | the model of the profile's reviewer subagent: `sonnet`, `opus`, `haiku`, `fable`, a full model id, or `inherit` |

Rules: `timeout` can't be negative; `when` must be `always`, `auto`, or
`off`. A `<name>` that isn't a profile makes `ws review start` fail with
`profile_unknown`.

```toml
[review]
timeout = "90m"

[review.profiles.security]
model = "opus"

[review.profiles.efficiency]
when = "auto"
```

### `[claude]`

Where each agent's Claude Code session keeps its config
([0085](adrs/0085-per-workspace-claude-config.md)).

| Key | Type | Default | Used for |
| --- | ---- | ------- | -------- |
| `config_dir` | string | `"auto"` | `auto`: give each workspace's session its own Claude Code config directory, `state/<id>/claude/`, when Claude Code is signed in there, else share yours with a warning; `workspace`: the same, but fail with `claude_signed_out` instead of sharing; `shared`: every session uses your Claude Code config directory, as before |

The mode is the first set of: `--claude-config-dir <mode>` on `ws claude`
or `ws machine spawn`, the `WS_CLAUDE_CONFIG_DIR` environment variable, this
key, then `auto`. Loop ticks and `ws review start` use the variable and
the key. `ws config list` shows the key only once config.toml has a
`[claude]` table.

**What a separate directory holds.** It is made when the session starts,
from your Claude Code config directory (`$CLAUDE_CONFIG_DIR`, else
`~/.claude`):

- **copied**, so an agent's changes stay its own: `settings.json`,
  `CLAUDE.md`, `keybindings.json`, and `.claude.json` cut down to your
  account, onboarding, `mcpServers`, theme and the trust of the workspace's
  own directory (and of the workspaces root or a folder above it, where
  trusted);
- **linked to yours, shared read-write**: `.credentials.json`, `hooks/`, `agents/`,
  `commands/`, `skills/`, `plugins/`, `output-styles/`, and `projects/`
  and `jobs/`, so transcripts stay where the desktop app and `ws` read
  them;
- **private and new**: history, todos, shell snapshots, file history,
  caches and Claude Code's daemon files.

A change you make to `settings.json` or `CLAUDE.md` reaches agents started
after it, not running ones. A plugin installed by any agent is installed
for all. The linked entries are your own files, not copies: an agent
(which runs as you) that writes to `hooks/`, `skills/`, `agents/`,
`commands/` or `plugins/` through the overlay changes them for every
session, including ones that don't use an overlay. The overlay isolates
Claude Code's settings and state, not these entries. The directory is
deleted with the workspace.

**Sign-in.** Each separate directory runs its own Claude Code background
service (about 170 MiB while the agent runs), started by `ws` with its
environment. A token given only to your shared service, as in Workspace
Online, isn't in an agent's environment, so the children an agent spawns
can't sign in on their own: `auto` then shares your directory and says so in
`warnings`. Put the token in `secrets.env` as `CLAUDE_CODE_OAUTH_TOKEN` (or
`ANTHROPIC_API_KEY`) and `ws` passes it to the agent's service.

On a remote environment the remote's own config.toml and `secrets.env`
decide; `--claude-config-dir` can't be combined with `--env`.

### `[runner]`

| Key | Type | Default | Used for |
| --- | ---- | ------- | -------- |
| `model` | string | none | The default model alias for `ws` agents (children, `ws claude --runner ws`, `ws` loops) |
| `keep_git_tokens` | bool | `true` | Keep `GH_TOKEN` and `GITHUB_TOKEN` in the tools' environment |
| `user_instructions` | bool | `false` | Also load `~/.claude/CLAUDE.md` into the system prompt; an opt-in per machine |

### `[runner.env]`

`NAME = "value"` pairs added to every runner's environment, for example
`METRICS_URL`. Names match `^[A-Z_][A-Z0-9_]*$`. A name ending `_TOKEN`,
`_KEY`, `_SECRET` or `_PASSWORD` is refused: put secrets in `secrets.env`.

### `[endpoints.<name>]`

| Key | Type | Default | Used for |
| --- | ---- | ------- | -------- |
| `url` | string | required | Base URL without `/v1`: `http(s)://host[:port][/path]`, with no user info, query or fragment |
| `api` | string | `"openai"` | The wire protocol: `openai` (OpenAI-compatible chat completions). `ollama`, `openai-responses` and `anthropic` are reserved and refused as not implemented yet |
| `probe` | string | `"auto"` | `auto`, `ollama` or `none`: how preflight learns capabilities and context length |
| `request_timeout` | duration | `"10m"` | One completion, including a cold model load |
| `idle_timeout` | duration | `"90s"` | The longest gap between streamed chunks |

### `[models.<alias>]`

| Key | Type | Default | Used for |
| --- | ---- | ------- | -------- |
| `endpoint` | string | required | An `[endpoints.<name>]` |
| `id` | string | required | The model id on that endpoint, exactly as it lists it (`qwen/qwen3.5-9b`, `qwen3.5:9b`); any non-empty string without control characters |
| `context_tokens` | int | required | The server's context length for it; at least 16384 |
| `max_output` | int | `4096` | Output tokens per request |
| `temperature` | float, as a string | `"0.2"` | Sampling temperature, `0`–`2` |
| `reasoning` | string | `""` | `""` (send nothing: the server's default), `none`, `low`, `medium` or `high` |

### `[runner.roles.<role>]`

| Key | Type | Default | Used for |
| --- | ---- | ------- | -------- |
| `runner` | string | `"claude"` | `claude`, `ws` or `claude-headless`, for `spawn --role <role>` without `--runner` |
| `model` | string | `runner.model` | A model alias |
| `max_steps` | int | per role (implementer 80, reviewer 40, verifier 40, other 60) | Requests per run |
| `timeout` | duration | `"60m"` (reviewer `"30m"`) | Wall-clock limit per run |
| `max_tokens` | int | 4 000 000 (reviewer and verifier 2 000 000) | Prompt plus completion tokens per run |
| `mcp_servers` | strings | `[]` | MCP servers to start |
| `claude_policy` | string | `"strict"` | With `runner = "claude-headless"`: how the child's permission requests are answered. `strict` (the default) denies everything the allow list does not name, and the whole ws config dir. It is a guard against accidents, not a boundary against a hostile model: the child can write a `_test.go` file or a `Makefile` and run it with the allowed `go test` or `make test`; `auto`, `accept-edits` and `bypass` do not enforce the allow list (`auto` lets Claude's classifier approve commands and reads files anywhere) and print a warning when a child starts; `ask` sends each unsettled request to `ws` or a person |
| `claude_approver` | string | `"person"` | With `claude_policy = "ask"`: who answers a request no rule settles. `person` (the default) is the desktop or a person; `parent` sends an `approval_request` to the child's parent, which answers with `ws machine reply <id> --allow` or `--deny`. A request a deny rule matches is denied without asking, and the 10 minute `ask` timeout still denies |
| `claude_send_message` | bool | `false` | For a `--bg` child (`spawn` on `claude`): keep Claude Code's own `SendMessage` and `ListAgents`, which a child otherwise doesn't have. Off, the child can't message other Claude sessions; use `ws machine send`. Applies to a child started on this machine or on an environment; a person's own session, loop ticks and reviews keep the tools. Has no effect on `claude-headless` or `ws` children |
| `claude_allow` | strings | `[]` | With `claude-headless`: permission rules added to the built-in strict allow list, such as `Bash(ls *)`; a rule that runs or reads anything (`git *`, `env`, `curl`, `python3`, `go *`, `make *`) is warned about when a child starts |
| `claude_deny` | strings | `[]` | With `claude-headless`: permission rules added to the built-in deny list; deny rules match command text, so they are best-effort, not a sandbox |
| `claude_tools` | strings | the built-in six (`Bash`, `Read`, `Edit`, `Write`, `Glob`, `Grep`) | With `claude-headless`: the tools the child has. `AskUserQuestion` is never offered, whatever this lists: the child asks with `ws machine ask` |
| `mcp_tools` | strings | `["*"]` | Allowed tools: full `mcp__<server>__<tool>` names or globs |
| `mcp_deny` | strings | `[]` | Globs removed from the allowed tools |
| `mcp_upfront` | int | `8` | MCP tool definitions sent up front; more are reached with `tool_search` |

### `[daemon]`

| Key | Type | Default | Used for |
| --- | ---- | ------- | -------- |
| `resume_on_start` | bool | `true` | Resume `stopped` runners when a daemon starts |

The daemon itself is described in [`ws daemon`](tools/ws-daemon.md).

### `[environments]`

| Key | Type | Default | Used for |
| --- | ---- | ------- | -------- |
| `listen` | string | `"0.0.0.0:8883"` | Where the daemon listens for agents over MQTT with mutual TLS (0074) |
| `enroll_listen` | string | `"0.0.0.0:8884"` | Where the daemon listens for an agent's first contact, enrollment (0075) |
| `api_listen` | string | `"0.0.0.0:8885"` | Where the daemon serves the artifact API to enrolled agents over mutual TLS (0087); `"off"` or `""` starts no listener, and the default applies only when the key is unset |
| `public_name` | string | `""` | The DNS name or IP address agents reach this ws at, in the server certificate and in enrollment codes; the daemon listens only when it's set |
| `renew_before_days` | int | `30` | How many days before expiry an agent renews its certificate, from 1 to 60 |
| `default_scope` | strings | `[]` | Environments every agent a person starts may also start children on (ADR 0082); a person overrides it with `ws claude --env-scope`. The desktop's New agent preselects it, leaving out names that aren't enrolled; duplicates are dropped and at most 64 names are kept, so 63 besides the agent's own environment are preselected, and the dialog and the Rust validator refuse to start above 64. If it can't be read, the dialog warns and the agent starts with its own environment only; the CLI then skips `default_scope`, as an own-environment-only `--env-scope` does |

Each address is `host:port` with a port from 1 to 65535. Changes take
effect when the daemon next starts, or at once for `ws env` through the
running daemon. The table is written by `ws config set`, or by hand.

A `token` key anywhere in these tables is an error: tokens go in
`WS_ENDPOINT_TOKEN_<NAME>` in the environment or `secrets.env`, never in
`config.toml`. A problem in these tables is reported by the runner, `ws
config`, and the daemon, and never stops other commands such as `ws claude`.
`ws config list` shows the runner's fixed keys, and each endpoint, model and
role, only once the file has those tables.

### `[wiki.global]`

The global wiki's server (ADR 0088). Unset `url` leaves the global scope
off. The table is checked when a wiki command needs it: a bad value fails
only the wiki commands with `config_invalid`, and other commands ignore it.

| Key | Type | Default | Used for |
| --- | ---- | ------- | -------- |
| `url` | string | `""` | The server's base URL: `https://`, or `http://` to a loopback host only |
| `ca_file` | string | `""` | PEM bundle that verifies the server; `""` uses the system roots. A relative path is under the config directory |
| `cert_file` | string | `""` | Client certificate for mutual TLS; needs `key_file` |
| `key_file` | string | `""` | Its key; a mode looser than 0600 is a warning |
| `timeout` | duration | `"15s"` | One request, from `1s` to `2m` |
| `cache` | bool | `true` | Keep the offline cache under `wiki/cache/global`, which serves reads when the server is unreachable |

The bearer token is never in `config.toml`: it comes from
`WIKI_GLOBAL_TOKEN` in the environment, or from `secrets.env`, and the
environment wins. A `token` key here is `config_invalid`.

`ws wiki sync` pulls the server's changes into the cache. `ws wiki serve`
runs a reference server over a directory, on loopback without TLS.

### Keys that aren't here

- **Unknown keys are an error**, naming each one, so a typo such as `owner`
  for `owners` is caught rather than silently ignored.
- **There's no protocol setting.** `ws` builds `https://` URLs and leaves
  the protocol to git. To use SSH, set it in git, which also covers every
  other tool ([0019](adrs/0019-https-upstream-urls.md)):

  ```console
  $ git config --global url."git@github.com:".insteadOf https://github.com/
  # or SSH for pushes only
  $ git config --global url."git@github.com:".pushInsteadOf https://github.com/
  ```

## Errors

| Situation | Error code | Exit |
| --------- | ---------- | ---- |
| `config.toml` isn't valid TOML, has a value of the wrong type, an unknown key, or a value that breaks the rules above (including a `claude.config_dir` that isn't `auto`, `workspace` or `shared`) | `config_invalid` | 1 |
| `claude.config_dir = "workspace"` and Claude Code isn't signed in in the agent's own directory | `claude_signed_out` | 1 |
| `CONFIG_DIR` can't be found, created, or read, or the default file can't be written | `internal` | 1 |
| `ws config`: an unknown key, a bad value, or a key set in a form it can't edit | `config_key_unknown`, `config_value_invalid` (exit 2), `config_uneditable` | 1 or 2 |

The message starts with the path of the file at fault, for example:

```
ws: /Users/me/Library/Application Support/workspaces/config.toml: invalid config: unknown keys defaults.protocol
```

With `--json`, the same text is in `error.message`
([0016](adrs/0016-output-contract.md)).
