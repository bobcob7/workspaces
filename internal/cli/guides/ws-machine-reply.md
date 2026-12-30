# ws machine reply

```
ws machine reply <MESSAGE-ID> [--file <path> | --file - | <TEXT>] [--data <path> | --data -] [--allow | --deny] [--idempotency-key <K>]
```

Answers a question sent to you, or decides an approval request sent to
you, and prints your reply. The reply goes to the asker and joins the
question's thread.

## When to use it

- When `ws machine inbox` shows a `question`: `reply` with the answer.
- When it shows an `approval_request`: `reply --allow` or `--deny`, with the
  reason as the text. One whose input is too long to show whole
  (`input_truncated` in its data) can only be denied: an allow is `usage`.
  Ask the child to make a smaller call.
- A question can be answered once. A second reply is `already_answered`.
  The person may have answered a child's question after 10 minutes, or decided
  a child's approval request to you at any time.

Send text that quotes anything you didn't write on stdin, with `--file -` and a
quoted heredoc, `<<'EOF'`: inside double quotes the shell runs backticks and
`$(...)`.

## Flags

| Flag | Meaning |
| --- | --- |
| `--file <path>` | Read the text from a file; `--file -` reads stdin |
| `--data <path>` | Attach JSON up to 64 KiB; `-` reads stdin |
| `--allow` | Allow an approval request; the text is optional |
| `--deny` | Deny an approval request; the text is optional. Only for an `approval_request`, else `not_a_question`; an approval request needs one of them |
| `--idempotency-key <K>` | A retry with the same key stores nothing and prints the first reply with `duplicate: true` |

A message that is not addressed to you is `no_message`. Output is always
JSON; `--json` changes nothing.

## JSON output

```json
{"id":"m-01JFA3D7XK3M9V0T8R4Q6W2B1D","seq":19,"thread":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","kind":"answer",
 "to":{"kind":"agent","workspace":"fix-login-d8efb24f","environment":"","relation":"child"},
 "state":"queued","duplicate":false,"answer":null,"warnings":[]}
```

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Run outside a workspace | `outside_workspace` | 2 |
| No text for a question, no `--allow`/`--deny` for an approval request, or both | `usage` | 2 |
| `--allow` of an approval request whose input was cut | `usage` | 2 |
| Text over 32 KiB or data over 64 KiB | `message_too_large` | 2 |
| No such message, or it isn't addressed to you | `no_message` | 3 |
| The message is not a question or approval request, is expired, or `--allow`/`--deny` on a question | `not_a_question` | 4 |
| The message is already answered | `already_answered` | 4 |
| `WS_AGENT_WORKSPACE` names another workspace than the working directory | `caller_mismatch` | 4 |
| The ws daemon is not running: nothing was stored. Ask the person to start it (the desktop app does), then retry; with `details.idempotency_key` the reply may have been stored: run `ws machine inbox --all` | `daemon_unavailable` | 1 |

## Examples

```console
$ ws machine reply m-01JFA3C7XK3M9V0T8R4Q6W2B1D "Use v2; v1 is going away."
$ ws machine reply m-01JFA3C7XK3M9V0T8R4Q6W2B1D --deny "Too risky: ask a person."
```
