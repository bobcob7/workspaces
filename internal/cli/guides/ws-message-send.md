# ws message send

```
ws message send <WORKSPACE> [--kind instruction|note|cancel|question] [--file <path> | --file - | <TEXT>] [--json]
```

Sends a message to a workspace on this machine, as the person. The
message is stored from `person` and goes to the workspace's mailbox, where
its agent reads it with `ws machine inbox`. The default kind is
`instruction`.

## Flags

| Flag | Meaning |
| --- | --- |
| `--kind <kind>` | `instruction`, `note`, `cancel` or `question`; a person sends no other kind |
| `--file <path>` | Read the text from a file; `--file -` reads stdin |
| `--json` | Print the stored message as JSON; without it, one line of text |

Give the text as the argument or with `--file`, not both. Text over 32 KiB
is `message_too_large`. Inside an agent's workspace this is `person_only`.

## JSON output

```json
{"id":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","seq":12,"thread":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","kind":"instruction",
 "to":{"kind":"agent","workspace":"fix-login-d8efb24f","environment":""},
 "state":"queued","duplicate":false,"answer":null,"warnings":[]}
```

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Inside an agent's workspace, or `WS_AGENT_WORKSPACE` set | `person_only` | 4 |
| No such workspace on this machine | `workspace_not_found` | 3 |
| No text, or a `--kind` a person doesn't send | `usage` | 2 |
| Text over 32 KiB | `message_too_large` | 2 |
| The ws daemon is not running: nothing was stored. Ask the person to start it (the desktop app does), then retry; with `details.idempotency_key` the message may have been stored: run `ws message list` | `daemon_unavailable` | 1 |

## Examples

```console
$ ws message send fix-login-d8efb24f "Stop and summarize where you are."
$ ws message send --kind question fix-login-d8efb24f --file question.md --json
```
