# ws machine wait

```
ws machine wait [--any] [--ignore-questions] [--timeout <duration>] <workspace>...
```

Waits for children you started to finish, then prints each one's status,
outcome, and result. Run it as a **background** command and act on its
output when Claude Code tells you it exited; don't poll.

A workspace is named by its id, path, or agent session id, and must be
one of your descendants. A child already removed with `ws machine rm` can
still be named by its id while its result is kept: its status is `gone`.

Every 5 seconds it reads each child's session, its descendants' sessions,
and the results. A child is finished when its workspace is gone, or when
it is `idle` or `stopped`, none of its own children is `working` or
`starting`, and it has recorded a result or was already quiet at the
previous read. So a child waiting on its own children isn't finished.

## When to use it

- After `ws machine spawn`, to wait for one child or several in one call.
- `--any` to act on whichever child finishes first; run `wait` again for
  the rest.
- Then read each `result.report` file with your file tools, and remove
  the child with `ws machine rm` once you've used it. The result stays
  readable after the child is removed, until your tree's root is removed.

## Flags

| Flag                   | Meaning                                                      |
| ---------------------- | ------------------------------------------------------------ |
| `--any`                | Return when any one child has finished                       |
| `--ignore-questions`   | Keep waiting although a child asked you a question or for an approval |
| `--timeout <duration>` | Give up after this long, such as `90m`; default `60m`        |

Output is always JSON; `--json` changes nothing.

## JSON output

```json
{
  "children": [
    {"id": "t1-impl-d8efb24f", "environment": "local", "session": "e8cdf5d8", "role": "implementer",
     "status": "idle", "finished": true, "outcome": "pass",
     "result": {"verdict": "PASS", "outcome": "pass",
                "report": "/…/state/orch-1a2b3c4d/machine/t1-impl-d8efb24f/report.md",
                "recorded_at": "2026-11-06T18:04:05Z"},
     "progress": {"name": "login form", "total": 3, "done": 3, "note": null, "updated_at": "2026-11-06T18:03:50Z"},
     "rollup": {"total": 3, "done": 3, "fraction": 1.0},
     "error": null,
     "runner": "claude",
     "model": "claude-haiku-5-5",
     "ws_runner": null}
  ],
  "warnings": []
}
```

One item per workspace named, in order. `status` is `working`, `idle`,
`starting`, `stopped`, `unknown`, `running`, or `gone`. `outcome` is
`pass` or `fail` from the child's verdict, `missing` when it finished
without recording one, or `pending` when it hasn't finished. When it
finished blocked with no verdict, `outcome` is the block's reason:
`approval`, `input`, `signed_out`, `limited`, `failed` or `interrupted`. `limited` (a usage
or rate limit) is produced only by a `claude-headless` child; a `--bg` child
never reports it. A `claude-headless` child that needs approval for a tool use
(`approval`) or isn't signed in (`signed_out`) ends the wait the same way, with
`child_failed`. A `claude-headless` child whose turn the `ws` daemon's restart
or a dead `claude` cut off is `interrupted`: its message was not resent, and
its `blocked.detail` says which turn. A person's `ws continue <id>` sends it
a continue message; send your own with the daemon only if a person asks. `role` is the role it was spawned with, or `null`; `result` is
`null` until it records one.

The full list of `outcome` values is `pass`, `fail`, `missing`, `pending`,
`approval`, `input`, `signed_out`, `limited`, `failed` and `interrupted`. A
recorded verdict always wins: a child that was blocked or `interrupted` and
was then resumed (a person's `ws continue <id>`, or a message) and recorded a
verdict reports `pass` or `fail` from the verdict its resumed run recorded,
and the interruption is no longer shown. With no verdict, the block's reason
is the outcome, and a child with no verdict and no block is `missing`: so a
headless child stopped on purpose (`ws stop`, or `ws machine rm`) is
`missing`, not `interrupted`. `interrupted` is only for a turn a daemon
restart or a dead `claude` cut off.

`blocked` is `{"reason", "detail"}` when the child can't go on by itself
(a permission prompt, input it is waiting for, not signed in), else `null`.
`signed_out`: the child's Claude Code isn't signed in; tell a person, don't
respawn.

`progress` is the child's own `ws machine progress` record, or `null` if it
never reported, and `rollup` sums its steps and its descendants':
`{"total", "done", "fraction"}`. A finished child with no record counts as one
step, done if it passed. `rollup` is `null` until a step is planned. See
`ws llm machine progress`.

`permission_policy` (`strict`, `auto`, `accept-edits`, `bypass` or `ask`) is
present for a `claude-headless` child and absent for the others; `strict` is
the default and the only one that enforces an allow list.

`runner` is `claude`, `ws` or `claude-headless`, and `model` the model the child runs (for
a Claude child, the one its last answer came from), or `null` when not
known. For a `ws` child, `ws_runner` is `{"model_alias", "endpoint",
"exit", "steps", "restarts", "usage": {"requests", "prompt_tokens",
"completion_tokens"}, "wall_seconds", "usage_file", "endpoint_changes"}`,
otherwise `null`. `endpoint` and `model` are the ones the child used last:
when an endpoint fails mid-run, a `ws` child moves to the endpoint its
model names in `config.toml` at that moment, and `endpoint_changes`
counts those moves.
A `claude-headless` child has `"ws_runner": null` and its own
`claude_headless` object instead (the key is left out for other children):
`{"claude_version", "model", "conversation_id", "config_dir",
"config_dir_mode", "turns", "profile_tokens",
"usage": {"requests", "prompt_tokens", "completion_tokens"}, "cost_usd"}`.
The child's `session` is its own `rn-…` id: the one spawn printed, the same
in `children` and after a daemon restart. `conversation_id` is Claude's
conversation uuid. `claude_version` and `model` are `null` until known;
`config_dir` is `null` for the daemon's own (shared) Claude config, which
`config_dir_mode` says as `shared`, and `workspace` when the run has a dir
of its own. `usage` and `cost_usd` are totals over every
turn and keep growing across `ws` daemon restarts and resumes;
`profile_tokens` is the first request of the session and never resets.
`exit` is `null` while it runs, `done` when the model recorded its
verdict, or why the runner stopped and recorded a fail verdict itself:
`max_steps`, `timeout`, `max_tokens`, `endpoint_down`,
`endpoint_rejected` (`config.toml` points the model at an endpoint that
can't run it; the report says why, so tell a person), `model_no_tools`,
`model_missing`, `malformed_tool_calls`, `no_result`, `looping`,
`context_overflow`, `crashed`, `stopped` or `internal`. Any `exit` but
`done` means the model or endpoint couldn't do the task: consider spawning
it again with `--runner claude`. `usage_file` stays readable after `ws
machine rm`.

An item's `error` is `child_failed` when it finished with outcome `fail`,
`missing`, or a block reason, and `wait_timeout` when it hadn't finished at the timeout
(with `--any`, only when no child finished). Exit 0 means every child
finished and passed.

## Children on other environments

A child you started on another environment with `ws machine spawn --env` is
waited for the same way. Its environment is asked every 10 seconds. When it
finishes, its result and report are copied into your tree's state, so
`result.report` stays readable after `ws machine rm`. An item's `environment`
is `local` or the environment's name; for a child whose copy is all that's
left, it is that environment's id.

A remote child's `rollup` is merged from its environment's last snapshot, as
`children` does it: an offline environment counts that snapshot, and a removed
child keeps the done steps its last snapshot showed, as `retained`.

## Exit codes

| Situation                                                | Error code            | Exit |
| -------------------------------------------------------- | --------------------- | ---- |
| Run outside a workspace                                  | `outside_workspace`   | 2    |
| No workspace, or `--timeout` not positive                | `usage`               | 2    |
| Not a workspace, nor a removed child with a kept result; a removed remote child whose copy lacks you as an ancestor (a live one is `not_descendant`) | `workspace_not_found` | 3    |
| Not one you started, or theirs                           | `not_descendant`      | 4    |
| An item: finished with a failing verdict, or none        | `child_failed`        | 1    |
| An item: still not finished at the timeout; run `wait` again | `wait_timeout`    | 1    |
| An item: the child (or a descendant) asked you a question or for an approval; the item's `messages` name it, answer with `ws machine reply`, then `wait` again | `child_input` | 1 |

On `child_failed` with outcome `missing`, read the child's log with
`ws machine logs <id>` to see why it stopped; if it hit a usage limit,
tell a person.

## Examples

```console
$ ws machine wait t1-impl-d8efb24f
$ ws machine wait t1-impl-d8efb24f t2-impl-3be0a9c1
$ ws machine wait --any --timeout 2h t1-impl-d8efb24f t2-impl-3be0a9c1
```
