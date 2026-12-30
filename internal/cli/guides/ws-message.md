# ws message

```
ws message send <WORKSPACE> [--kind instruction|note|cancel|question] [--file <path> | --file - | <TEXT>]
ws message list [<WORKSPACE>] [--open]
ws message watch <WORKSPACE> [--after-seq N] [--wait DUR]
ws message reply <MESSAGE-ID> [--file <path> | --file - | <TEXT>] [--allow | --deny]
ws message feed [--wait DUR] [--version V]
ws message item <MESSAGE-ID>
ws message read <MESSAGE-ID>...
ws message allow <MESSAGE-ID> --sha256 <HASH>
```

The person's side of the mailbox: write to a workspace on this machine,
list the messages you sent and received, watch a workspace's messages as
they arrive (`watch`, see `ws llm message watch`), and answer a question or decide
an approval request sent to you, a child's
question that has waited 10 minutes, or a child's approval request to its
parent at any time. `feed` lists what the person is told or asked,
`item` shows one of its items with the whole body, and `read` marks items as
read. `allow` approves an action Claude Code blocked. A person, or the desktop
app, uses it.
Agents don't: an agent writes with `ws machine send`, `ask`, `reply` and
`inbox`.

## When to use it

- To give a running agent an instruction, a note, a cancel, or a question,
  use `send`. The message is stored from `person`, so the agent sees it as
  yours.
- To see what you sent, or what an agent is waiting on, use `list`; `--open`
  shows only the questions and approval requests to you that nobody has
  answered.
- To answer a question or decide an approval request, use `reply`.
- To see what the person is told or asked, use `feed`; `--wait` blocks until
  it changes. `item` shows one item in full, and `read` marks items as read.
- To let an agent run a blocked command once, use `allow`, after reading the
  whole command (`ws llm message allow`).

## Refused for agents

Inside an agent's workspace, or with `WS_AGENT_WORKSPACE` set, every
subcommand is refused with `person_only` (exit 4). This is guidance, not a
security boundary: a shell can change its own environment and directory. What
stops an agent is the strict policy's deny rule for `ws message`; a policy that
runs arbitrary Bash (`auto`, accept-edits, bypass, ask) does not have it.

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Inside an agent's workspace, or `WS_AGENT_WORKSPACE` set | `person_only` | 4 |
| No such workspace, or no such message (`item` and `read` look in the feed) | `workspace_not_found`, `no_message` | 3 |
| Bad arguments, a `--kind` a person doesn't send, `feed --wait` over `30s`, `read` with more than 100 ids, or an `allow` that can't be done | `usage` | 2 |
| `allow` of an item that is closed or no longer the newest blocked action | `not_a_question` | 4 |
| A message that takes no answer, or is already answered | `not_a_question`, `already_answered` | 4 |
| The ws daemon is not running: nothing was stored. Ask the person to start it (the desktop app does), then retry; with `details.idempotency_key` the message may have been stored: run `ws message list` | `daemon_unavailable` | 1 |

## Examples

```console
$ ws message send fix-login-d8efb24f "Stop and summarize where you are."
$ ws message list --open
$ ws message reply m-01JFA3C7XK3M9V0T8R4Q6W2B1D --allow "Go ahead."
```
