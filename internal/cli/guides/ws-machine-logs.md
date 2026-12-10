# ws machine logs

```
ws machine logs [--tail <n>] [--format json|text|markdown] [--kinds <k,k>]
                [--since <seq>] [--follow [--follow-timeout <duration>]] <workspace>
```

Prints the log of a child you started, as JSON. For a child on `ws`'s
own runner (`runner: "ws"`), it's the last events of its transcript: each
request, the model's replies and tool calls, the tool results (MCP tools
included), retries, context compaction, and why it stopped. For a Claude child it's the text of
`claude logs <session>`.

A workspace is named by its id, path, or session id, and must be one of
your descendants. A child already removed with `ws machine rm` can still be
named by its id while its state is kept; otherwise it's
`workspace_not_found`.

## When to use it

- After `ws machine wait` reports a child `fail` or `missing`, to see what
  it did and why it stopped. For a `ws` child, also read
  `result.report`, whose first line names the reason.
- Instead of `claude logs`, which doesn't know `ws` runner sessions
  (`rn-…`).
- To see why a child is `blocked` (`blocked` in the reply). A Claude child
  that Claude Code no longer lists gives a `session not listed by Claude Code`
  warning instead of its log.
- To watch a child while it runs: `--follow`, as a background command. To
  wait for it to finish, use `ws machine wait`.

## Flags

| Flag         | Meaning                                       |
| ------------ | --------------------------------------------- |
| `--tail <n>` | The last n events; `0` for all; default `200`; applied after `--kinds` and `--since` |
| `--format <f>` | `json` (default), `text` or `markdown`: the last two put the rendering in `text` and `format`, and leave `events` empty |
| `--kinds a,b` | Only these event kinds |
| `--since <seq>` | Only events whose `seq` is greater (each event has `v` and `seq`) |
| `--follow` | Print events as they are written, one JSON object per line, until the child finishes; only for `ws` and headless children, a `--bg` child is `usage` |
| `--follow-timeout <d>` | How long `--follow` runs at most; default `10m`, max `60m` |

Output is always JSON; `--json` changes nothing.

## Following

`--follow` prints `{"event":{…}}` per event (`{"text":"…"}` with `--format text`
or `markdown`) and ends with `{"end":"finished"}` when the child has
recorded a result or is gone, or `{"end":"timeout"}`. Resume with `--since`
and the last `seq` you saw.

It also prints `{"mail":{"id","kind","state","from","to"}}` for each message
to or from the child that is `queued`, `held` or `cancelled` and that the
child has not taken yet, so you see a message before its event exists. Each
message is printed once, and not again once a `message_in` event for it has
been read; a message taken between two reads can still be printed once before
its event shows.
`--kinds` and `--since` filter events only. If the ws daemon is not running,
the follow goes on with its events and prints one `{"warning":"…"}` line
instead of failing. A refusal the daemon answers with (a permission or a bad
request) is an error and ends the follow, since it would never show mail.

`--follow` needs your own workspace to be known: it checks the working
directory against `WS_AGENT_WORKSPACE` before any output, so a `--follow` run
from another workspace's shell, or outside any workspace, fails with
`caller_mismatch` (exit 4) or `outside_workspace` (exit 2). It also asks the daemon for mail on
every poll. With `--format text` the output has terminal control characters
and escape sequences removed (newline and tab stay).

## JSON output

```json
{
  "id": "t1-impl-d8efb24f",
  "session": "rn-3f2a9c1e",
  "runner": "ws",
  "model": "qwen/qwen3.5-9b",
  "events": [
    {"time": "2026-11-13T17:46:01Z", "step": 1, "kind": "request", "messages": 2, "tools": 7, "estimated_tokens": 3120},
    {"time": "2026-11-13T17:46:09Z", "step": 1, "kind": "response", "content": "",
     "tool_calls": [{"id": "call_ab12cd34", "name": "read_file", "arguments": "{\"path\":\"docs/design/x/tasks.md\"}"}],
     "stop_reason": "tool_calls", "usage": {"input_tokens": 3051, "output_tokens": 41}},
    {"time": "2026-11-13T17:46:09Z", "step": 1, "kind": "tool_result", "id": "call_ab12cd34", "name": "read_file",
     "ok": true, "bytes": 8123, "truncated": false, "text": "1\t# x: tasks\n…"},
    {"time": "2026-11-13T18:04:20Z", "step": 31, "kind": "exit", "reason": "done", "message": "", "verdict": "PASS"}
  ],
  "text": null,
  "truncated": true,
  "warnings": []
}
```

- `events`: a `ws` child's transcript events, oldest first. `kind` is
  `start`, `request`, `response`, `tool_result`, `invalid_call`, `nudge`,
  `compaction`, `truncated`, `retry`, `endpoint_changed`,
  `endpoint_rejected`, `config_warning`, `mcp_start`, `mcp_error`,
  `tool_search`, `restart` or `exit`. `endpoint_changed` means the child
  moved to the endpoint `config.toml` names now after its endpoint
  failed; `endpoint_rejected` names an endpoint it refused to move to,
  and why. Secrets are already replaced by
  `[redacted]`. It's `[]` for a Claude child.
- `model`: as in `ws machine wait`.
- `text`: a Claude child's `claude logs` output, else `null`.
- `truncated`: `true` when `--tail` left older events out.

## Children on other environments

For a child on another environment, `ws machine logs` prints the last `--tail`
lines of its log on that environment as `text`, with `"environment"` set and
`events` empty. Once the child is removed its log isn't kept, so it is
`workspace_not_found`.

## Exit codes

| Situation                                         | Error code            | Exit |
| ------------------------------------------------- | --------------------- | ---- |
| Run outside a workspace                           | `outside_workspace`   | 2    |
| No workspace, more than one, or `--tail`, `--since` or `--follow-timeout` bad, unknown `--format`, or `--follow` on a `--bg` child | `usage`               | 2    |
| `--follow` with `WS_AGENT_WORKSPACE` naming another workspace than the working directory's | `caller_mismatch` | 4 |
| Not a workspace, nor a removed child with state   | `workspace_not_found` | 3    |
| Not one you started, or theirs                    | `not_descendant`      | 4    |
| `claude logs` failed; `details.stderr`            | `claude_failed`       | 1    |

## Examples

```console
$ ws machine logs t1-impl-d8efb24f
$ ws machine logs --tail 20 rn-3f2a9c1e
$ ws machine logs --tail 0 t1-impl-d8efb24f
$ ws machine logs --format text --kinds response,tool_result t1-impl-d8efb24f
$ ws machine logs --follow --since 41 t1-impl-d8efb24f
```
