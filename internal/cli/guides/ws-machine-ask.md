# ws machine ask

```
ws machine ask <parent|WORKSPACE> [--subject <S>] [--option <O>]... [--expires <DUR>] [--wait <DUR>] [--file <path> | --file - | <TEXT>] [--data <path> | --data -] [--idempotency-key <K>]
```

Asks your parent or a descendant a question and prints it. Without
`--wait` it returns at once; the answer arrives in your `ws machine inbox`.

## When to use it

- When you are blocked on a decision only your parent (or a child) can make.
  Prefer `--wait` for a short wait; for a long one, carry on and read
  `ws machine inbox --open` later.
- You may have at most 5 open questions at a time (`too_many_open`).

## Flags

| Flag | Meaning |
| --- | --- |
| `--subject <S>` | One line, up to 200 characters |
| `--option <O>` | An answer you expect; repeatable, up to 10 of up to 100 characters. Free text is still accepted |
| `--expires <DUR>` | The question expires after this long and no longer counts as open. Default: never |
| `--wait <DUR>` | Block until an answer arrives or `DUR` passes, at most `9m30s` (the Bash tool's ceiling). Default: return at once |
| `--file <path>` | Read the text from a file; `--file -` reads stdin |
| `--data <path>` | Attach JSON up to 64 KiB; `-` reads stdin |
| `--idempotency-key <K>` | A retry with the same key stores nothing and prints the first question with `duplicate: true` |

The target rules and limits are those of `ws machine send`. Output is
always JSON; `--json` changes nothing.

## JSON output

```json
{"id":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","seq":18,"thread":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","kind":"question",
 "to":{"kind":"agent","workspace":"plan-auth-1a2b3c4d","environment":"","relation":"parent"},
 "state":"answered","duplicate":false,
 "answer":{"id":"m-01JFA3D…","seq":19,"kind":"answer","body":"v2","state":"read"},"warnings":[]}
```

With `--wait`, `answer` is the answering message (the shape of an `inbox`
item), or `null` with `"timed_out": true` when `DUR` passed first; a
timeout exits 0. Without `--wait` `answer` is `null`.

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Run outside a workspace | `outside_workspace` | 2 |
| No text, too many or too long `--option`, `--wait` over `9m30s` | `usage` | 2 |
| Text over 32 KiB or data over 64 KiB | `message_too_large` | 2 |
| Target is not your parent, ancestor or descendant | `not_in_tree` | 4 |
| `parent` and you have none | `no_parent` | 4 |
| `WS_AGENT_WORKSPACE` names another workspace than the working directory | `caller_mismatch` | 4 |
| You already have 5 open questions | `too_many_open` | 4 |
| The mailbox is full | `mailbox_full` | 4 |
| Too many messages in a minute or an hour | `rate_limited` | 1 |
| The ws daemon is not running: nothing was stored. Ask the person to start it (the desktop app does), then retry; with `details.idempotency_key` the message may have been stored: run `ws machine inbox --all` | `daemon_unavailable` | 1 |

## Examples

```console
$ ws machine ask parent --option v1 --option v2 --wait 5m "Which endpoint, v1 or v2?"
$ ws machine ask parent --subject "Schema" --expires 2h --file question.md
```
