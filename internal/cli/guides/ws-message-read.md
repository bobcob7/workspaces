# ws message read

```
ws message read <MESSAGE-ID>... [--json]
```

Marks feed items as read, so they leave the open feed. It closes a
`message`, `loop_blocked`, `untrusted` or `blocked_action` item. A `question`
closes too, as `read`, when its agent has ended (`agent_ended`) and it was asked
of you; while the agent lives, a question stays open and can still be answered.
Only you can do this: an agent gets `person_only`. Give at
most 100 ids. Every id is found and checked before any is marked: an unknown
id is `no_message`, a child's question (`via` `child`), which isn't addressed
to you, is `not_in_tree`, and either marks nothing. A repeated id counts once.

## Flags

| Flag | Meaning |
| --- | --- |
| `--json` | Print `{"marked", "warnings"}`; without it, one line: `marked N as read` |

## JSON output

```json
{"marked":2,"warnings":[]}
```

`marked` is the number of ids the daemon accepted, not the number that
changed: an item already read, or an answered question, is counted too.

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Inside an agent's workspace, or `WS_AGENT_WORKSPACE` set | `person_only` | 4 |
| An id that is no item | `no_message` | 3 |
| A child's question | `not_in_tree` | 4 |
| More than 100 ids | `usage` | 2 |
| The ws daemon is not running: nothing was marked. Ask the person to start it (the desktop app does), then retry | `daemon_unavailable` | 1 |

## Examples

```console
$ ws message read m-01JFA3C7XK3M9V0T8R4Q6W2B1D
$ ws message read m-01JFA3C7XK3M9V0T8R4Q6W2B1D m-01JFA3D7XK3M9V0T8R4Q6W2B1D --json
```
