# ws message item

```
ws message item <MESSAGE-ID> [--json]
```

Shows one item of the feed (see `ws llm message feed`) with its whole body.
The feed cuts a long body at 4 KiB; this prints all of it. It marks nothing
as read. A `blocked_action` item's `body` is empty: its command is
`blocked.command`, and without `--json` the command, its `sha256` and why it
was blocked are printed instead. It also finds a closed item that is too old or too far down to be
listed any more. An id that never was an item, or whose workspace was
removed, is `no_message`.

## Flags

| Flag | Meaning |
| --- | --- |
| `--json` | Print the item as JSON; without it, the line the feed prints, then the body, or a blocked action's command, hash and reason |

## JSON output

The item has the keys of an item in `ws message feed --json`:

```json
{"id":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","workspace":"fix-login-d8efb24f","workspace_name":"Fix login","parent_name":"","loop":"",
 "type":"question","via":"person","title":"Merge now?","body":"…the whole body…","truncated":false,
 "options":["Yes","Wait"],"quiet":false,"open":true,"closed":null,"created_at":"2026-12-08T10:05:00Z",
 "closed_at":null,"answer":null,"blocked":null,"untrusted":null}
```

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Inside an agent's workspace, or `WS_AGENT_WORKSPACE` set | `person_only` | 4 |
| No such item | `no_message` | 3 |
| The item wasn't found and a tree's mail can't be read | `internal` | 1 |
| The ws daemon is not running: nothing was read. Ask the person to start it (the desktop app does), then retry | `daemon_unavailable` | 1 |

## Examples

```console
$ ws message item m-01JFA3C7XK3M9V0T8R4Q6W2B1D --json
```
