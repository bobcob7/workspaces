# 0096. A `ws`-owned mailbox between agents in one workspace tree, a live view for headless children, and a versioned event schema with structured results

- Status: Proposed (the owner's answers to the five design decisions, all accepted, and the mailbox-storage decision of 2026-12-08, "the daemon is the single writer", are recorded below; the ADR stays proposed until its PRs merge); the person as a target and the poll limits amended by [0102](0102-person-mailbox-and-inbox.md) (2026-12-25)
- Date: 2026-12-07 (owner's answers applied 2026-12-08; D1 and D2 reworked the same day after two review comments on PR #176)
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

A sixth answer came from two review comments on PR #176 ("why jsonl?
wouldn't a database be more effective?" and "instead of flock, the daemon
could run an IPC server that other ws commands reach out to"):

| # | Question | Answer |
|---|---|---|
| 6 | How the mailbox is stored and locked | **The daemon is the single writer, a database later.** No `flock`; the daemon owns the log and serves a mail service on its socket; the CLI verbs are thin clients; the JSONL file stays as the daemon-owned backing behind `mail.Store`; the embedded database is issue #179 and stays local to the store implementation |

## Decision

We will add an agent-communication layer owned by `ws`, in three parts
that share one event log. Details, Go signatures and JSON are in the
[design](../design/agent-comms/design.md).

**D1. A mailbox per workspace tree, owned by the `ws` daemon: one writer, no
lock file.** Messages live in `state/<root>/mail/log.jsonl` (append-only
lines of messages and receipts, 0600, 0700 directory), **owned by the
daemon**: only the daemon process opens the file, and it does so behind a
`mail.Store` interface (ADR 0093 D11; ADR 0094 or issue #179 later swaps the
implementation for an embedded database without changing a caller).
There is **no `flock` and no direct file access anywhere in the mailbox**:
`ws machine send|ask|reply|inbox|cancel` and `ws message` are thin
clients of a **daemon mail service** (`Mail.Send`, `Mail.Ask`,
`Mail.Reply`, `Mail.Inbox`, `Mail.Wait`, `Mail.Receipt`, `Mail.Cancel`,
`Mail.Watch`, routes `POST /v1/mail/{op}` on the existing daemon socket,
design §4.9); the daemon serialises appends with an in-process mutex per
root and fsyncs before it answers. Kinds: `instruction`, `question`,
`answer`, `note`, `approval_request`, `decision`, `cancel`, `result`; ids
`m-<26 base32>`, threads by first message, `reply_to`, per-log `seq`
order, idempotency keys, and the limits of design §4.7 (32 KiB body, 30
messages a minute, 5 open questions per sender, 64 MiB per tree), all
enforced in the daemon. **When the daemon is down, `send`, `ask`,
`reply` and `cancel` fail with `daemon_unavailable` and a one-line hint;
nothing is written to a file instead. `inbox` and every other read fail
the same way**: there is no read-only direct-read fallback (see
"Alternatives"). Remote environments: the mailbox lives on the
environment that owns the workspace tree and `ws machine` verbs run
there; the existing `mail.append` (down) and `scope.mail` (up) ops stay
as the only cross-environment path and become calls into the daemon
service on each side (design §4.4).

**D2. Tree scope, sender set by `ws` from a verified identity.** A
workspace may message its ancestors and descendants; the person may
message any. The daemon, not the client, decides `from`: a request has no
`from` field and a request carrying one is refused. The daemon knows the
caller by the kernel's peer credentials of the socket connection (uid,
pid), maps the pid to the workspace of the daemon-started session whose
process group contains it or whose process it descends from by its
parent chain (a headless `claude`, a `ws` runner; the shell of `claude`'s
Bash tool runs in a session of its own and is bound by its parent chain), and refuses a claimed workspace (from the working directory, as
`ws machine` does today, and `WS_AGENT_WORKSPACE`) that disagrees
(`caller_mismatch`). A caller the daemon cannot bind to a session (a
`--bg` child, the person's shell, a process that detached from the
session's tree, for example by a double fork that reparents it to init) may
claim only a workspace that has no daemon-held session. Person messages
come only from `ws message` or the desktop from an unbound process that
claims no agent workspace. **Honest limit:** this is a guardrail against
mistakes and against a child under the strict permission policy, not a
boundary against arbitrary code of the same OS user (design §9).

**D3. Framing, and up messages never as input.** Messages to a child are
one user turn `<ws-message id kind from relation thread reply-to>…</ws-message>`
whose attributes `ws` writes and whose body has `<ws-`/`</ws-` escaped;
the child's appended system prompt explains the frame. A child's message
to a parent is never written into the parent's input: a waiting parent's
`ws machine wait` returns, a headless parent gets a `ws`-authored
`<ws-notice>` naming the message, and every parent reads the text with
`ws machine inbox`, as tool output.

**D4. Delivery by runner, in the daemon.** `claude-headless`: the daemon
holds the child's pipes **and** owns the mailbox, so delivery is a call
inside one process, with no files and no polling between processes: a
stored message wakes the recipient's session loop, which writes the framed
line with a `uuid` and `--replay-user-messages`, records `delivered` on
the echo (not at write time), persists an in-flight marker for a turn a
streamed message started, resends only unechoed messages after a restart,
exactly once, and implements `cancel` as hold, interrupt, then frame (the
guarantees of PR-B's tasks B7 and B8 stay, their tests too). The `ws`
runner (a process the daemon starts) reads its pending messages through
the daemon service before each step. Claude `--bg` children are pull-only
(`ws machine inbox`, `ask --wait`, a warning on every `ws machine`
command); ADR 0047's PTY typing is not used for messages. Claude Code's
own `SendMessage` is not a building block, and `--bg` children start with
it disallowed (done in PR-B's last task).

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
2. Tree scope is checked by the daemon on every request, from an identity
   bound to the session the daemon started (peer pid, process group)
   where one exists. Weak: a `--bg` child, the person and a process that
   escaped its group are identified by claim only, and none of this is a
   boundary against the user's own code.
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

### Direct file access under `flock` (the first draft; rejected)

Every `ws` process opens `log.jsonl` itself and takes an exclusive
`flock` to append.

**Pros**

- Works with no daemon; no new protocol; already built (PR-B tasks B1 to
  B3).

**Cons, and the owner's reason (review of PR #176)**

- **Many writers, one file:** CLI verbs, the daemon, the `ws` runner and
  the environment agent all append, so correctness rests on a lock
  protocol that every one of them must follow, on every platform
  (Windows locking differs), and a crashed writer can leave a torn last
  line that every reader must tolerate.
- **Polling:** the daemon, runner and `ask --wait` find new mail by reading
  the file on a timer (1 s polls, a delivery tick) instead of being told.
- **Wrong seam for a database:** the day the store becomes a database
  (issue #179), every process that opened the file has to change; with
  one owner only the store implementation does.
- **No place to enforce scope:** a client that appends to the file sets
  `from` itself, so tree scope and limits are the client's honesty.

### Embedded database now (deferred to issue #179)

**Pros**

- Transactions, indexes, no torn lines; ADR 0094 already plans the
  tables.

**Cons**

- ADR 0094 is still proposed and brings its own migration, backup and
  corruption story; the mailbox does not need it to be correct once one
  process owns it. The daemon-owned `mail.Store` is the seam: swapping
  the JSONL file for a database is local to the store implementation.
  Tracked in issue #179.

### A read-only direct-read fallback when the daemon is down

**Pros**

- `inbox` would still work offline.

**Cons**

- A reader can see a torn last line (a write in progress or cut by a
  crash), reads receipts out of order with the daemon's in-memory
  folding, cannot count rate limits or mark `read`, and would be a second
  code path that must track the file format that #179 is about to
  replace. Conservative choice: no fallback; revisit only with evidence
  that offline reads matter.

### A mailbox file per workspace instead of per tree

**Pros**

- No shared lock between siblings.

**Cons**

- Threads, "sent" views and the open-question check read many files; a
  tree is one person's and rate-limited, so one writer (the daemon) is enough.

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
  and a schema version for transcripts. **The mailbox needs the daemon:**
  with it down, sending, asking, replying, cancelling and reading fail
  with `daemon_unavailable`; a child holding mail while the daemon is
  down cannot receive it anyway, since the daemon holds its pipes.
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
- **Security:** design §9 and the reviewer checklist in
  [tasks.md](../design/agent-comms/tasks.md). Files 0600 in 0700
  directories and opened by the daemon only; the socket is 0600 with a peer
  uid check; tree scope and `from` are decided by the daemon from the
  peer's pid-bound workspace; up messages never as input; parent approvals
  opt-in per role and never over a deny rule; `ws message` refused in
  agent workspaces. **Honest limit:** a guardrail against mistakes and
  against a child under the strict policy, not a boundary against
  arbitrary code of the same OS user: any process in the child's own tree,
  including its Bash tool shell, acts as that child; a process that
  detaches (double fork, reparented to init) is unbound and can claim an
  identity that has no daemon-held session; it can also read files the
  policy does not deny, nor against a child under `auto` or
  `bypass` acting on its parent's request. Not isolated at all on
  Windows, where the socket has no peer pid.
- **Rework of PR-B and PR-C:** tasks A1-A8, B1-B15 and C1-C4 are built and
  merged on `feat/agent-comms-1/2/3` with the file-and-flock design. The
  rework tasks R1 to R14 in tasks.md replace the store's locking, the CLI
  verbs' direct store access, the runner and environment direct reads and
  the delivery route and its nudge; they keep the B7/B8 delivery
  guarantees, the framing, the limits, the verbs' JSON and the desktop.
- **Terms:** unchanged from ADR 0093: the unmodified `claude` binary the
  user installed, on the user's own login or own token read into the
  child's env, for that one user; no `--bare`, no proxying, no stored
  credentials. The mailbox carries no credentials.
- **Conformance:** `internal/mail` tests the store, limits and framing;
  `internal/daemon` tests the mail service, identity and scope; a lint rule
  keeps `mail.NewFileStore` inside the daemon's wiring;
  `internal/claudehost` tests delivery against the fake `claude`;
  `e2e/claude/comms_test.go` runs the real binary
  against the fake API (design §10); `make lint` keeps
  `exec.Command("claude")` inside `internal/claude`.
- **Unverified:** peer pid and process-group binding on macOS and its
  absence on Windows, and how it behaves when the daemon runs inside a
  container or pid namespace different from the caller's (design §4.10);
  how a real model
  treats the `<ws-message>` frame; the minimum `claude` version for
  `--replay-user-messages` (measured on 2.1.339; task B7 checks 2.1.337).

## References

[^measured]: Measured 2026-12-07 in the ws-online pod, Linux 6.18.63-talos, Claude Code 2.1.339, `ws` at `origin/feat/claude-headless-2` `bfa141ed`, against `cmd/fake-anthropic` from that branch with `ANTHROPIC_API_KEY=fake`, fresh `CLAUDE_CONFIG_DIR`s and `HOME`s under the job directory, one run per case. No real credential was read or used.
