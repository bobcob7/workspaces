# 0096. A `ws`-owned mailbox between agents in one workspace tree, a live view for headless children, and a versioned event schema with structured results

- Status: Proposed (the owner's answers to the five design decisions, all accepted, are recorded below; the ADR stays proposed until its PRs merge)
- Date: 2026-12-07 (owner's answers applied 2026-12-08)
- Builds on: [0093](0093-agent-sessions.md) (the session interface, the
  `claude-headless` runner, D10's interrupted turns, D11's store seam),
  [0094](0094-embedded-state-database.md) (the mailbox is a record kind
  behind a store interface), [0091](0091-session-in-workspace-directory.md)
  (trust of the workspace directory),
  [0050](0050-machine-wait-results-and-roles.md) (`ws machine wait`, results and roles)
- Amends: [0047](0047-ws-continue-after-usage-limit.md) (its PTY typing is
  not used for messages), [0085](0085-per-workspace-claude-config.md)
  only in that decision 5 below may add `--disallowedTools` to `--bg`
  children
- Numbering: 0093 and 0094 are on the open PR branches
  (`design/claude-headless`, `feat/claude-headless-1`,
  `feat/claude-headless-2`), **0095** is earmarked for the
  workspace-environment-variables ADR (ADR 0093, "Numbering"). `main` ends
  at 0092 and no other remote branch has a 0095 or later (checked on
  2026-12-07 across every branch of `origin`, 25 at the start and 27,
  including this one, at the final check). This ADR takes **0096**.

## Context

### Problem

A parent agent can spawn a child, wait for its verdict and read its
report. It cannot tell a running child anything, and a child cannot ask
its parent anything: a child that needs a decision either guesses or
fails. The `claude-headless` runner (ADR 0093) made both directions
possible, since `ws` now holds the child's stdin, but there is no verb,
no record and no rule for it. The owner's follow-up list on PR #174 asks
for three things: parent-child messages, a way to follow headless
children (which #174 shipped without a terminal for), and structured
output and transcripts. How should `ws` provide them, for every runner and later
providers, without trusting message text more than it deserves?

### What a solution needs

1. **Provider-neutral:** the mailbox, verbs and records name no provider;
   only delivery adapters do (ADR 0093 criterion 5).
2. **Scoped to the workspace tree:** ancestors and descendants only, plus
   the person.
3. **Durable, with honest delivery:** stored before it is reported sent;
   "delivered" means the model took it.
4. **Injection-aware:** a message is labelled by `ws`; a child's words
   never reach a parent as the person's; the permission policy remains
   what stops an action.
5. **Fits `ws machine wait`:** a question wakes a waiting parent with an
   outcome it can act on (`input`, `approval`).
6. **Bounded:** size, rate and count limits.
7. **A way to watch and talk to a headless child** that does not corrupt
   its conversation and needs no PTY.
8. **Unchanged terms posture:** the unmodified `claude` on the user's own
   login or token, no `--bare`.

### Relevant facts

All measured against the real `claude` 2.1.339 and `cmd/fake-anthropic`,
commands and outputs in
[constraints.md](../design/agent-comms/constraints.md)[^measured].

- A user line written to stream-json stdin during a turn is absorbed at
  the next tool boundary as a system-reminder beside the tool result,
  with no `result` of its own (C1); one written while the final answer
  streams becomes the next turn, which starts by itself (C2).
- `--replay-user-messages` echoes each line, with the caller's `uuid`,
  when the model takes it (C3). A line written but not yet taken is lost
  when `claude` is stopped, and `--resume` does not replay it (C5).
- The stream-json `interrupt` ends the turn but does not drop lines
  already written (C4).
- `--json-schema` validates through a `StructuredOutput` tool, but applies
  to every turn of the process and reports a missing payload as success
  with `structured_output: null` (C6).
- Interactive `claude --resume <uuid>` of a `-p` session works in a PTY,
  but the trust dialog appears unless the directory is trusted and,
  without the child's profile flags, it loads the account's `CLAUDE.md`
  and starts in `auto` (C7); a TUI and a `-p` on the same conversation
  fork it silently (C8). These measurements are why the hand-off was
  rejected (decision 9).
- A forged closing tag in a framed message arrived escaped; an obeying
  model still asked for `curl`, which `dontAsk` denied (C10).
- Claude Code's own cross-session messaging is a socket per session,
  reachable by every session in the same `CLAUDE_CONFIG_DIR`, framed as a
  teammate's request; a `bypass` receiver ran a peer's `curl` (C11).
- The daemon-restart path of ADR 0093 D10 still passes on 2.1.339 (C9).

## Owner's answers (2026-12-08)

The design's five decisions are answered. All are **accepted as
recommended**, except decision 4, where the owner chose the smaller
option:

| # | Question | Answer |
|---|---|---|
| 1 | A child's message to a headless parent | Accepted: a `ws`-authored notice only; the child's words are read through `ws machine inbox` as tool output and never placed in the parent's user role |
| 2 | `--bg` children | Accepted: pull only (`inbox`, `ask --wait`, a warning line on every `ws machine` call); no ADR 0047 PTY typing for new messages |
| 3 | A parent as approver for `ask`-policy approvals | Accepted: opt-in per role (`claude_approver = "parent"`), never over a deny rule |
| 4 | Attach for headless children | Accepted as **live view only**: no `ws attach --takeover`, no `ws`-hosted PTY running `claude --resume`, no ConPTY work. Kept: the desktop live view (event stream plus a message box that sends mailbox messages) for any provider; `ws attach` on a headless child prints a message pointing at the live view, `ws machine logs --follow` and `ws machine send` |
| 5 | Claude Code's own `SendMessage` | Accepted: disable it for `--bg` children (`--disallowedTools SendMessage,ListAgents`) once `ws machine send` ships in this build, and move the orchestration procedure text in the guides to `ws machine send`; headless children already have it off. This is the last step, after the mailbox works |

## Decision

We will add an agent-communication layer owned by `ws`, in three parts
that share one event log. Details, Go signatures and JSON are in the
[design](../design/agent-comms/design.md).

**D1. A mailbox per workspace tree.** Messages live in
`state/<root>/mail/log.jsonl` (append-only lines of messages and receipts,
0600, under an flock), behind a `mail.Store` interface with a file
implementation (ADR 0093 D11; a table pair under ADR 0094). Kinds:
`instruction`, `question`, `answer`, `note`, `approval_request`,
`decision`, `cancel`, `result`; ids `m-<26 base32>`, threads by first
message, `reply_to`, per-log `seq` order, idempotency keys, and the
limits of design §4.7 (32 KiB body, 30 messages a minute, 5 open
questions per sender, 64 MiB per tree). Remote environments append on the
target's machine (`mail.append` down, `scope.mail` up).

**D2. Tree scope, sender set by `ws`.** A workspace may message its
ancestors and descendants; the person may message any. `ws` fills `from`
from the caller's workspace; a headless child also carries
`WS_AGENT_WORKSPACE`, checked against the working directory. Person
messages come only from `ws message` or the desktop, which refuse inside
an agent's workspace. That refusal is guidance that relies on the strict
deny list, not authentication (design §4.5, open question).

**D3. Framing, and up messages never as input.** Messages to a child are
one user turn `<ws-message id kind from relation thread reply-to>…</ws-message>`
whose attributes `ws` writes and whose body has `<ws-`/`</ws-` escaped;
the child's appended system prompt explains the frame. A child's message
to a parent is never written into the parent's input: a waiting parent's
`ws machine wait` returns, a headless parent gets a `ws`-authored
`<ws-notice>` naming the message, and every parent reads the text with
`ws machine inbox`, as tool output.

**D4. Delivery by runner.** `claude-headless`: the daemon writes framed
lines with a `uuid` and `--replay-user-messages`, records `delivered` on
the echo (not at write time), persists an in-flight marker for a turn a
streamed message started, resends only unechoed messages after a restart,
exactly once, and implements `cancel` as hold, interrupt, then frame. The
`ws` runner appends pending messages before each step. Claude `--bg`
children are pull-only (`ws machine inbox`, `ask --wait`, a warning on
every `ws machine` command); ADR 0047's PTY typing is not used for
messages. Claude Code's own `SendMessage` is not a building block, and
`--bg` children start with it disallowed once `ws machine send` ships
(decision 5 of the design: the last step).

**D5. `ws machine wait` wakes on questions.** An open `question` or
`approval_request` to the caller from a target or its descendants
returns the wait at once with outcome `input` or `approval`, a `blocked`
reason, and `messages[]`; item error `child_input`. A verdict still wins.

**D6. Verbs.** Agents: `ws machine send`, `ask` (with `--wait`),
`reply` (with `--allow`/`--deny` for approval requests), `inbox`, and
`search`. People: `ws message send|list|reply`. `ws machine logs` gains
`--format text|markdown`, `--kinds`, `--since`, `--follow`.

**D7. Event schema v1.** Transcript lines gain `v` and `seq`; new kinds
`message_in`, `message_out`, `notice`, `usage` (per request),
`structured_result`; caps per field and per line, a 64 MiB
size cap after which bodies are dropped, no rotation; readers ignore
unknown fields and render unknown kinds generically.

**D8. Structured results validated by `ws`.** `ws machine spawn
--result-schema` (or a role's `result_schema`) stores a JSON Schema; the
child's `ws machine result <VERDICT> --file … --data …` is validated with
`santhosh-tekuri/jsonschema/v6` (already a dependency) and refused with
`result_invalid` details until it matches; the parent reads `result.data`
in `wait` and `children`. Claude's `--json-schema` is not used.

**D9. A live view for headless children, no hand-off.** The desktop's
Conversation tab shows the event stream live with a message box that
sends mailbox messages (and approval buttons), for every provider.
`ws attach <id>` on a headless or `ws` runner agent prints a message
naming the live view, `ws machine logs --follow` and `ws machine send`
and exits 2; on a `--bg` agent it keeps running `claude attach`. There is
no `ws attach --takeover`, no `ws`-hosted PTY running `claude --resume`
and no ConPTY work; the takeover design is a rejected alternative (below).

## Why this option

1. Provider-neutral: the store, verbs, schema and results name no
   provider; Claude appears only in the headless adapter.
2. Tree scope is checked by `ws` on every verb. Weak: identity is the
   working directory (plus the env check for headless), not a boundary
   against the user's own processes.
3. Durable and honest: the store is written first, and "delivered" is
   the model's echo (C3). This also fixes a bug in PR #174's send route,
   which reports `delivered: true` at write time although a message the
   model has not taken is lost on SIGTERM and not replayed by `--resume`
   (C5); PR-B carries the fix, with tests that fail first.
4. Injection: labelled and escaped down messages (C10), no child text in
   a parent's input. Weak: a model may still obey a labelled message; the
   policy is the stop.
5. `wait` reuses `input` and `approval`, so existing parent loops need
   only `ws machine reply`.
6. Bounded by explicit limits.
7. The live view works for every runner without a PTY and never touches
   the conversation's owner, so it cannot fork it (C8).
8. Terms unchanged (Consequences).

## Alternatives

### Build on Claude Code's cross-session `SendMessage`

**Pros**

- Exists; a frame and a "peer cannot grant escalation" preamble already
  there (C11).

**Cons**

- Claude-only; reachable across the whole config dir, not the tree;
  process-to-process with no durable queue, history or `ws`-visible
  acknowledgment; delivery held or refused by permission mode;
  undocumented socket, env and frame.

### Type messages into `claude attach` (ADR 0047) for `--bg` children

**Pros**

- Push delivery to the default runner today.

**Cons**

- Waits for a prompt glyph, no acknowledgment, can answer a permission
  prompt by accident, unverified on Windows; loses messages silently.

### Deliver a child's text into a headless parent's input

**Pros**

- The parent reacts without a tool call.

**Cons**

- A child's words in the user role, the channel of the person's
  instructions; a compromised child can steer its parent and siblings.

### Use `claude -p --json-schema` for structured results

**Pros**

- Validation inside Claude Code, with a retry loop.

**Cons**

- Fixed per process and enforced at the end of every turn; a missing
  payload reports success with `null` (C6); Claude-only.

### A mailbox file per workspace instead of per tree

**Pros**

- No shared lock between siblings.

**Cons**

- Threads, "sent" views and the open-question check read many files; a
  tree is one person's and rate-limited, so one lock is enough.

### Take over a headless child in a `ws`-hosted PTY (deferred; rejected by the owner)

The design's earlier decision 9 added `ws attach --takeover`: stop the
headless process at a turn boundary, hold its mailbox, trust the
directory and run `claude --resume <uuid>` with the child's settings in
the person's terminal (a PTY, ConPTY on Windows), then resume the
headless process on exit.

**Pros**

- Claude's full TUI with the child's history (C7).

**Cons, and the owner's reason**

- **Portability:** Claude-only, needs a PTY on every platform, ConPTY on
  Windows unverified.
- **No silent conversation fork:** a TUI and a `-p` on one conversation
  fork it silently (C8); the hand-off needs a lock, a dead-holder release
  and held messages to stay safe.
- **No trust-dialog edge cases:** the dialog appears unless `ws` trusts the
  directory first (C7.2), and without the child's profile flags the TUI
  loads the account's `CLAUDE.md` and starts in `auto` (C7.4); the
  person's turns in it are not in `ws`'s transcript.

It can be revisited as its own ADR; nothing in this one blocks it.

### A TUI and the headless process side by side

**Cons**

- Measured: the conversation forks silently (C8).

## Consequences

- **Easier:** asking and answering inside a running tree; cancelling a
  child's turn without removing it; machine-readable results; reading,
  exporting and searching any runner's transcript; a person can watch and
  talk to a headless child without a terminal.
- **Harder:** `ws` owns a message store, delivery bookkeeping per runner,
  and a schema version for transcripts.
- **Changed behaviour:** `ws machine wait` may return before any child
  finishes (`input`), opt out with `--ignore-questions`; the legacy
  `POST /v1/runners/{id}/send` now stores a person `instruction` and
  reports `delivered` only on the model's echo (it said `true` at write
  time before, so a client may now see `false` with `state: "written"`
  for a moment); `ws attach` on a headless child prints a pointer instead
  of attaching; transcript lines gain `v` and `seq`.
- **Migration:** none for data: v0 transcript lines stay readable; trees
  without a `mail/` directory have empty mailboxes. Children started
  before this change lack the framing paragraph in their system prompt
  (fixed at their first start) and receive framed messages without it.
  Roles gain optional `result_schema` and `claude_approver`. The
  orchestration procedure moves from `SendMessage` to `ws machine send`,
  and `--bg` children start with `--disallowedTools
  SendMessage,ListAgents` (decision 5; the last step of PR-B).
- **Security:** design §9. Files 0600 in 0700 directories; tree scope on
  every verb; up messages never as input; parent approvals opt-in per
  role and never over a deny rule; `ws message` refused in agent
  workspaces. Not a boundary against same-user processes or a child under
  `auto`/`bypass` acting on its parent's request.
- **Terms:** unchanged from ADR 0093: the unmodified `claude` binary the
  user installed, on the user's own login or own token read into the
  child's env, for that one user; no `--bare`, no proxying, no stored
  credentials. The mailbox carries no credentials.
- **Conformance:** `internal/mail` tests the store, limits and framing;
  `internal/claudehost` tests delivery against the fake `claude`;
  `e2e/claude/comms_test.go` runs the real binary
  against the fake API (design §10); `make lint` keeps
  `exec.Command("claude")` inside `internal/claude`.
- **Unverified:** how a real model
  treats the `<ws-message>` frame; the minimum `claude` version for
  `--replay-user-messages` (measured on 2.1.339; task B7 checks 2.1.337).

## References

[^measured]: Measured 2026-12-07 in the ws-online pod, Linux 6.18.63-talos, Claude Code 2.1.339, `ws` at `origin/feat/claude-headless-2` `bfa141ed`, against `cmd/fake-anthropic` from that branch with `ANTHROPIC_API_KEY=fake`, fresh `CLAUDE_CONFIG_DIR`s and `HOME`s under the job directory, one run per case. No real credential was read or used.
