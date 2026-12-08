# 0096. A `ws`-owned mailbox between agents in one workspace tree, a live view and a hand-off for headless children, and a versioned event schema with structured results

- Status: Proposed
- Date: 2026-12-07
- Builds on: [0093](0093-agent-sessions.md) (the session interface, the
  `claude-headless` runner, D10's interrupted turns, D11's store seam),
  [0094](0094-embedded-state-database.md) (the mailbox is a record kind
  behind a store interface), [0091](0091-session-in-workspace-directory.md)
  (trust of the workspace directory, now also before a hand-off),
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
for three things: parent-child messages, a terminal for headless
children (which #174 shipped without), and structured output and
transcripts. How should `ws` provide them, for every runner and later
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
7. **A terminal for headless children** that does not corrupt the
   conversation.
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
- Interactive `claude --resume <uuid>` of a `-p` session works in a PTY
  and shows its history; the trust dialog appears unless the directory is
  trusted; without the child's profile flags it loads the account's
  `CLAUDE.md` and starts in `auto` (C7). A TUI and a `-p` on the same
  conversation fork it silently (C8).
- A forged closing tag in a framed message arrived escaped; an obeying
  model still asked for `curl`, which `dontAsk` denied (C10).
- Claude Code's own cross-session messaging is a socket per session,
  reachable by every session in the same `CLAUDE_CONFIG_DIR`, framed as a
  teammate's request; a `bypass` receiver ran a peer's `curl` (C11).
- The daemon-restart path of ADR 0093 D10 still passes on 2.1.339 (C9).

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
an agent's workspace.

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
the echo, resends only unechoed messages after a restart, and implements
`cancel` as hold, interrupt, then frame. The `ws` runner appends pending
messages before each step. Claude `--bg` children are pull-only
(`ws machine inbox`, `ask --wait`, a warning on every `ws machine`
command); ADR 0047's PTY typing is not used for messages. Claude Code's
own `SendMessage` is not a building block.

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
`structured_result` and `handoff`; caps per field and per line, a 64 MiB
size cap after which bodies are dropped, no rotation; readers ignore
unknown fields and render unknown kinds generically.

**D8. Structured results validated by `ws`.** `ws machine spawn
--result-schema` (or a role's `result_schema`) stores a JSON Schema; the
child's `ws machine result <VERDICT> --file … --data …` is validated with
`santhosh-tekuri/jsonschema/v6` (already a dependency) and refused with
`result_invalid` details until it matches; the parent reads `result.data`
in `wait` and `children`. Claude's `--json-schema` is not used.

**D9. A terminal for headless children: live view first, then a
hand-off.** (B) `ws attach <id>` for headless and `ws` runner agents, and
the desktop's Conversation tab, show the event stream live with a
message box and approval buttons. (A) `ws attach --takeover <id>` asks the
daemon to pause the session (wait for the turn's end, or interrupt with
`--now`), hold its mailbox and record `handoff.json`, trusts the
workspace directory, and runs `claude --resume <uuid>` in the terminal
with the child's settings file, `--setting-sources ''`, `--tools`, model,
and `--permission-mode default`; on exit the daemon releases the session
and delivers held messages. Only one owner of a conversation at a time.

## Why this option

1. Provider-neutral: the store, verbs, schema and results name no
   provider; Claude appears only in the headless adapter and the hand-off.
   Weak: the hand-off is Claude-only by nature.
2. Tree scope is checked by `ws` on every verb. Weak: identity is the
   working directory (plus the env check for headless), not a boundary
   against the user's own processes.
3. Durable and honest: the store is written first, and "delivered" is
   the model's echo (C3), which also fixes today's send route reporting a
   lost message as delivered (C5).
4. Injection: labelled and escaped down messages (C10), no child text in
   a parent's input. Weak: a model may still obey a labelled message; the
   policy is the stop.
5. `wait` reuses `input` and `approval`, so existing parent loops need
   only `ws machine reply`.
6. Bounded by explicit limits.
7. The live view works for every runner without a PTY; the hand-off is
   exclusive (C8) and keeps the child's profile (C7).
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

### Hand-off only (A), no live view

**Pros**

- Claude's full TUI.

**Cons**

- Claude-only, needs a PTY (ConPTY on Windows unverified), stops the
  agent, and the turns made in it are not in `ws`'s transcript.

### A TUI and the headless process side by side

**Cons**

- Measured: the conversation forks silently (C8).

## Consequences

- **Easier:** asking and answering inside a running tree; cancelling a
  child's turn without removing it; machine-readable results; reading,
  exporting and searching any runner's transcript; a person can watch and
  talk to a headless child, or take it over.
- **Harder:** `ws` owns a message store, delivery bookkeeping per runner,
  a schema version for transcripts, and a hand-off lock.
- **Changed behaviour:** `ws machine wait` may return before any child
  finishes (`input`), opt out with `--ignore-questions`; the legacy
  `POST /v1/runners/{id}/send` now stores a person `instruction` and
  reports delivery on the echo; transcript lines gain `v` and `seq`.
- **Migration:** none for data: v0 transcript lines stay readable; trees
  without a `mail/` directory have empty mailboxes. Children started
  before this change lack the framing paragraph in their system prompt
  (fixed at their first start) and receive framed messages without it.
  Roles gain optional `result_schema` and `claude_approver`. The
  orchestration procedure moves from `SendMessage` to `ws machine send`
  (decision 5 in the design).
- **Security:** design §9. Files 0600 in 0700 directories; tree scope on
  every verb; up messages never as input; parent approvals opt-in per
  role and never over a deny rule; `ws message` refused in agent
  workspaces. Not a boundary against same-user processes or a child under
  `auto`/`bypass` acting on its parent's request.
- **Terms:** unchanged from ADR 0093: the unmodified `claude` binary the
  user installed, on the user's own login or own token read into the
  child's env, for that one user; no `--bare`, no proxying, no stored
  credentials. The hand-off runs the same binary interactively for the same
  user; the mailbox carries no credentials.
- **Conformance:** `internal/mail` tests the store, limits and framing;
  `internal/claudehost` tests delivery against the fake `claude`;
  `e2e/claude/comms_test.go` and `takeover_test.go` run the real binary
  against the fake API (design §10); `make lint` keeps
  `exec.Command("claude")` inside `internal/claude`.
- **Unverified:** Windows and macOS for the hand-off (ConPTY, consoles);
  a real login's TUI with a token in the environment; how a real model
  treats the `<ws-message>` frame; the minimum `claude` version for
  `--replay-user-messages` (measured on 2.1.339; task T6 checks 2.1.337).

## References

[^measured]: Measured 2026-12-07 in the ws-online pod, Linux 6.18.63-talos, Claude Code 2.1.339, `ws` at `origin/feat/claude-headless-2` `bfa141ed`, against `cmd/fake-anthropic` from that branch with `ANTHROPIC_API_KEY=fake`, fresh `CLAUDE_CONFIG_DIR`s and `HOME`s under the job directory, one run per case. No real credential was read or used.
