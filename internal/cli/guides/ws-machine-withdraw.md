# ws machine withdraw

```
ws machine withdraw <ID>
```

Withdraws a question you asked, of your parent, a descendant or the person,
so that it takes no answer, and prints it.
A `ws machine ask --wait` on it ends with `"closed": "withdrawn"`.

## When to use it

- When you no longer need the answer: you found it, or the task changed.
- To get under the limit of 5 open questions (`too_many_open`).

Output is always JSON; `--json` changes nothing.

## JSON output

```json
{"id":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","seq":18,"thread":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","kind":"question",
 "to":{"kind":"agent","workspace":"plan-auth-1a2b3c4d","environment":"","relation":"parent"},
 "state":"cancelled","duplicate":false,"answer":null,"warnings":[]}
```

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Run outside a workspace | `outside_workspace` | 2 |
| Not exactly one id | `usage` | 2 |
| No message with this id was sent by you | `no_message` | 3 |
| The question is already answered | `already_answered` | 4 |
| The message isn't an open question or approval request | `not_a_question` | 4 |
| `WS_AGENT_WORKSPACE` names another workspace than the working directory | `caller_mismatch` | 4 |
| The ws daemon is not running: nothing was stored. Ask the person to start it (the desktop app does), then retry | `daemon_unavailable` | 1 |

## Examples

```console
$ ws machine withdraw m-01JFA3C7XK3M9V0T8R4Q6W2B1D
```
