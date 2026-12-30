# ws message

People and the desktop app write to agents with `ws message`. Agents
can't run it: inside an agent's workspace every subcommand is refused.
The agent's side is [`ws machine send`, `ask`, `reply` and `inbox`](ws-machine.md#ws-machine-send-ask-reply-and-inbox).
The guides (`ws llm message`, `ws llm message send`, `list`, `reply`, `feed`, `item`, `read`, `allow`) list every flag
and error; this page is the reference (agent-comms design §4.5,
§8.3; notifications design §8, The feed).

## Synopsis

```
ws message send <WORKSPACE> [--kind instruction|note|cancel|question] [--file <PATH> | --file - | <TEXT>] [--json]
ws message list [<WORKSPACE>] [--open] [--json]
ws message watch <WORKSPACE> [--after-seq N] [--wait DUR] [--json]
ws message reply <MESSAGE-ID> [--file <PATH> | --file - | <TEXT>] [--allow | --deny] [--json]
ws message feed [--wait DUR] [--version V] [--json]
ws message item <MESSAGE-ID> [--json]
ws message read <MESSAGE-ID>... [--json]
ws message allow <MESSAGE-ID> --sha256 <HASH> [--json]
```

- `feed` lists what the person is told or asked: open questions and approval
  requests, messages from agents, blocked loop runs, denied actions
  (`blocked_action`) and folders `ws` couldn't record trust for (`untrusted`, one
  open item per workspace, closed when `ws` next records it). A
  `blocked_action` item comes from the `PermissionDenied` hook `ws` adds to its
  Claude sessions on this machine ([ws claude](ws-claude.md)); a
  `claude-headless` agent's is listed when the auto mode classifier denied it.
  Each item has `runner` (`claude`, `claude-headless` or `ws`) and
  `agent_ended` (it has exited and can't be started again; never for `claude`).
  It is the desktop app's feed (`Mail.Feed`). With
  `--wait` it blocks up to 30s until the feed is no longer the `--version` you
  pass; its `version`
  is what to pass next time. A child's question nobody answered for 10 minutes
  is listed with `via` `child` and its parent's name in `parent_name`; a
  blocked loop's name is in `loop`. An ended child's open question isn't
  listed. `answer.delivery` is `read` once the answer is in the input of a
  `claude-headless` or `ws` agent, and `notified` once a `claude` agent is told
  of it. A body and an answer's text are cut at
  4 KiB, and a very large feed is cut further (`ws llm message feed`).
- `item` shows one item with its whole body, even a closed one that the feed
  no longer lists. A `blocked_action` item's `body` is empty: its command is
  `blocked.command`, printed with its hash and reason without `--json`. An id that never was an item, or whose workspace was
  removed, is `no_message`.
- `read` marks feed items as read (`Mail.Receipt`), so they leave the open
  feed. It closes a `message`, `loop_blocked`, `untrusted` or `blocked_action` item,
  and a `question` asked of you whose agent has ended; a live agent's question
  stays open. Up to 100 ids; an
  unknown id, or a child's question (`not_in_tree`), marks nothing.

- `allow` approves a `blocked_action` item (`Mail.Allow`), so the agent runs
  the command once. `--sha256` is the item's `command_sha256`, for the command
  you were shown. The daemon types the approval into the session, retrying for
  10 minutes while a dialog is open; a restart forgets an approval that waits.
  One that may have reached Claude is never offered or typed again
  (`maybe_sent`). It is refused for an item that can't be allowed
  (`blocked.allow_refused`: `not_bash`, `subagent`, `too_long`,
  `hidden_characters`, `no_reviewer`, `blocked_again`, `maybe_sent`,
  `no_terminal` for an agent that isn't `claude`, and `unreadable_record` when
  `ws` can't read the workspace's session record, so how its agent runs is
  unknown), that is
  closed, or that another blocked action of the workspace followed.
- `send` stores the message from `person`, so the agent reads it as the
  person's. The default kind is `instruction`. `--kind question` asks the
  agent something, and the agent answers with `ws machine reply`.
- `list` shows the messages between you and one workspace on this machine, or
  between you and every workspace when none is named. `--open` shows only the
  questions and approval requests to you that nobody has answered, and that
  aren't closed or expired.
- `watch` reads one workspace's messages after a seq, in one call to the
  daemon (`Mail.Watch`). With `--wait` it blocks up to 30s for the next one.
  Its `next_seq` is the seq to pass on the next call; the desktop app's live
  view is built on it. It marks nothing as read. It also lists the decisions
  on approval requests to the workspace, whoever made them.
- `reply` answers a question, or decides an approval request, sent to you, or
  a child's question to its parent that has waited 10 minutes, or a child's
  approval request to its parent at any time. The
  reply goes back to the agent that asked and joins the question's thread. A
  question takes text, not `--allow` or `--deny`; an approval request takes one
  of them. A question takes one answer.

## Flags

| Flag | Meaning |
| --- | --- |
| `--kind <kind>` | `instruction`, `note`, `cancel` or `question`; a person sends no other kind. Default `instruction` |
| `--file <PATH>` | Read the text from a file; `--file -` reads stdin. Give the text this way or as `<TEXT>`, not both |
| `--allow`, `--deny` | Decide an approval request; the text is optional |
| `--open` | Only the questions and approval requests to you that nobody has answered |
| `--after-seq <N>` | `watch`: only the messages whose seq is greater than this; default `0` |
| `--wait <DUR>` | `watch` or `feed`: block up to this long for a message or a change to the feed, at most `30s`; default `0` |
| `--version <V>` | `feed`: the `version` of the feed you already have; with `--wait` the answer waits while it is unchanged |
| `--sha256 <HASH>` | `allow`: the item's `command_sha256` |
| `--json` | Print the stored message (or the list) as JSON; without it, one line of text per message |

The text is at most 32 KiB; longer is `message_too_large`. An agent
receives what you send as a message from the person.

## Who may use it

Inside an agent's workspace, or with `WS_AGENT_WORKSPACE` set, every
subcommand is refused with `person_only` (exit 4), so an agent can't speak as
the person. The strict permission policy denies `ws message` as well. A
person may write to any workspace on this machine, or to an environment it can
reach.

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
| No such workspace on this machine, or no such message; `item` or `read` with an id that is no item | `workspace_not_found`, `no_message` | 3 |
| No text, a `--kind` a person doesn't send, or a bad flag; `watch` with no workspace, a negative `--after-seq`, or `--wait` over 30s; `feed` with `--wait` over 30s; `read` with more than 100 ids; `allow` without `--sha256`, of an item that can't be allowed, or with another command's hash | `usage` | 2 |
| Text over 32 KiB | `message_too_large` | 2 |
| `read` with a child's question | `not_in_tree` | 4 |
| `reply --allow` of an approval request whose tool input is too long to show whole: only `--deny` | `usage` | 2 |
| `allow` of an item that is closed or no longer the newest blocked action | `not_a_question` | 4 |
| A message that takes no answer, or is already answered | `not_a_question`, `already_answered` | 4 |
| The ws daemon, which owns the mail, is not running: nothing was stored (`list` read nothing). Ask the person to start it, then retry; with `details.idempotency_key` the message may have been stored: run `ws message list` | `daemon_unavailable` | 1 |

## Examples

```console
$ ws message send fix-login-d8efb24f "Stop and summarize where you are."
$ ws message send --kind question fix-login-d8efb24f --file question.md --json
$ ws message list --open
$ ws message reply m-01JFA3C7XK3M9V0T8R4Q6W2B1D --allow "Go ahead."
$ ws message feed --json
$ ws message feed --version 5f2c… --wait 25s --json
$ ws message item m-01JFA3C7XK3M9V0T8R4Q6W2B1D --json
$ ws message read m-01JFA3C7XK3M9V0T8R4Q6W2B1D
$ ws message allow m-01JFA3C7XK3M9V0T8R4Q6W2B1D --sha256 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08
```
