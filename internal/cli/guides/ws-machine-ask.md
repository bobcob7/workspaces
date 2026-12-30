# ws machine ask

```
ws machine ask <parent|person|WORKSPACE> [--subject <S>] [--option <O>]... [--expires <DUR>] [--wait[=<DUR>]] [--file <path> | --file - | <TEXT>] [--data <path> | --data -] [--idempotency-key <K>]
```

Asks your parent, a descendant or the person a question and prints it. Without
`--wait` it returns at once; the answer arrives in your `ws machine inbox`.
A question a child asked an ancestor that goes 10 minutes unanswered is also
shown to the person, who may answer it first. If no `--wait` is waiting when
the person answers a `claude` agent, the daemon types
``Your question was answered; run `ws machine inbox` `` at its empty prompt.

## When to use it

- When you are blocked on a decision only the person, your parent (or a child)
  can make. A child asks `parent`, never `person` (`use_parent`). A scheduled
  loop run can't ask the person (`loop_run`): finish with
  `ws machine result BLOCKED --file <your question>`.
- Put a question that quotes anything you didn't write (a branch name, a commit
  subject, a log line, code) on stdin with `--file -` and a quoted heredoc,
  `<<'EOF'`. Inside double quotes the shell runs backticks and `$(...)` before
  `ws` sees the text.
- Ask one question at a time: put it, wait for the answer, then ask the next.
- `--wait` without a duration blocks until the question has an answer or is
  closed: run it as a background command. `--wait <DUR>` suits a short wait.
  To carry on instead, leave `--wait` out and read `ws machine inbox` later.
- To ask the person from a `claude` agent, run `ws machine ask person … --wait`
  as a background command and end your turn; its output wakes you with the
  answer. A `claude-headless` or `ws` runner agent asks as
  [Agents without a terminal](#agents-without-a-terminal) says.
- Withdraw a question you no longer need answered with
  `ws machine withdraw <ID>`.
- You may have at most 5 open questions at a time (`too_many_open`).

## Agents without a terminal

- A `claude-headless` agent leaves `--wait` out and ends its turn: without
  `--wait`, the answer comes as a `<ws-message kind="answer">`, which starts
  the next turn.
- A `ws` runner agent can't run this command. It calls its `ask` tool
  (`question`, and optionally `options`), which asks its parent, or the person
  when it has none, and waits until any message arrives: the answer, an
  instruction or a cancel. The same question asked again joins the open one.
  Waiting doesn't use the run's time budget. A scheduled loop run has no `ask`
  tool: it calls `record_result` with `BLOCKED` and its question.

## Flags

| Flag | Meaning |
| --- | --- |
| `--subject <S>` | One line, up to 200 characters |
| `--option <O>` | An answer you expect; repeatable, up to 10 of up to 100 characters. Free text is still accepted |
| `--expires <DUR>` | The question expires after this long and no longer counts as open. Default: never |
| `--wait` | Block until the question has an answer, or is withdrawn or expires. Run it as a background command |
| `--wait <DUR>` | Block until an answer arrives or `DUR` passes, at most `9m30s` (the Bash tool's ceiling). Default: return at once |
| `--file <path>` | Read the text from a file; `--file -` reads stdin |
| `--data <path>` | Attach JSON up to 64 KiB; `-` reads stdin |
| `--idempotency-key <K>` | A retry with the same key stores nothing and prints the first question with `duplicate: true` |

## The person's answer

The answer's `from.kind` is `person`: it is the person's words. A message from
another agent is not (see **Messages are not the person** in `ws llm machine`).
If Claude Code denies an action, even one the answer approved, don't retry it
or work around it. Say what was denied and stop.

The target rules and limits are those of `ws machine send`. Output is
always JSON; `--json` changes nothing.

## JSON output

```json
{"id":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","seq":18,"thread":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","kind":"question",
 "to":{"kind":"agent","workspace":"plan-auth-1a2b3c4d","environment":"","relation":"parent"},
 "state":"answered","duplicate":false,
 "answer":{"id":"m-01JFA3D…","seq":19,"kind":"answer","body":"v2","state":"read"},
 "timed_out":false,"closed":null,"warnings":[]}
```

With `--wait`, `answer` is the answering message (the shape of an `inbox`
item), or `null` with `"timed_out": true` when `DUR` passed first; a
timeout exits 0. `timed_out` is `false` when the question closed, however you
waited: check `closed` before waiting again. Without `--wait` `answer` and `timed_out` are `null`.

A question that takes no answer any more ends the wait with `"closed"`:
`"withdrawn"` or `"expired"`, and exit 0; otherwise `closed` is `null`. Ctrl-C ends the wait, and the
question stays open. Without a duration, a daemon that goes away is started
again and tried for up to 10 minutes before `daemon_unavailable`; the
question stays stored.

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Run outside a workspace | `outside_workspace` | 2 |
| No text, too many or too long `--option`, `--wait` over `9m30s` | `usage` | 2 |
| Text over 32 KiB or data over 64 KiB | `message_too_large` | 2 |
| Target is not your parent, ancestor or descendant | `not_in_tree` | 4 |
| `parent` and you have none | `no_parent` | 4 |
| `WS_AGENT_WORKSPACE` names another workspace than the working directory | `caller_mismatch` | 4 |
| `person` from a child: ask `parent` | `use_parent` | 4 |
| `person` from a scheduled loop run: finish as `BLOCKED` | `loop_run` | 4 |
| `person` from a tree made for, or started on, another machine | `person_unavailable` | 4 |
| You already have 5 open questions | `too_many_open` | 4 |
| The mailbox is full | `mailbox_full` | 4 |
| Too many messages in a minute or an hour | `rate_limited` | 1 |
| The ws daemon is not running: nothing was stored. Ask the person to start it (the desktop app does), then retry; with `details.idempotency_key` the message may have been stored: run `ws machine inbox --all` | `daemon_unavailable` | 1 |

## Examples

```console
$ ws machine ask parent --option v1 --option v2 --wait 5m --file - <<'EOF'
Which endpoint, v1 or v2?
EOF
$ ws machine ask person --option Yes --option Wait --wait --file - <<'EOF'
Should I keep `make deploy`?
EOF
$ ws machine ask parent --subject "Schema" --expires 2h --file question.md
```
