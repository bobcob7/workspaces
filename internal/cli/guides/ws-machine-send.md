# ws machine send

```
ws machine send <parent|person|WORKSPACE> [--kind instruction|note|cancel|answer] [--subject <S>] [--file <path> | --file - | <TEXT>] [--data <path> | --data -] [--reply-to <ID>] [--idempotency-key <K>]
```

Sends a message to your parent, to one of your descendants, or to the
person, and prints
it with its `state`. It does not wait for the recipient.

The target is `parent`, or the id of an ancestor or a descendant of your
workspace (here, or on an environment you reach). A sibling, a cousin or
anything else is `not_in_tree`; a workspace with no parent has `no_parent`.

`person` is the person who started you. Only a workspace with no parent may
name it: a child is refused with `use_parent` and messages `parent`. A
workspace made for another machine, or in a tree another machine started,
has `person_unavailable`.

## When to use it

- To tell the person something they should know and need not answer, such as
  that a long task finished or what you found (`send person`). If you need an
  answer to go on, use `ws machine ask` instead.
- To hand a child an instruction, or to cancel what it is doing (`--kind
  cancel`): messages go down as `instruction` by default.
- To tell your parent progress or a fact it did not ask for: messages go up
  as `note` by default. `instruction` and `cancel` up are `wrong_direction`.
- Send text that quotes anything you didn't write on stdin, with `--file -` and
  a quoted heredoc, `<<'EOF'`: inside double quotes the shell runs backticks and
  `$(...)`.
- To ask something and need the answer, use `ws machine ask`. To answer a
  question, use `ws machine reply`.

A `ws` runner agent can't run this command. It calls its `send_message` tool
(`text`), which sends a note to its parent, or to the person when it has none.

## Flags

| Flag | Meaning |
| --- | --- |
| `--kind <k>` | `instruction`, `note`, `cancel` or `answer`. Default: `instruction` down, `note` up. `--kind answer` needs `--reply-to` (prefer `reply`). `person` takes only a `note` |
| `--subject <S>` | One line, up to 200 characters |
| `--file <path>` | Read the text from a file; `--file -` reads stdin. Give the text this way or as `TEXT`, not both |
| `--data <path>` | Attach JSON up to 64 KiB; `-` reads stdin. `--file -` and `--data -` can't both read stdin |
| `--reply-to <ID>` | The message this one follows; it joins its thread |
| `--idempotency-key <K>` | Up to 128 characters. A retry with the same key stores nothing and prints the first message with `duplicate: true` |

The text is at most 32 KiB; longer is `message_too_large`. At most 30 messages
a minute and 300 an hour are accepted (`rate_limited`, with
`retry_after_s` in the error's `details`). Output is always JSON; `--json`
changes nothing.

## JSON output

```json
{"id":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","seq":18,"thread":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","kind":"instruction",
 "to":{"kind":"agent","workspace":"fix-login-d8efb24f","environment":"","relation":"child"},
 "state":"queued","duplicate":false,"answer":null,"warnings":[]}
```

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Run outside a workspace | `outside_workspace` | 2 |
| No text, a bad `--kind`, `--data` that isn't JSON | `usage` | 2 |
| `send person` with a `--kind` other than `note` | `usage` | 2 |
| `instruction` or `cancel` sent up | `wrong_direction` | 2 |
| Text over 32 KiB or data over 64 KiB | `message_too_large` | 2 |
| `--reply-to` names no message of yours | `no_message` | 3 |
| Target is not your parent, ancestor or descendant | `not_in_tree` | 4 |
| `parent` and you have none | `no_parent` | 4 |
| `person` from a child: message `parent` | `use_parent` | 4 |
| `person` from a tree made for, or started on, another machine | `person_unavailable` | 4 |
| `WS_AGENT_WORKSPACE` names another workspace than the working directory | `caller_mismatch` | 4 |
| The mailbox is full | `mailbox_full` | 4 |
| Too many messages in a minute or an hour | `rate_limited` | 1 |
| The ws daemon is not running: nothing was stored. Ask the person to start it (the desktop app does), then retry; with `details.idempotency_key` the message may have been stored: run `ws machine inbox --all` | `daemon_unavailable` | 1 |

## Examples

```console
$ ws machine send fix-login-d8efb24f "Use the v2 endpoint."
$ ws machine send person "The migration finished: 3 tables, no errors."
$ ws machine send parent --subject "progress" "Tests written, fixing the last one."
$ ws machine send fix-login-d8efb24f --kind cancel "Stop: the task changed."
$ printf 'long text' | ws machine send parent --file -
```
