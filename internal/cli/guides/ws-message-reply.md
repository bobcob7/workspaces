# ws message reply

```
ws message reply <MESSAGE-ID> [--file <path> | --file - | <TEXT>] [--allow | --deny] [--json]
```

Answers a question, or decides an approval request, sent to you, as the
person. You can also answer a question a child asked its parent once it is 10
minutes old and unanswered, which `ws message feed` lists with `via` `child`, and decide a child's approval
request to its parent at any time. The reply goes back to the agent that asked, and joins the
question's thread. A question takes one answer.

## Flags

| Flag | Meaning |
| --- | --- |
| `--file <path>` | Read the text from a file; `--file -` reads stdin |
| `--allow` | Allow an approval request; the text is optional |
| `--deny` | Deny an approval request; the text is optional |
| `--json` | Print the stored reply as JSON; without it, one line of text |

A question takes text, not `--allow` or `--deny`. An approval request takes
one of them. A request with `data.input_clipped: true` shows only the start
of the tool input, so it can only be denied. Any other message that isn't addressed to you is `no_message`.

## JSON output

```json
{"id":"m-01JFA3D7XK3M9V0T8R4Q6W2B1D","seq":13,"thread":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","kind":"answer",
 "to":{"kind":"agent","workspace":"fix-login-d8efb24f","environment":""},
 "state":"queued","duplicate":false,"answer":null,"warnings":[]}
```

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Inside an agent's workspace, or `WS_AGENT_WORKSPACE` set | `person_only` | 4 |
| No such message, or it isn't yours to answer | `no_message` | 3 |
| No text for a question, no `--allow`/`--deny` for an approval request, or `--allow` of a clipped input | `usage` | 2 |
| The message is not a question or approval request, is expired or cancelled, or `--allow`/`--deny` on a question | `not_a_question` | 4 |
| The message is already answered | `already_answered` | 4 |
| The ws daemon is not running: nothing was stored. Ask the person to start it (the desktop app does), then retry; with `details.idempotency_key` the reply may have been stored: run `ws message list` | `daemon_unavailable` | 1 |

## Examples

```console
$ ws message reply m-01JFA3C7XK3M9V0T8R4Q6W2B1D "Use v2; v1 is going away."
$ ws message reply m-01JFA3C7XK3M9V0T8R4Q6W2B1D --deny "Too risky: ask me first."
```
