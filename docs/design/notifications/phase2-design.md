# Notifications, phase 2: other agents on this machine

Phase 1 covers `claude --bg` agents. Phase 2 gives the same to the other two
kinds, on this machine only:

- **headless**: `claude-headless`, a `claude -p` the daemon holds. No terminal.
- **ws runner**: `ws`'s own loop for non-Claude models. No terminal, its own process.

It follows the [spec](spec.md) and extends the phase 1 [design](design.md).
Facts, tests and commands: [constraints](phase2-constraints.md) (cited as C1,
C2…). Work: [tasks](phase2-tasks.md). Remote machines (phase 3) and popup
buttons (phase 4) are out of scope.

## 1. What happens today

| | Headless | ws runner |
|---|---|---|
| Can ask the person | Yes, but nothing tells it how (C1) | No: its command guard refuses `ws machine ask` (C10) |
| Gets the answer | As a `<ws-message>` that starts a turn (C2) | Before its next request, but it can't wait for one (C11) |
| Card after the answer was read | "Not picked up yet", forever (C2) | The same (C11) |
| Answer after it ended | Stored, never read, and the card doesn't say so (C5) | The same (C12) |
| `AskUserQuestion` | Offered under policy `ask` (C8) | Has no such tool |
| Blocked actions | Never reported (C9) | Nothing blocks one but its own guard |
| Loop run that is stuck | Loops can't run headless | Can't record `BLOCKED` with its own tool, and its verdict never reaches the loop (C15) |

## 2. How each kind asks

### Headless: ask, end the turn, get a message

The agent runs the phase 1 command **without `--wait`** and ends its turn. The
answer arrives as a `<ws-message kind="answer">`, which starts the next turn,
also after a daemon restart (C4). `--wait` in the foreground works too (C3), but
it holds a shell for as long as the person is away.

The start instructions change (`headlessInstructions`):

- "No person is watching" becomes "Nobody watches this session", followed by how
  to ask. A top-level agent asks the user, a child asks its parent.
- "Choose another way" after a denial becomes phase 1's rule: don't retry or
  work around it. An unattended agent then does the rest of the task and names
  the denial in its report, because "stop" would leave it with no result.
- "Ending a turn to wait for an answer isn't finishing", so that it doesn't
  record a result while it waits.
- An agent of another machine's tree gets no asking text, as in phase 1.

Instructions are stored at the first start. Agents already running keep theirs.

### ws runner: two tools, not a looser guard

| Tool | Does |
|---|---|
| `ask {question, options?}` | Asks the person (top-level) or the parent (child), and waits |
| `send_message {text}` | Tells them something, without waiting |

`ws` chooses the addressee, so the model can't pick a wrong one. The guard stays
as it is, but its refusal names the two tools. Why not allow `ws machine ask` in
`run`: the guard looks at words, so a question that mentions `sudo`, `claude` or
`ws` would be refused, and `run` stops after 15 minutes at most.

**Waiting.** `ask` stores the question, then waits for *any* message to this
agent: the answer, an instruction or a cancel. It returns "A message arrived. It
follows as a <ws-message>.", and the loop's normal inbox read puts the message in
the conversation. So there is one delivery path, and the person can redirect an
agent that is waiting (tested with a prototype, C13).

- Waiting doesn't use up the run's time budget. Steps and tokens still count.
- If mail is already there, `ask` returns at once and asks nothing.
- The same question asked again joins the open one. This is how a model goes on
  waiting after an instruction, and how a resumed run doesn't ask twice.
- If the daemon goes away while it waits, it tries again until it is back.
- The system prompt explains `<ws-message>`, which it doesn't today: text from
  `person` is the person's words, any other sender is an agent.

**Messages twice.** A daemon restart gives the model a message it has read
already (C14). A resumed run now skips the ids in its own transcript.

### AskUserQuestion

Headless Claude is always started with `--disallowedTools=AskUserQuestion`,
whatever the role's `claude_tools` says. It is offered today only under policy
`ask`, where nobody can see the dialog. The ws runner never had it.

## 3. Who may ask

The daemon decides this already, and the phase 1 refusals hold for both kinds
(C6). Nothing changes there.

| Agent | `ask` | `send` |
|---|---|---|
| Top-level | person | person |
| Child | parent. `person` is refused (`use_parent`) | parent |
| Hidden | person, listed but quiet | the same |
| Loop run (ws runner only) | none: ends with `BLOCKED` | person |
| Tree of another machine | nothing offered: phase 3 | none |

A child's question still reaches the person after 10 minutes, unless the child
has ended: then nobody is stuck, and it isn't listed.

## 4. The feed and the cards

Two new fields on every item:

| Field | Values |
|---|---|
| `runner` | `claude`, `claude-headless`, `ws` |
| `agent_ended` | `true` when the agent has exited and can't be started again. Always `false` for `claude`, which `ws` can resume |

An agent stopped by a daemon shutdown has no exit reason and will resume, so it
hasn't ended. The end can show up to 25 seconds late: an exit writes no mail, so
the app sees it at its next poll.

**Delivery.** For these two kinds, `delivered` means the text is in the model's
input, so the feed says `read`. For `claude` it stays `notified`. The stored
receipts don't change.

| Situation | Card |
|---|---|
| Question, agent ended | "This agent has ended. It won't see an answer." No options or field. `Dismiss` |
| Answered, then ended before reading it | "You answered …", then "This agent has ended. It won't see your answer." |
| Answered, not read yet | "Not picked up yet", as today |
| Any button that says `Open session` | `Open agent`: it opens the conversation, as there is no terminal |
| Banner above the conversation | The same text. A question of an ended agent leaves it |
| "A permission prompt or question shows only in the terminal", `Attach` | Not shown for these kinds |

**Dismiss** uses `ws message read`, as it does for blocked actions, so only the
person can do it: an agent gets `person_only`. A question marked read closes, as
`read`, once its agent has ended. While the agent lives, reading leaves it open
and answerable, as today (C16).

## 5. Blocked actions, trust and typing

- **Headless.** The phase 1 `PermissionDenied` hook goes into its settings. In
  `-p` Claude Code runs that hook only for denials by the auto mode classifier
  (C9). Under `strict`, the default and the only policy a top-level agent can
  have, a denial reaches the agent and makes no item. So items come from children
  whose role sets `claude_policy = "auto"`.
- **Allow** is never offered: it works by typing into a terminal.
  `allow_refused` is `no_terminal`, and the card says "This agent has no
  terminal, so the action can't be allowed from here. Send the agent a message to
  tell it what to do." `ws message allow` refuses it with the same reason.
- **ws runner.** It has no permission modes and no hooks. A command its guard
  refuses is a tool error the model sees, not an item.
- **Untrusted folders.** Neither kind shows a trust dialog. No change.
- **Typist.** It refuses both kinds already. No change.

## 6. Loop runs on the ws runner

A `BLOCKED` run should end up in the Inbox, as it does for Claude loops. Three
things are missing (C15):

1. The run mark is written after the agent starts, so an early question isn't
   recognised as a loop run's. It is written before.
2. `record_result` accepts `BLOCKED` in a loop run, and the report is the question.
3. The result goes to the shared result store, where the loop looks for it, and
   `BLOCKED` is reported to the person.

This also fixes a bug outside notifications: a ws runner loop run that passes
shows no verdict in `ws loop history`, and asks for attention.

## 7. Restarts and a daemon that is down

| Case | Headless | ws runner |
|---|---|---|
| Daemon restarts while a question is open | Resumes; the answer starts a turn (C4) | Resumes, and `ask` joins the same question (C13) |
| `ws daemon stop --keep-runners` | Ends with the daemon, resumes with the next | Keeps waiting (C13) |
| Daemon down when it asks | Can't happen: the daemon holds it | Tries for 10 minutes, then the tool returns an error |
| Daemon down when the person answers | The answer starts the daemon (C4) | The same |

The ws runner doesn't start a daemon itself. It would hand its own environment to it.

## 8. What differs from the spec

| Spec | Here | Why |
|---|---|---|
| "waits for the answer, or reads it before its next step" | Both, and any other message ends the wait too | Otherwise the person can't redirect a waiting agent |
| An ended agent's item "says so" | Also a `Dismiss` button, and an ended child's question isn't listed | A question that can't be answered would stay forever |
| Decision 8: open until answered, withdrawn or removed | Also closes when dismissed after its agent ended | Decided by the user, section 9 |
| Blocked actions can be allowed | Not for headless | No terminal to type into |

## 9. Decisions

**Decided by the user** (2026-12-29): a question whose agent has ended stays
open, says that the agent has ended and won't see an answer, and gets a
`Dismiss` only the person can use.

**Open**, designed as recommended. Each can change without touching the rest:

| # | Question | Recommendation |
|---|---|---|
| 1 | May a waiting ws runner wait without limit? | Yes. The question stays open until answered, like phase 1's. The cost is an idle process; `ws runner stop` ends it |
| 2 | Report blocked actions of headless `auto` children, though the person can't allow them? | Yes. They explain why a child is stuck |
| 3 | Policy `ask` with the person as approver makes no Inbox item; the request is denied after 10 minutes (C7) | Leave it for later. It needs its own Allow and Deny, and only a role's child can have that policy |

The decision to give the ws runner tools and to never offer Allow without a
terminal goes in ADR 0105, written by T3.
