# ws message read

```
ws message read <MESSAGE-ID>... [--json]
```

Marks feed items as read, so they leave the open feed. It closes a
`message`, `loop_blocked`, `untrusted` or `blocked_action` item. Give at
most 100 ids. Every id is found in the feed before any is marked: one
unknown id is `no_message`, and nothing is marked. A repeated id counts once.

## Flags

| Flag | Meaning |
| --- | --- |
| `--json` | Print `{"marked", "warnings"}`; without it, one line: `marked N as read` |

## JSON output

```json
{"marked":2,"warnings":[]}
```

`marked` is the number of items the daemon recorded as read.

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Inside an agent's workspace, or `WS_AGENT_WORKSPACE` set | `person_only` | 4 |
| An id that is not in the feed | `no_message` | 3 |
| More than 100 ids | `usage` | 2 |
| The ws daemon is not running: nothing was marked. Ask the person to start it (the desktop app does), then retry | `daemon_unavailable` | 1 |

## Examples

```console
$ ws message read m-01JFA3C7XK3M9V0T8R4Q6W2B1D
$ ws message read m-01JFA3C7XK3M9V0T8R4Q6W2B1D m-01JFA3D7XK3M9V0T8R4Q6W2B1D --json
```
