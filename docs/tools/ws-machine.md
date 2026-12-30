# ws machine

Commands for agents: start, wait for, list, and remove the workspaces your
own workspace started; record your own verdict; and manage the roles
children are started from.

## Synopsis

```
ws machine spawn [OPTIONS] [--env <name>] [--env-scope <name>]... [--runner claude|ws|claude-headless] [--endpoint <name>] [--role <name> [--var KEY=VALUE]...] [--result-schema PATH|-] [<spec>...] -- "<prompt>" [<claude args>... | --model <m>]
ws machine wait [--any] [--ignore-questions] [--timeout <duration>] <WORKSPACE>...
ws machine result <VERDICT> [--file <path> | --file -] [--data <path> | --data -]
ws machine result --schema
ws machine children [--all]
ws machine logs [--tail <n>] [--format json|text|markdown] [--kinds <k,k>] [--since <seq>] [--follow [--follow-timeout <duration>]] <WORKSPACE>
ws machine search [--child <WORKSPACE>]... [--kinds <k,k>] [--limit <n>] <REGEXP>
ws machine rm [--dry-run] [--keep-children] (<WORKSPACE>... | --all)
ws machine envs
ws machine roles
ws machine roles show <name>
ws machine roles add <name> --description <d> [ROLE FLAGS] (--prompt-file <f> | -)
ws machine roles edit <name> [ROLE FLAGS] [--prompt-file <f> | -]
ws machine roles rm <name>
ws machine memory list
ws machine memory get <KEY>
ws machine memory set [--expect-rev <N>] [--file <PATH> | --file -] <KEY> [<VALUE>]
ws machine memory rm [--expect-rev <N>] <KEY>
ws machine review start [--profile <P>]... [--auto <P>]... [--model <M>] [--focus <TEXT>] [--base <B>] [--again] <PR-URL>
ws machine review wait [--timeout <duration>] <ID>
ws machine publish [--repo <REPO>] [--force] <NAME>
ws machine send <parent|person|WORKSPACE> [--kind instruction|note|cancel|answer] [--subject <S>] [--file <PATH> | --file - | <TEXT>] [--data <PATH>|-] [--reply-to <ID>] [--idempotency-key <K>]
ws machine ask <parent|person|WORKSPACE> [--subject <S>] [--option <O>]... [--expires <DUR>] [--wait <DUR>] [--file <PATH> | --file - | <TEXT>] [--data <PATH>|-]
ws machine reply <MESSAGE-ID> [--file <PATH> | --file - | <TEXT>] [--data <PATH>|-] [--allow | --deny] [--idempotency-key <K>]
ws machine withdraw <ID>
ws machine inbox [--from <WS>] [--child <WS>] [--kind <K>]... [--open] [--all] [--id <ID>] [--thread <ID>] [--since-seq <N>] [--limit <N>] [--wait <DUR>] [--no-mark-read]
ws machine progress set [--name <name>] [--total <n>] [--done <n>] [--note <text>]
ws machine progress step [--by <n>] [--note <text>]
ws machine progress show
ws machine progress reset [--own] [--removed]
ws machine artifact add <PATH|-> [--name <name>] [--title <text>] [--note <text>]
ws machine artifact list [--kind image|markdown|text] [--mine] [--limit <n>]
ws machine artifact show <ID>
ws machine artifact get <ID> [--rev <n>] [--out <dir>]
ws machine artifact put <ID> <PATH|-> [--base-rev <n>] [--note <text>]
ws machine artifact rm <ID>...
ws machine artifact comment list <ID> [--open]
ws machine artifact comment add <ID> (--body <text> | --body-file <path|->) [--reply <thread> | --quote <text> [--line <n>]]
ws machine artifact comment resolve <ID> <THREAD> [--reopen]
ws machine wiki get <REF> [--body] [--out <dir>]
ws machine wiki search <QUERY> [--scope <s>]... [--limit <n>] [--sort relevance|updated|title]
ws machine wiki list [--scope <s>]... [--prefix <path>] [--tag <t>] [--limit <n>]
ws machine wiki create <PATH> <FILE|-> [--scope <s>] [--title <t>] [--tag <t>]...
ws machine wiki update <REF> <FILE|-> [--base-etag <e>] [--title <t>] [--tag <t>]... [--keep-tags]
ws machine wiki mv <REF> <NEW_PATH> [--base-etag <e>] [--no-rewrite]
ws machine wiki rm <REF> [--base-etag <e>]
ws machine wiki links <REF>
ws machine wiki graph [--scope <s>]... [--root <REF>] [--depth <1-3>] [--limit <n>]
ws machine wiki check [--scope <s>]... [--fix-ids]
ws machine wiki scopes
ws machine wiki project
```

## Description

`ws machine` is for agents running in a workspace, and is the only part of
`ws` they run, apart from [`ws review`](ws-review.md) to get their work
reviewed. People and the desktop app use [`ws claude`](ws-claude.md),
[`ws list`](ws-list.md), [`ws rm`](ws-rm.md), and the other commands
([0046](../adrs/0046-ws-machine.md)). `ws llm` tells agents not to run
those, and `ws --help` lists them under "Commands for people and the
desktop app".

Every `ws machine` command acts for the **caller**: the workspace
containing the working directory. Outside a workspace, it fails with
`outside_workspace`. Each command acts only on the caller's
**descendants**, the workspaces it started and theirs
([0044](../adrs/0044-workspace-trees.md)). `roles` is the exception: roles
are the user's configuration, not part of a tree, and `roles` doesn't
need a workspace.

Output is always JSON, as if `--json` were given; `--json` is accepted
and changes nothing. Errors are one JSON line on stderr.

### Results and the root

A child records its verdict with `ws machine result`. The record is kept
in `$CONFIG_DIR/state/<root>/machine/<child-id>/`, where `<root>` is the
top of the child's tree: the workspace reached by following `parent`
until a workspace has none, or its parent is no longer a workspace. So a
result outlives the child's own workspace, and is deleted with the root
([0050](../adrs/0050-machine-wait-results-and-roles.md)).

A result's **outcome** is `pass` or `fail`. It is `pass` when the verdict
is one of the child's pass verdicts: its role's `pass` list, or for a
child started without a role, `PASS` or `APPROVED`. Every other verdict is
`fail`, except a loop run's own `BLOCKED` verdict, whose outcome is
`blocked` ([`ws machine result`](#ws-machine-result)).

The **result object**, used by `wait`, `children`, and `result`:

```json
{"verdict": "PASS", "outcome": "pass",
 "report": "/…/state/orch-1a2b3c4d/machine/t1-impl-d8efb24f/report.md",
 "recorded_at": "2026-11-06T18:04:05Z",
 "data": null, "data_file": null}
```

`report` is the stored copy's absolute path, or `null` when no report was
given. Read it with your file tools. `data` is the child's structured
result data (`ws machine result --data`): inline when it is at most 16 KiB,
else `null` with `data_file` the path of the stored copy; both are `null`
when the child recorded no data.

## ws machine spawn

Creates a workspace and starts a Claude Code background agent in it, as
the caller's child: `ws claude --json --parent <caller>`. Everything
after `--` goes to `claude`; the first argument is the prompt. `spawn`
never attaches a terminal. With `--runner ws` it starts `ws`'s own runner
instead, as described under [Runners](#runners).

| Option              | Description                                                  |
| ------------------- | ------------------------------------------------------------ |
| `--name <name>`     | Name the workspace and derive its id from the name, as for `ws claude` |
| `--offline`         | Don't fetch; use the cache as-is                             |
| `--hidden`          | Hide the workspace from `ws list` and the desktop app's default views. Off by default: children show in the workspace tree |
| `--role <name>`     | Start the child from this role: its prompt template, model, `claude` arguments, and verdicts |
| `--var KEY=VALUE`   | A value for the role's prompt; repeatable; only with `--role` |
| `--result-schema PATH\|-` | A JSON Schema (2020-12) the child's result data must match: a file, `-` for stdin, or inline JSON. Default: the role's `result_schema` in `[runner.roles.<role>]`, else none. See below |
| `--env <name>`      | Start the child on this environment, one `ws machine envs` lists; default: this machine |
| `--env-scope <name>` | Narrow the child's scope to these environments, a subset of yours; repeatable |
| `--runner claude\|ws\|claude-headless` | Which agent runs the child. Default: the role's `runner` in `[runner.roles]`, else `claude` |
| `--endpoint <name>` | With `--runner ws`: another endpoint from `config.toml`, instead of the model's. `usage` with `claude` |
| `--claude-config-dir <mode>` | `auto`, `workspace` or `shared`: the Claude Code config the child runs under ([0085](../adrs/0085-per-workspace-claude-config.md)); `usage` with `--env`, `--runner ws` or `--runner claude-headless` (a headless child always runs on the shared Claude config dir for now; `workspace` is reserved for it) |

Without `--role`, the prompt after `--` is required (`usage`).

**With `--role`:**

1. The role's prompt is rendered as a Go `text/template` with
   `missingkey=error`, with `{{.Role}}` (the role's name) and
   `{{.Vars.KEY}}` for each `--var`. `{{index .Vars "KEY"}}` renders a var
   that wasn't given as empty. Every `--var` key must be one of the role's
   `vars`. Keys are `[A-Za-z_][A-Za-z0-9_]*`, at most 64 bytes; values at
   most 4096 bytes; at most 32 vars; a key given twice is `usage`.
2. The prompt after `--` is optional. When it isn't blank, it is appended
   to the rendered prompt after one blank line (`"\n\n"`), verbatim.
3. `claude` gets, in order: the prompt; `--model <model>` when the role
   has a model; the role's `claude_args`; then the arguments after the
   prompt. A `--model` there overrides the role's. To pass arguments with
   no extra prompt, give an empty one: `-- "" --effort high`.
4. Once the child has started, `spawn` writes its `spawn.toml` (the role,
   model, verdict lists, and vars) under the root. If that fails, it's a
   warning: the child is running, and its result is judged by the default
   verdicts.

Every check in steps 1 and 2 happens before anything is created.

**With `--result-schema`** (or a role's `result_schema`, a path relative to
the machine roles directory or inline JSON): `spawn` reads and compiles the
schema before anything is created, so a schema that is not valid 2020-12,
is over 64 KiB, or has a `$ref` that isn't local (`#…`) is `usage` and
creates nothing. It also refuses the schema with `--env` to another
environment. Once the child has started, `spawn` stores the schema as the
child's `result-schema.json` and its hash in `spawn.toml`, and appends to
the child's prompt: the child records its verdict with
`ws machine result <VERDICT> --file <report> --data <json-file>`, and the
data must match the schema printed by `ws machine result --schema`.
Works for `--runner claude`, `ws` and `claude-headless` children.

Prints `ws claude --json`'s object plus `role`, `runner` and `model`:
`{"id", "session", "path", "parent", "repos", "warnings", "role", "runner", "model", "ws_runner"}`.
`role` is the role's name, or `null`. `runner` is `claude`, `ws` or `claude-headless`, and
`model` is the child's model, or `null`. `ws_runner` is `null` for a Claude
child; for a `ws` child it has `model_alias`, `endpoint`, `url`, `api`,
`context_tokens` and `mcp_servers`.

### Runners

A child runs on Claude Code (`claude`, the default) or on `ws`'s own runner
(`ws`), which drives a model configured in `config.toml`, such as one on
LM Studio, Ollama or llm-router. `--runner` chooses; without it,
`runner.roles.<role>.runner` does for `--role`, else `claude`.

A `ws` child takes `--model <alias>`, or a raw model id, after the prompt,
and nothing else there (`usage` otherwise). Without it, the role's model
is used, else `runner.model`. Before anything is created, the daemon
(started on demand, unless `WS_DAEMON_AUTOSTART=0`) checks that the
endpoint answers, serves the model and, when it can tell, that the model
supports tools: `endpoint_unreachable`, `model_not_served`,
`model_without_tools`. A failed check fails the spawn and nothing else
starts. There is no fallback to Claude Code: spawn again with
`--runner claude` if you want the task on Claude.

A `claude-headless` child (`--runner claude-headless`) is Claude Code run as
`claude -p` with stream-json held by the `ws` daemon itself (no `ws` host process per session; `claude -p` is still one process per session), not a `--bg`
session: `claude agents` and `claude attach` don't show it, and
`ws machine logs <id>` reads its transcript. It takes `--model <m>` after the
prompt and nothing else (`usage` otherwise; `--endpoint` and
`--claude-config-dir` are `usage` too), and needs Claude Code 2.1.337 or newer:
an older one fails the spawn with `claude_too_old` and nothing is created. It
runs a minimal profile (none of your `CLAUDE.md`, hooks, MCP servers or
skills), unattended under a permission policy. A restart of the daemon ends its
turn: the daemon resumes the conversation idle, records the turn as `interrupted`,
and never resends the message. Its credential is `ANTHROPIC_API_KEY` or
`CLAUDE_CODE_OAUTH_TOKEN` in the daemon's environment, else the file
`WS_CLAUDE_TOKEN_FILE` names, else `CONFIG_DIR/state/.claude-oauth-token`
(0600), else the Claude Code login; its value is never printed or written. When
it can't go on, `ws machine wait` ends with the reason as `outcome`:
`approval`, `input`, `signed_out`, `limited`, `failed` or `interrupted` (a turn
a daemon restart or a dead `claude` cut off). A recorded verdict wins over
them, so a child that was interrupted, resumed and then finished reports the
verdict its resumed run recorded; a child stopped on purpose with no verdict
is `missing`. The role keys
`claude_policy` (default `strict`: only an allow list of exact commands
runs, and the config dir and everything outside the workspace is denied; this
guards against accidents, not a hostile model, which can write a `_test.go`
file or `Makefile` and run it with the allowed `go test` or `make test`),
`claude_allow`, `claude_deny` and `claude_tools` set its
permissions ([config](../config.md#runnerrolesrole)). Its files are under
`state/<id>/runner/` ([state](../state.md)).

A `claude` child never uses the daemon, and never reads the runner's
configuration, so a broken `[runner]` table can't stop it.

## ws machine wait

Waits for children to finish, then prints each one's status and result.

| Option                 | Description                                                  |
| ---------------------- | ------------------------------------------------------------ |
| `--any`                | Return when any one child has finished, not all of them      |
| `--ignore-questions`   | Keep waiting although a child asked you a question or for an approval; by default the wait returns at once with `child_input` (agent-comms design §6.3) |
| `--timeout <duration>` | Give up after this long, such as `90m`; default `60m`; must be positive |

Each `WORKSPACE` is an id, path, or agent session id, and must be one of
the caller's descendants. A child whose workspace was already removed can
be named by its id while its result is kept under the root: its status is
`gone`. Naming the same workspace twice waits once. All of this is
checked before waiting; a failure fails the whole command.

Every 5 seconds, `wait` reads each child's session, its descendants'
sessions, and the results. A child is **finished** when:

- its workspace is gone; or
- its session is `idle` or `stopped`, none of its descendants is `working`
  or `starting`, and either it has recorded a result, or it was already
  in that state at the previous read.

The second read stops a child that is between turns, waiting on its own
background command, from counting as finished. A child whose session
`ws` can't read (`unknown`) isn't finished.

`wait` returns when every child is finished, or with `--any` when at
least one is, or at the timeout. Run it as a background command and read
its output when it exits.

```json
{
  "children": [
    {"id": "t1-impl-d8efb24f", "session": "e8cdf5d8", "role": "implementer",
     "status": "idle", "finished": true, "outcome": "pass",
     "result": {"verdict": "PASS", "outcome": "pass",
                "report": "/…/state/orch-1a2b3c4d/machine/t1-impl-d8efb24f/report.md",
                "recorded_at": "2026-11-06T18:04:05Z",
                "data": null, "data_file": null},
     "environment": "local", "error": null},
    {"id": "t2-impl-3be0a9c1", "session": "a71c09f2", "role": "implementer",
     "status": "working", "finished": false, "outcome": "pending", "result": null,
     "error": {"code": "wait_timeout", "message": "t2-impl-3be0a9c1 is still working after 1h0m0s; run ws machine wait again to keep waiting"}}
  ],
  "warnings": []
}
```

| Field      | Meaning                                                           |
| ---------- | ----------------------------------------------------------------- |
| `id`       | The child's workspace id                                          |
| `session`  | Its agent's Claude Code session id, or `null` (a shell, or unknown for a gone child) |
| `role`     | The role it was spawned with, or `null`                           |
| `status`   | `working`, `idle`, `starting`, `stopped`, `unknown`, `running` (a shell), or `gone` |
| `finished` | Whether it finished, as above                                     |
| `outcome`  | `pass` or `fail` from its result; `missing` when finished with no result; `pending` when not finished; a block's reason (`approval`, `input`, `signed_out`, `limited`, `failed`, `interrupted`) when finished blocked with no result. `limited` and `interrupted` are produced only by a `claude-headless` child, so no `--bg` child reports them. A recorded verdict always wins over a block, so an interrupted child that was resumed and finished is `pass` or `fail`, and one stopped on purpose with no result is `missing`. `interrupted`: the `ws` daemon restarted, or `claude` died, during a turn; its message was not resent, and `ws continue <id>` sends a continue message |
| `blocked`  | `{"reason", "detail"}` when the child can't go on by itself, else `null`. `signed_out`: the child's Claude Code isn't signed in; tell a person, don't respawn |
| `result`   | The result object, or `null`                                      |
| `environment` | The environment it runs on: its name, or `local`; for a remote child that was removed, its environment id |
| `messages` | Present (not `null`) only while the child or a descendant has an open question or approval request to you: a list of `{"id", "kind", "from", "subject", "options", "created_at"}`, subject and options only. Text of a child's message is never printed here; read it with `ws machine inbox` |
| `error`    | `null`, or `{"code", "message"}`                                  |

Items are in the order the children were named. Each item's `error`:

- `child_failed` when it finished and its outcome is `fail`, `missing`, or a
  block reason (its message names the block);
- `child_input` when a child, or one of its descendants, has an open question
  or approval request to you and `--ignore-questions` isn't given. The
  wait returns at once, the other items are reported as they are (`pending`
  with no error), and the item's `messages` name the question. Answer it with
  `ws machine reply`, then wait again. A recorded verdict wins over an open
  question;
- `wait_timeout` when the timeout passed and it hadn't finished. With
  `--any`, unfinished children get no error unless none finished.

The exit code is the first item error's (both are exit 1), or 0. So exit
0 means every child waited for finished and passed.

## ws machine result

Records the caller's own verdict, and optionally a report, for whoever
waits on it. Run it as your last step.

| Option          | Description                                                     |
| --------------- | --------------------------------------------------------------- |
| `--file <path>` | Copy this file as the report; 1 byte to 1 MiB                   |
| `--file -`      | Read the report from stdin                                      |
| `--data <path>` | Structured result data, JSON, up to 256 KiB; with a result schema it must match it |
| `--data -`      | Read the data from stdin                                        |
| `--schema`      | Print the schema the caller was spawned with, `{"schema": …}` or `null`, and record nothing |

`VERDICT` is 1-32 characters of letters, digits, and `_`, starting with a
letter, and is stored in upper case (`pass` becomes `PASS`). If the
caller was spawned with a role, the verdict must be one of the role's
`pass` or `fail` verdicts. Running `result` again replaces the verdict and
the report; without `--file`, the earlier report is deleted.

A loop run (a workspace `ws loop` started, not one of its children) can
record `BLOCKED` to ask a person for help: `--file` is required and holds
the question. Its outcome is `blocked`. Only a later `ws machine result`
clears it. Anywhere else `BLOCKED` is `result_invalid`
([0057](../adrs/0057-loop-visibility-and-blocked-runs.md)).

**Structured data.** With a result schema (`spawn --result-schema`, or a
role's `result_schema`) the caller must give `--data`; `ws` validates it
and on failure exits 2 with `result_invalid` and `details.errors`, at most
20 `{"path": "/findings/0/line", "message": "…"}`, and records nothing, so
the caller can fix the data and retry. If the schema's top-level
`properties.verdict` exists, the data's `verdict` must equal the verdict
argument (`result_mismatch`). Data over 256 KiB is `message_too_large`.
Without a schema `--data` is accepted when it is valid JSON. The data is
stored as `result.json` (0600) beside the report, `result.toml` gains
`data = true` and `schema_sha256`, and when the caller has a transcript a
`structured_result` event is appended to it.

```json
{"id": "t1-impl-d8efb24f", "root": "orch-1a2b3c4d", "role": "implementer",
 "result": {"verdict": "PASS", "outcome": "pass",
            "report": "/…/state/orch-1a2b3c4d/machine/t1-impl-d8efb24f/report.md",
            "recorded_at": "2026-11-06T18:04:05Z",
            "data": null, "data_file": null},
 "warnings": []}
```

`id` is the caller, `root` the root of its tree, and `role` the role it
was spawned with, or `null`. `result.outcome` is `pass` or `fail`, or
`blocked` for a loop run's `BLOCKED`.

## ws machine children

Lists the caller's direct children, or every descendant with `--all`,
hidden ones included, oldest first. Prints `ws list --json`'s object,
`{"workspaces": [...], "hidden_count": 0, "warnings": []}`, with each
workspace's `parent`, and two more fields on each workspace, after the
others:

| Field    | Meaning                                         |
| -------- | ----------------------------------------------- |
| `role`   | The role it was spawned with, or `null`         |
| `result` | Its result object, or `null` until it records one |
| `environment` | A remote child's environment name; absent on a local child |

| Option  | Description                               |
| ------- | ----------------------------------------- |
| `--all` | Every descendant, not only direct children |

## ws machine logs

Prints a descendant's log as JSON: a `ws` child's transcript events, or a
Claude child's `claude logs` text. Use it instead of `claude logs`, which
doesn't know runner sessions (`rn-…`). A remote child's reply has
`environment` and its log as `text`. A remote child's `--tail` is at most
2000 lines, and 0 means 200; `truncated` is true when lines were cut, by the
tail or to fit the reply. `blocked` is the session's block, or `null`. A
Claude child that Claude Code doesn't list gets the warning `session not
listed by Claude Code` instead of its text.

`--format text|markdown` puts a rendering of the events in `text` (and
`format`) and leaves `events` empty. `--kinds a,b` keeps those kinds and
`--since SEQ` the events whose `seq` is greater; `--tail` applies after
both. `--follow` (only for `ws` runner and headless children; a `--bg`
child is a `usage` error) prints the events so far and then each new one,
one JSON object per line (`{"event":{…}}`, or `{"text":"…"}` for the other
formats), until the child is gone or has recorded a result, or
`--follow-timeout` (default 10m, at most 60m) passes. The last line is
`{"end":"finished"}` or `{"end":"timeout"}`. `--follow` also checks the
working directory against `WS_AGENT_WORKSPACE` before any output
(`caller_mismatch`, `outside_workspace`), and with `--format text|markdown`
removes terminal control characters and escape sequences from the text. Its
mail lines are in the `ws machine logs` guide.

## ws machine search

Searches the transcripts of your workspace and its descendants, removed ones
included, for events whose payload text matches `REGEXP` (a Go regular
expression). Each hit is one event: its workspace `id`, its `seq`, `time`,
`kind`, and a `snippet` of up to 160 characters around the first match.
`--child` narrows the search to named descendants; `--kinds` keeps only some
event kinds; `--limit` caps the hits (default 50, at most 500). The envelope
fields `v`, `seq`, `time`, `step` and `kind` are never matched.

A search reads at most 256 MiB of transcripts per call. When it stops there,
or when hits were left past `--limit`, `more` is `true`. A transcript line
over 64 KiB, or one that isn't JSON, is skipped with a warning.

| Option | Description |
| --- | --- |
| `--child <WORKSPACE>` | Search only this descendant; repeatable. Named as `ws machine logs` names one; not one of yours is `not_descendant` |
| `--kinds a,b` | Only these event kinds |
| `--limit <n>` | At most `n` hits, from 1 to 500; default `50` |

Output is always JSON: `{"hits": [{"id", "seq", "time", "kind", "snippet"}], "more", "warnings"}`.
A bad regular expression, a `--limit` outside 1 to 500, or an empty kind in
`--kinds` is a `usage` error.

## ws machine rm

Removes workspaces as [`ws rm`](ws-rm.md) does, with their descendants,
deepest first. Each `WORKSPACE` must be a descendant of the caller: any
other, the caller itself included, is refused as its item's error,
`not_descendant`, and the rest are still removed. Prints `ws rm --json`'s
object, `{"workspaces": [{"id", "parent", "removed", "error"}], "warnings"}`,
one item per workspace removed or refused; an item for a remote child has
`environment`, the environment's name. `parent` is set on a
descendant removed with a target, and `null` on a workspace named. A
removed child's result stays under the root.

| Option            | Description                                               |
| ----------------- | --------------------------------------------------------- |
| `--all`           | Remove every direct child, and with them their descendants |
| `--dry-run`       | Print what would be removed, change nothing                |
| `--keep-children` | Make the target's children children of the caller instead of removing them |

`WORKSPACE` is an id, path, or agent session id, as for other commands.

## ws machine envs

Lists the environments the caller may start children on, as
`{"environments": [{"name", "id", "state", "current"}], "warnings": []}`.
`state` is `online`, `offline`, `removed`, or `unknown` when the controller
can't be asked and the list comes from the caller's scope file (with a
warning). A caller with no wider scope sees only its own environment.

## ws machine roles

A **role** is what a child is started as: a prompt template, a model,
more `claude` arguments, and the verdicts that mean pass and fail. Roles
are Markdown files in `$CONFIG_DIR/machine/roles/<name>.md`, over three
built into `ws`. A file with a built-in's name overrides it.

```markdown
---
description: Implements one task from a tasks file, pushes a branch, and records PASS or FAIL
model: haiku
pass: ["PASS"]
fail: ["FAIL"]
vars: ["TASK", "TASKS", "BASE", "BRANCH"]
claude_args: ["--permission-mode", "auto"]
---

You implement exactly one task, {{.Vars.TASK}}, in this repo. …
```

| Key           | Meaning                                                       |
| ------------- | ------------------------------------------------------------- |
| `description` | Required; one line, at most 120 characters                    |
| `model`       | Passed as `claude --model`; absent or empty for `claude`'s default |
| `pass`        | Verdicts that mean pass; JSON list; default `["PASS"]`        |
| `fail`        | Verdicts that mean fail; JSON list; default `["FAIL"]`; none in `pass` too |
| `vars`        | The var names the prompt may use; JSON list; default `[]`     |
| `claude_args` | More `claude` arguments, one per item; JSON list; not `--model` or `--settings`; default `[]` |
| body          | The prompt template; can't be blank                           |

Names are lowercase letters, digits, and hyphens, 1-64 characters,
starting with a letter or digit. Verdicts are as for `ws machine result`,
in upper case. A role is valid only if its prompt parses and renders with
every var in `vars` set; so a prompt that uses a var not in `vars` is
invalid.

**Built-in roles:**

| Role          | Model    | Pass            | Fail                | Vars |
| ------------- | -------- | --------------- | ------------------- | ---- |
| `implementer` | `haiku`  | `PASS`          | `FAIL`              | `TASK` (such as `T1`), `TASKS` (the tasks file), `BASE` (the branch it starts on), `BRANCH` (the branch it pushes) |
| `reviewer`    | `sonnet` | `APPROVED`      | `CHANGES_REQUESTED` | `TASK`, `TASKS`, `BASE` (the branch the task is diffed against), `KNOWN_ISSUES` (optional: a report of known failures) |
| `verifier`    | `haiku`  | `PASS`, `FLAKY` | `FAIL`              | `BRANCH` (the branch checked), `CHECKS` (the commands to run) |

Each passes `claude_args = ["--permission-mode", "auto"]`.

### ws machine roles (list)

```json
{"roles": [{"name": "implementer", "description": "Implements one task …", "model": "haiku",
            "pass": ["PASS"], "fail": ["FAIL"], "vars": ["TASK", "TASKS", "BASE", "BRANCH"],
            "claude_args": ["--permission-mode", "auto"], "source": "builtin"}],
 "warnings": []}
```

Sorted by name. `source` is `builtin`, `user` (a role you added), or
`override` (your file replacing the built-in of that name). A role file
that can't be parsed is skipped with a warning; an unparsable file with a
built-in's name hides the built-in.

### ws machine roles show

```
ws machine roles show <name>
```

```json
{"name": "implementer", "description": "…", "model": "haiku", "pass": ["PASS"], "fail": ["FAIL"],
 "vars": ["TASK", "TASKS", "BASE", "BRANCH"], "claude_args": ["--permission-mode", "auto"],
 "source": "builtin", "prompt": "You implement exactly one task, {{.Vars.TASK}}, …",
 "path": null, "warnings": []}
```

The list item plus `prompt` (the template) and `path`, the file, or
`null` for a built-in.

### ws machine roles add

```
ws machine roles add <name> --description <d> [--model <m>] [--pass <V>]... [--fail <V>]...
                     [--vars <K>]... [--claude-arg <A>]... (--prompt-file <f> | -)
```

Writes `$CONFIG_DIR/machine/roles/<name>.md`. The name can't be any
role's already, built in or yours.

| Option              | Description                                                |
| ------------------- | ---------------------------------------------------------- |
| `--description <d>` | Required                                                   |
| `--model <m>`       | The model                                                  |
| `--pass <V>`        | A pass verdict; repeatable or comma-separated; default `PASS` |
| `--fail <V>`        | A fail verdict; repeatable or comma-separated; default `FAIL` |
| `--vars <K>`        | A var name; repeatable or comma-separated                  |
| `--claude-arg <A>`  | One more `claude` argument; repeatable, kept in order      |
| `--prompt-file <f>` | Read the prompt template from this file                    |
| `-`                 | After the name: read the prompt template from stdin        |

Prints the role as `show` does.

### ws machine roles edit

```
ws machine roles edit <name> [--description <d>] [--model <m>] [--pass <V>]... [--fail <V>]...
                      [--vars <K>]... [--no-vars] [--claude-arg <A>]... [--no-claude-args]
                      [--prompt-file <f> | -]
```

Changes the given fields; the others are kept. `--pass`, `--fail`,
`--vars`, and `--claude-arg` replace the whole list; `--no-vars` and
`--no-claude-args` empty it; `--model ""` clears the model. Editing a
built-in writes a full copy to `$CONFIG_DIR/machine/roles/<name>.md` first,
so it becomes an `override`; `rm` undoes that. Children already started
keep what they were started with. Prints the role as `show` does.

### ws machine roles rm

```
ws machine roles rm <name>
```

Deletes your role file. For an `override`, the built-in is back.

```json
{"name": "implementer", "path": "/…/machine/roles/implementer.md", "restored": true, "warnings": []}
```

Every write is a temp file, parsed back, then renamed into place, under a
lock on the directory, so a role that wouldn't load is never left behind.

## ws machine memory

Reads and changes the memory of the loop the caller is a run of: the
key–value pairs that [`ws loop memory`](ws-loop.md#ws-loop-memory) also
shows. The loop is the one whose run is the root of the caller's tree;
a caller whose root isn't a loop run, or whose loop was removed, gets
`not_loop_run`.

Output is always JSON, in the same shapes as `ws loop memory`, with
`"loop"` set to the caller's loop. `updated_by` is the caller's workspace
id. There's no `clear`. Keys follow the same rules, and `--expect-rev` and
`--file` work as they do for `ws loop memory`.

A child on another environment is its own root, so it can't use its parent
loop run's memory: it gets `not_loop_run` even when its parent is a loop run.

```console
$ ws machine memory get seen
{"loop":"deps-bump","entry":{"key":"seen","value":"#412 #415","rev":3,"updated_at":"2026-11-10T08:14:00Z","updated_by":"loop-deps-bump-1a2b3c4d"},"warnings":[]}

$ ws machine memory set --expect-rev 3 seen "#412 #415 #418"
```

## ws machine send, ask, reply and inbox

Messages between your workspace and its parent, ancestors, descendants and the person (agent-comms design §4, §8.1; the guides `ws llm machine send`, `ask`, `reply` and `inbox` have every flag and error). The mailbox is one log per tree; `ws` writes `from` itself, and a sibling, a cousin or another tree is `not_in_tree`.

- `send <parent|person|WORKSPACE> TEXT`: an `instruction` down, a `note` up (`--kind` also `cancel` and `answer`); `person` takes only a `note`, and another `--kind` is a `usage` error. Returns the stored message with `state: "queued"`.
- `ask <parent|person|WORKSPACE> TEXT`: a `question`; `--wait DUR` (at most `9m30s`) blocks for the answer, and prints `answer: null, timed_out: true` when it does not come. A question closed meanwhile ends the wait with `timed_out: false` and `closed` set. `--wait` without a duration blocks until there is an answer, or the question is closed (`closed`: `withdrawn` or `expired`); if the daemon goes away it is started again and tried for up to 10 minutes. At most 5 questions may be open.
- `withdraw <ID>`: withdraws an open question you asked, so that it takes no answer (`already_answered` if it has one; `not_a_question` if there is nothing to withdraw).
- `reply <ID> TEXT`: answers a question sent to you, once (`already_answered`); `--allow`/`--deny` decide an `approval_request`. One marked `input_truncated`, whose input is cut at 2 KiB, can only be denied (`usage` for `--allow`).
- `inbox`: your unread messages, marked read; `--open`, `--all`, `--child <descendant>`, `--since-seq`, `--wait DUR` (at most `60m`).

`person` is the person who started the tree, and only a workspace with no parent may name it: a child gets `use_parent` and uses `parent`; a tree made for, or started on, another machine gets `person_unavailable`; a scheduled loop run may `send` but not `ask` (`loop_run`), and records `BLOCKED` instead. Ask one question at a time, the way the list below says for what runs you. The answer is the person's words. If an action is denied, don't retry it or work around it; say so.

How an agent asks depends on what runs it:

- A `claude` agent runs `ask person --wait` or `ask parent --wait` as a background command and ends its turn. Only this kind waits that way.
- A `claude-headless` agent has no terminal: it runs `ask` without `--wait` and ends its turn. The answer arrives as a `<ws-message>`, which starts the next turn.
- A `ws` runner agent uses two tools instead of these commands, which its command guard refuses: `ask` (`question`, `options`) and `send_message` (`text`). `ws` picks the person for a top-level agent and the parent for a child. `ask` waits for any message to the agent, the answer, an instruction or a cancel, which the run then reads into its conversation; mail that is already there ends it at once, without asking. The wait doesn't count against the run's time budget, and asking the same open question again joins it. While the daemon is away, the run keeps trying: without limit while it waits, and for 10 minutes to store a question or a message. A daemon that refuses three polls of the wait in a row ends it, and `ask` returns the refusal. A workspace made for another machine has neither tool.

Limits: a body of 32 KiB, `data` of 64 KiB, 30 messages a minute and 300 an hour.

Claude Code's own `SendMessage` and `ListAgents` are disallowed for a `--bg` child started by `spawn` on `claude`, here or on an environment (agent-comms design decision 5; a person's own session, loop ticks and reviews keep them), so `send` is the way to reach a nested orchestrator. A role keeps them with `claude_send_message = true`.

```console
$ ws machine ask parent --option v1 --option v2 --wait 5m "Which endpoint?"
$ ws machine ask person --option Yes --option Wait --wait "Merge now?"
$ ws machine inbox --open
$ ws machine reply m-01JFA3C7XK3M9V0T8R4Q6W2B1D "Use v2."
```

## ws machine progress

Reports how far the caller's task has got, so a person can watch a long or
orchestrated run as a progress bar ([0077](../adrs/0077-agent-progress-reporting.md)).
Each workspace keeps one record, `progress.toml` under the root's `machine/`
directory, holding a short `name` (up to 40 characters), `total` steps, `done`
steps (never above `total`), and a one-line `note` (up to 200). It's the
caller's own steps only: work handed to children is theirs to report.

- `set` changes the fields whose flags are given; at least one is required.
- `step` adds `--by` (default 1) to `done`, optionally setting the note.
- `show` prints the caller's tree.
- `reset` forgets progress on purpose: `--own` sets your `done` back to 0 and clears your note, `--removed` forgets the removed workspaces below you; neither flag means both. It is all or nothing: if a step fails, the earlier ones are undone ([0092](../adrs/0092-progress-bar-primitive-and-retained-rollups.md)).

Nesting follows the workspace tree ([0044](../adrs/0044-workspace-trees.md)),
so a child spawned by the caller needs no link. A node's **rollup** is the
steps of that workspace plus its descendants': `total` and `done` are sums,
and `fraction` is `done / total`, or `null` while no step is planned. A
workspace that never reported has no steps of its own, unless it has a result
(below), and passes its children's up. `set` and `step` print the caller's own `progress` and `rollup`; `show` adds the `tree` of descendants, and `reset` adds a `reset` object, `{"own", "forgotten"}`: whether your own record was reset, and how many removed workspaces (and retained remote entries) it forgot. `wait` and `children` add the same
`progress` and `rollup` to each child's item: `progress` is `null` if the child
never reported, and `rollup` is `null` until a step is planned. A passing `ws machine result` sets `done` to
`total` when a total was declared, and a finished child with a result but no
record counts as one step, done only if it passed
([0077](../adrs/0077-agent-progress-reporting.md)). Every command prints the same `id`, `progress`, `rollup` and `warnings`, and an agent
writes only its own record. A child on another environment adds to `rollup` as
that environment's last snapshot reported it: an offline environment counts that
snapshot, and a removed child keeps the done steps its last snapshot showed (see `retained` below). `set` and `step` stay local.

A removed workspace (one no longer listed whose records remain under its root) keeps its done steps in its ancestors' rollups, as both `done` and `total`, and counts them in `retained`; its undone steps leave the total. `ws machine progress reset --removed` forgets them, and `reset --own` sets your own `done` back to 0.

```console
$ ws machine progress set --name "build auth" --total 4
$ ws machine progress step --note "design done"
{"id":"plan","progress":{"name":"build auth","total":4,"done":1,"note":"design done","updated_at":"2026-11-22T20:00:00Z"},"rollup":{"total":7,"done":3,"fraction":0.4286,"retained":0},"warnings":[]}

$ ws machine progress show
{"id":"plan","progress":{…},"rollup":{…},"tree":{"id":"plan","progress":{…},"rollup":{…},"children":[{"id":"t1-impl-d8efb24f","progress":{…},"rollup":{…},"children":[]}]},"warnings":[]}
```

## ws machine artifact

Shares files with the person who started you, and reads what they comment
on. Every subcommand prints JSON and runs inside your workspace
(`outside_workspace` otherwise). On an enrolled remote environment's agent
machine the same subcommands reach the controller's store over its artifact
API ([0087](../adrs/0087-artifacts-from-remote-environments.md)), and print
the same JSON; both machines need protocol 5. Artifacts,
revisions and comments are described in [`ws artifact`](ws-artifact.md),
which people and the desktop app use; the lifecycle is:

> People upload screenshots and logs, and read what you upload, rendered,
> in the desktop app. When a prompt says `@artifact:art-1a2b3c4d`, run
> `ws machine artifact get art-1a2b3c4d` and read the file at the printed
> `path` with your Read tool; if the read is refused, rerun with
> `--out <a directory inside your working directory>`. To show a person a
> document (a design pitch, a report), `ws machine artifact add pitch.md
> --title "…"` and give them the `reference`. When they say they've
> commented, `ws machine artifact comment list <id> --open`, change the
> file, `ws machine artifact put <id> pitch.md --base-rev <latest>`, then
> reply to each thread you addressed with `comment add --reply t<n>` and
> resolve it.

### ws machine artifact add

Stores the file as a new artifact. `-` reads stdin and needs `--name`;
`--name` defaults to the file's base name. Prints `{"artifact": <artifact>,
"warnings": []}`.

### ws machine artifact list

Lists artifacts, latest `updated_at` first; `--mine` keeps only those whose
`root` is your tree's root. Prints `{"artifacts": [<summary>…],
"warnings": []}`.

### ws machine artifact show

Prints one artifact with its revisions and `conversations`: the agents'
conversations it was part of, one row per workspace, with what each did
(`created`, `revised`, `commented`, `resolved`, `read`, `cited`); see
[`ws artifact`](ws-artifact.md#output) ([0084](../adrs/0084-bidirectional-artifact-links.md)).
Prints `{"artifact": <artifact>, "warnings": []}`. Summaries (`list`, `get`)
carry `conversation_count`.

### ws machine artifact get

Copies revision `--rev` (default latest) to `<dir>/<name>`. `<dir>` is
`--out`, else `<workspace>/.ws-artifacts/<id>/r<n>`; the directory is
created 0700 and the file 0600, and an existing file is overwritten. Prints

```json
{"artifact": {…}, "rev": 1, "path": "/abs/…/login-error.png", "content_type": "image/png", "size": 48213, "warnings": []}
```

Read the file at `path` with your Read tool. Each `get` records `read` for
your workspace and the revision; a failure to record is a warning, never an
error.

### ws machine artifact put

Appends a revision of the same kind and moves the comment anchors onto it
([0079](../adrs/0079-artifact-comments-and-anchors.md)). `--base-rev <n>`
refuses with `artifact_conflict` unless `n` is the latest revision. Prints
`{"artifact": <artifact>, "anchors": {"anchored": 3, "detached": 1}, "warnings": []}`.

### ws machine artifact rm

Removes artifacts your tree created; another tree's, or a person's, is
`artifact_forbidden`. Prints `{"artifacts": [{"id": "art-…", "removed": true,
"error": null}], "warnings": []}`, and exits with the first failure's code.

### ws machine artifact comment list

Lists threads in creation order; `--open` drops resolved ones. Prints
`{"artifact_id": "art-…", "latest": 2, "threads": [<thread>…], "warnings": []}`.

### ws machine artifact comment add

Adds a thread anchored to `--quote` (or to the whole artifact without it),
or, with `--reply <thread>`, a comment on thread `t<n>`. `--quote` with
`--reply` is `usage`. Prints `{"artifact_id": "art-…", "thread": <thread>,
"comment": <comment>, "warnings": []}`.

### ws machine artifact comment resolve

Marks the thread resolved, or with `--reopen` open again. Prints
`{"artifact_id": "art-…", "thread": <thread>, "warnings": []}`.

## ws machine wiki

The wiki's pages for agents: read, search and write pages in the scopes the
caller can see. `<REF>` is `@wiki:<scope>/<path>`, `@wiki:wp-<12 hex>`, or a
bare path, which is looked up in the visible scopes in order (repo, project,
local, global); the first match wins and the others are named in `warnings`.
Every command prints one JSON object with `warnings` (`[]` when none), and
acts for the caller, as the other `ws machine` commands do. Agents see their
workspace's repos, their effective project, `local`, and `global`; another
project is `wiki_forbidden`. Outside a workspace, a command fails with
`outside_workspace`. On an enrolled remote environment, `project` and `local`
are `wiki_unreachable`.

The global flags (`--config-dir`, `--json`, `--quiet`, `--verbose`) are
described in [Global flags](README.md#global-flags). The design is in
[0088](../adrs/0088-wiki.md).

| Command | What it does |
| --- | --- |
| `get <REF> [--body] [--out <dir>]` | Copies the page to `<workspace>/.ws-wiki/<scope>/<path>.md`, or into `--out` as `<last segment>.md`, and prints its `file`. `--body` adds the body. A repo page's `file` is its own file in the checkout, and nothing is copied. Records a read |
| `search <QUERY> [--scope <s>]... [--limit <n>] [--sort relevance\|updated\|title]` | Ranked search over the visible scopes; `--limit` is 1 to 200 (default 20). Each result has `score` (0 to 1), `snippet` and `highlights` |
| `list [--scope <s>]... [--prefix <path>] [--tag <t>] [--limit <n>]` | Pages sorted by scope order, then path; `--limit` is 1 to 1000 (default 1000) |
| `create <PATH> <FILE\|-> [--scope <s>] [--title <t>] [--tag <t>]...` | Creates a page from a Markdown file (at most 1 MiB; `-` is stdin), with or without front matter. The scope defaults to your project, else `local`. `wiki_exists` if the path or an alias is taken |
| `update <REF> <FILE\|-> [--base-etag <e>] [--title <t>] [--tag <t>]... [--keep-tags]` | Replaces the page, keeping its id and path. Tags are replaced only with `--tag`; `--keep-tags` keeps them when the file has tags. An `id` in the file must match the page's |
| `mv <REF> <NEW_PATH> [--base-etag <e>] [--no-rewrite]` | Moves the page, keeping its id; the old path becomes an alias, and links to it in the same scope are rewritten unless `--no-rewrite` |
| `rm <REF> [--base-etag <e>]` | Removes the page, moving its file to the trash where the scope keeps one (`trash` is `null` for global and repo) |
| `links <REF>` | Outgoing links, with each link's `status` (`ok`, `broken`, or unresolved) and its target, and the backlinks into the page |
| `graph [--scope <s>]... [--root <REF>] [--depth <1-3>] [--limit <n>]` | Nodes and edges. `--root` limits it to pages within `--depth` links; `--limit` is 1 to 2000 (default 2000) |
| `check [--scope <s>]... [--fix-ids]` | Broken and unresolved links, orphans, and provisional ids. `--fix-ids` writes ids for the scope's provisional pages |
| `scopes` | The scopes you can read, with `kind`, `writable`, `status`, page count and, for a repo, its `dir` |
| `project` | The project this workspace's pages belong to: `{"project":{"name","source","from"},"warnings":[]}`, or `{"project":null,…}`. `source` is `set`, `inherited`, `ancestor` or `cleared`. Agents only read it; people set it with [`ws wiki project`](ws-wiki.md) or `ws claude --project` |

The `scopes` output, from `ws wiki scopes` in a temp config directory (the
same object, for the caller's scopes):

```json
{"scopes":[{"scope":"project:infra","kind":"project","writable":true,"status":"ok","pages":0,"dir":null,"cached_at":null,"reason":null},{"scope":"local","kind":"local","writable":true,"status":"ok","pages":1,"dir":null,"cached_at":null,"reason":null}],"project":null,"warnings":[]}
```

`create` and `update` return `{"page":{…,"body":null},"created":true,"links":{"outgoing","broken","unresolved"},"warnings":[…]}`.
A write without `--base-etag` goes ahead with a warning. `rm` returns
`{"removed":{summary},"trash":"…"|null,"warnings":[]}`.

Exit codes for `ws machine wiki` are in [Errors](#errors).

## ws machine publish

Publishes HEAD of your checkout of a repo to the cache as the branch
`refs/ws/branches/<NAME>`, for other workspaces to start from with the spec
`<repo>@cache:<NAME>` ([0097](../adrs/0097-cache-published-branches.md)). The
branch is owned by your workspace, and nothing is pushed to `origin`.

`<NAME>` must be a valid git branch name that the spec can carry. These are
rejected as an invalid name (`usage`): `HEAD`, `@`, any name starting with
`refs/`, a name containing `@{` or `:`, and any name `git check-ref-format
--branch` refuses. A name starting with `-` must be given after `--`, and is
then rejected as a name too. The error says why, as in `contains "~"`.
Names match exactly, including case.

A name that conflicts with a branch already published to the repo is refused
with `git_failed`, before anything is written, on every platform: one that
differs only in case from it (`Feat-X` and `feat-x`, or `feat/z` and
`FEAT/y`), or that is a path prefix of it or has it as one (`x` and `x/y`
can't both be published, as git can't hold both refs). The error names the
existing branch. Publish under another name: no command removes a published
branch, and `ws cache prune` deletes one only when nothing needs it.
Publishing the same name again is no conflict.

The publish must fast-forward the branch, and the branch must be unowned or
owned by your workspace; otherwise it fails with `git_failed` unless `--force`
is given. When another workspace owns the branch, the error says that `--force`
overwrites the published branch, discarding commits that aren't ancestors of
yours, and takes ownership of it; the owner check comes before the
fast-forward check. When the publish isn't a fast-forward, the error names
`git fetch cache refs/ws/branches/<NAME>`, then rebase or merge, or `--force`.
The repo is `--repo` (its id, its path in the
workspace, or `owner/name`), else the workspace's only repo, else the repo
whose directory contains your working directory. Output is always JSON.

| Option | Description |
| --- | --- |
| `--repo <REPO>` | The repo to publish |
| `--force` | Publish even if the branch wouldn't fast-forward, or another workspace owns it (overwrites the branch and takes ownership) |

```console
$ ws machine publish feat/x
{"repo":"github.com/bobcob7/api","name":"feat/x","commit":"3f2a9c1e4b…","owner":"buff-7c1d2e3f","created":true,"spec":"github.com/bobcob7/api@cache:feat/x","warnings":[]}
```

Exit codes are in [Errors](#errors).

## ws machine published

Lists the branches published to the cache for a repo
([0097](../adrs/0097-cache-published-branches.md)), by name, so you can see
what exists, who owns it, and what another workspace could start from. It is
`ws cache refs --published` for the repo of your workspace: `--repo` (its id,
its path in the workspace, or `owner/name`), else the workspace's only repo,
else the repo whose directory contains your working directory. Output is
always JSON.

```console
$ ws machine published
{"id":"github.com/bobcob7/api","branches":[{"name":"feat/x","spec":"github.com/bobcob7/api@cache:feat/x","commit":"3f2a9c1e4b…","owner":"buff-7c1d2e3f","owner_exists":true,"started_from":[],"kept":true}],"warnings":[]}
```

`kept` is whether `ws cache prune` would keep the branch: its owner workspace
exists or a workspace was started from it. Errors are as for `publish`
without the publish-specific ones.

## Errors

| Situation                                       | Error code          | Exit |
| ----------------------------------------------- | ------------------- | ---- |
| Run outside a workspace (every command but `roles`) | `outside_workspace` | 2 |
| `spawn --result-schema` (or a role's `result_schema`): a schema that is unreadable, over 64 KiB, not valid 2020-12 or has a non-local `$ref`, or a schema with `--env` to another environment | `usage` | 2 |
| `spawn` without a prompt and without `--role`; `--var` without `--role`, a `--var` not in the role's `vars`, a bad or duplicate `--var`, or a role prompt that doesn't render; `rm` with neither workspaces nor `--all`, or both; `wait` with no workspace or a `--timeout` that isn't positive; `roles add` without `--description` or a prompt; `roles edit` with nothing to change; `--prompt-file` and `-` together; `--vars` with `--no-vars`, `--claude-arg` with `--no-claude-args` | `usage` | 2 |
| `result`: a malformed verdict, a verdict not in the role's lists, a report that is empty, over 1 MiB, or unreadable, or `--data` that is missing (with a schema), not JSON, or doesn't match the schema | `result_invalid` | 2 |
| `result --data`: its `verdict` differs from the verdict argument | `result_mismatch` | 2 |
| `result --data`: over 256 KiB | `message_too_large` | 2 |
| `result BLOCKED`: from anything but a loop run's own workspace, or without `--file` | `result_invalid` | 2 |
| `roles add` and `edit`: an invalid name, description, verdict, var name, or `claude_args`, the same verdict in `pass` and `fail`, an empty `pass` or `fail`, or a prompt that is blank, doesn't parse, or doesn't render with its `vars` | `role_invalid` | 2 |
| `spawn --role`, `roles show`, `edit`, `rm`: no role has the name | `role_unknown` | 3 |
| `spawn`: `--runner` isn't `claude`, `ws` or `claude-headless`; `--endpoint` with `claude` or `claude-headless`; after a `ws` or `claude-headless` child's prompt, anything but `--model <m>` | `usage` | 2 |
| `publish`: no `--repo`, no single repo, and the directory is in none; an invalid branch name | `usage` | 2 |
| `publish --repo`: no repo of the workspace matches, or the repo isn't in the cache | `repo_not_found` | 3 |
| `publish --repo`: more than one repo matches | `repo_ambiguous` | 3 |
| `publish`: not a fast-forward, another workspace owns the branch (publish with `--force`), or the name conflicts with a published branch | `git_failed` | 1 |
| `spawn --runner claude-headless`: `claude` is older than 2.1.337 | `claude_too_old` | 1 |
| `spawn`: `--claude-config-dir` with `--env` or `--runner ws` | `usage` | 2 |
| `spawn --runner ws`: no model is configured, or a `[runner]` table is broken | `config_invalid` | 1 |
| `spawn --runner ws`: the endpoint isn't in `config.toml` | `endpoint_unknown` | 3 |
| `spawn --runner ws`: the endpoint is unreachable, or the model has no tools | `endpoint_unreachable`, `model_without_tools` | 1 |
| `spawn --runner ws`: the model isn't served by the endpoint | `model_not_served` | 3 |
| `send person`, `ask person` from a child | `use_parent` | 4 |
| `ask person` from a scheduled loop run | `loop_run` | 4 |
| `send person`, `ask person` from a tree made for, or started on, another machine | `person_unavailable` | 4 |
| `send`, `ask`, `reply`, `inbox`, `withdraw`: the ws daemon, which owns the mail, is not running: nothing was stored (`inbox` read nothing). Ask the person to start it, then retry; with `details.idempotency_key` the message may have been stored: run `ws machine inbox --all` | `daemon_unavailable` | 1 |
| `spawn --runner ws`: no daemon answers, or the runner didn't write its status within 10 s | `daemon_unavailable`, `runner_failed` | 1 |
| Workspace not found; for `wait`, also not a gone child with a result; a removed remote child whose copy lacks the caller as an ancestor (deliberately not `not_descendant`, which a live one gets, so another tree's removed child isn't confirmed) | `workspace_not_found` | 3 |
| `rm` or `wait` of a workspace that isn't the caller's descendant | `not_descendant` | 4 |
| `spawn --env` or `--env-scope` naming an environment outside the caller's scope | `environment_out_of_scope` | 4 |
| `spawn --env`, or `rm` of a remote child, when that environment is offline | `environment_offline` | 1 |
| `roles add`: a role already has the name        | `role_exists`       | 4    |
| `roles rm` of a built-in with no override       | `role_builtin`      | 4    |
| `wait`: a finished child whose outcome is `fail` or `missing` (an item's error) | `child_failed` | 1 |
| `wait`: a child not finished at the timeout (an item's error) | `wait_timeout` | 1 |
| `roles`: your role file can't be parsed, for `edit` | `config_invalid` | 1  |
| `progress`: a bad name or note, a step count out of range, or `done` above `total` | `progress_invalid` | 2 |
| `progress set` with no flag; `progress step --by` under 1; `progress reset` with an argument | `usage` | 2 |
| `memory`: a key that isn't valid | `memory_invalid` | 2 |
| `memory set`: neither or both of `<VALUE>` and `--file` | `usage` | 2 |
| `memory`: a data file from a newer `ws` | `loop_invalid` | 2 |
| `memory get` or `rm`: no such key | `memory_not_found` | 3 |
| `memory set` or `rm`: `--expect-rev` didn't match | `memory_conflict` | 4 |
| `memory set`: a value over 64 KiB, over 100 keys, or over 256 KiB in all | `memory_full` | 4 |
| `memory`: the caller's root isn't a loop run, or its loop was removed | `not_loop_run` | 4 |
| `artifact`: an artifact, revision or thread that doesn't exist; `get` with `--rev` past the latest | `artifact_unknown` | 3 |
| `artifact`: a file that isn't allowed, is over its kind's size limit, is empty, changes kind on `put`, or has a bad name, title, note, body or quote; a comment anchored on an image | `artifact_invalid` | 2 |
| `artifact comment add --quote`: the quote isn't in the latest revision, or occurs more than once and `--line` doesn't pick one | `anchor_not_found` | 3 |
| `artifact put --base-rev`: the latest revision isn't that one; `details: {"latest": <n>}` | `artifact_conflict` | 4 |
| `artifact`: a revision, thread, comment or store limit | `artifact_full` | 4 |
| `artifact rm` of an artifact another tree or a person created | `artifact_forbidden` | 4 |
| any `artifact` command on an enrolled environment agent's machine that can't reach the controller's artifact API; `details.reason` is `identity`, `no_endpoint`, `offline`, `certificate` or `refused` | `artifact_unreachable` | 1 |
| `wiki`: outside a workspace | `outside_workspace` | 2 |
| `wiki`: bad flags or arguments | `usage` | 2 |
| `wiki`: a bad path, scope, ref, query, front matter, page over 1 MiB, or invalid UTF-8 | `wiki_invalid` | 2 |
| `wiki`: no such page or scope | `wiki_unknown` | 3 |
| `wiki create` or `mv`: the path or an alias is taken | `wiki_exists` | 4 |
| `wiki`: `--base-etag` doesn't match, or the scope is locked for over 5 s | `wiki_conflict` | 4 |
| `wiki`: 10 000 pages in the scope, or the global cache or server is full | `wiki_full` | 4 |
| `wiki`: another project's page, or a repo outside your workspace | `wiki_forbidden` | 4 |
| `wiki`: global is unreachable and not cached, or `project` or `local` on a remote environment | `wiki_unreachable` | 1 |
| `wiki`: `[wiki.global]` in `config.toml` is invalid | `config_invalid` | 1 |

`spawn` fails as [`ws claude`](ws-claude.md) does, and `rm`'s items as
[`ws rm`](ws-rm.md)'s do.

An `artifact_unreachable` on an agent's machine has a `details.reason`:

- `identity`: the agent's `environment/agent.toml` or key can't be read. Run `ws env agent enroll` again, or `ws env agent status`.
- `no_endpoint`: no address for the controller's API yet. Upgrade `ws` on the controller, and keep `ws env agent run` connected so it can learn the address.
- `offline`: the address is set but can't be dialed. Check that the controller's artifact API port (8885) is reachable from this machine.
- `certificate`: the TLS handshake refused this machine's certificate or the controller's. Check the clock, or run `ws env agent status` to see whether the certificate has expired.
- `refused`: the controller refused this environment (revoked, removed, or pending). Ask the person to check `ws env list`.

## Examples

```console
$ ws machine spawn --name fix-login buff-bear -- "Fix the login bug, push a branch, and open a PR"
{"id":"fix-login-d8efb24f","session":"e8cdf5d8","path":"/…/workspaces/fix-login-d8efb24f","parent":"plan-auth-1a2b3c4d","repos":[…],"warnings":[],"role":null}

$ ws machine spawn --name t1-impl --role implementer --var TASK=T1 \
    --var TASKS=docs/design/login/tasks.md --var BASE=feat/login --var BRANCH=feat/login-t1 \
    buff-bear@feat/login
$ ws machine spawn --name t1-impl --role implementer --var TASK=T1 … buff-bear@feat/login \
    -- "Review feedback to address, fix every item: 1. …"

$ ws machine wait t1-impl-d8efb24f t2-impl-3be0a9c1
$ ws machine wait --any --timeout 2h t1-impl-d8efb24f t2-impl-3be0a9c1

$ ws machine result PASS --file .ws-out/report.md
$ ws machine result CHANGES_REQUESTED --file - < review.md

$ ws machine children
{"workspaces":[{"id":"fix-login-d8efb24f","parent":"plan-auth-1a2b3c4d",…,"role":null,"result":null}],"hidden_count":0,"warnings":[]}

$ ws machine rm fix-login-d8efb24f
{"workspaces":[{"id":"fix-login-d8efb24f","parent":null,"removed":true,"error":null}],"warnings":[]}

$ ws machine roles
$ ws machine roles show reviewer
$ ws machine roles edit reviewer --model opus
$ ws machine roles rm reviewer
```

## See also

[`ws claude`](ws-claude.md), [`ws list`](ws-list.md), [`ws rm`](ws-rm.md),
[`ws review wait`](ws-review.md), [0044](../adrs/0044-workspace-trees.md),
[0046](../adrs/0046-ws-machine.md),
[0050](../adrs/0050-machine-wait-results-and-roles.md)

## Children on other environments

With a scope granted by a person (`ws claude --env-scope`), `ws machine spawn
--env <name>` starts a child on another enrolled environment in your scope
(`ws machine envs` lists it). `children`, `wait`, `logs` and `rm` reach that
child through the controller, which checks that you started it. When it
finishes, `ws machine wait` copies its result and report into your tree's
state, so they stay readable after `ws machine rm`. `result.report` of a remote
child is that local copy,
`state/<root>/machine/remote/<env-id>/<child>/report.md`, written the first time
a `wait` or `children` sees the result. A child that was never waited on and was
removed has no copy, so no report. A copy is read only by a caller whose
workspace started the child, or one of its ancestors. A report the environment
cut down is copied as it came, with a warning. Remote entries have no `stale`
field, because the controller's snapshot entry doesn't say how old it is; a
`wait` or `children` call for an offline environment is the only hint, as a
warning. An environment outside your
scope is `environment_out_of_scope` (exit 4).
