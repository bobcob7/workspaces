# ws message watch

```
ws message watch <WORKSPACE> [--after-seq N] [--wait DUR] [--json]
```

Reads the messages to or from a workspace on this machine whose seq is
greater than `--after-seq`, oldest first, in one call to the daemon. It also
lists the decisions on approval requests to the workspace, whoever made them,
so that a viewer sees the request settled. With
`--wait` it blocks until a message arrives or the wait passes. It marks
nothing as read. The live view is built on it: keep the `next_seq` of each
answer and pass it as `--after-seq` on the next call.

## Flags

| Flag | Meaning |
| --- | --- |
| `--after-seq N` | Only the messages whose seq is greater than `N`; default `0`, which is all of them |
| `--wait DUR` | Block up to `DUR` for a message when none is there yet; at most `30s`; default `0` |
| `--json` | Print `{"messages", "next_seq", "warnings"}`; without it, one line of text per message |

`next_seq` is the seq to continue from. With nothing new it is the
`--after-seq` you passed, so a timed-out wait changes nothing.

## JSON output

```json
{"messages":[{"id":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","seq":13,"thread":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","reply_to":null,
  "kind":"note","from":{"kind":"agent","workspace":"fix-login-d8efb24f","environment":""},
  "to":{"kind":"person","workspace":"","environment":""},"subject":"","body":"Tests pass.","data":null,
  "options":[],"decision":null,"state":"read","created_at":"2026-12-08T10:05:00Z","expires_at":null}],
 "next_seq":13,"warnings":[]}
```

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Inside an agent's workspace, or `WS_AGENT_WORKSPACE` set | `person_only` | 4 |
| No such workspace on this machine | `workspace_not_found` | 3 |
| No workspace named, a negative `--after-seq`, or a `--wait` over `30s` | `usage` | 2 |
| The ws daemon is not running: nothing was read. Ask the person to start it (the desktop app does), then retry | `daemon_unavailable` | 1 |

## Examples

```console
$ ws message watch fix-login-d8efb24f --after-seq 0 --json
$ ws message watch fix-login-d8efb24f --after-seq 12 --wait 25s --json
```
