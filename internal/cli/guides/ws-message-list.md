# ws message list

```
ws message list [<WORKSPACE>] [--open] [--json]
```

Lists the messages sent between you and a workspace on this machine, or
between you and every workspace when none is named. Each line is the id,
kind, state, the workspace on the other end, and the body. `--open` lists
only the questions and approval requests to you that nobody has answered
and that aren't closed or expired.

## Flags

| Flag | Meaning |
| --- | --- |
| `--open` | Only the questions and approval requests to you that nobody has answered |
| `--json` | Print the messages as JSON; without it, one line of text per message |

Inside an agent's workspace this is `person_only`.

## JSON output

```json
{"messages":[{"id":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","seq":4,"thread":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","reply_to":null,
  "kind":"question","from":{"kind":"agent","workspace":"fix-login-d8efb24f","environment":""},
  "to":{"kind":"person","workspace":"","environment":""},"subject":"","body":"Which branch?","data":null,
  "options":[],"decision":null,"state":"delivered","created_at":"2026-12-08T10:00:00Z","expires_at":null}],
 "warnings":[]}
```

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Inside an agent's workspace, or `WS_AGENT_WORKSPACE` set | `person_only` | 4 |
| No such workspace on this machine | `workspace_not_found` | 3 |
| More than one workspace, or a bad flag | `usage` | 2 |
| The ws daemon is not running: nothing was stored. Ask the person to start it (the desktop app does), then retry | `daemon_unavailable` | 1 |

## Examples

```console
$ ws message list --open
$ ws message list fix-login-d8efb24f --json
```
