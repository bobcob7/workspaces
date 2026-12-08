# agent-comms: tasks

Design: [design.md](design.md). ADR: [0096](../../adrs/0096-agent-comms.md).
**Every task: read [constraints.md](constraints.md) first** (C1 to C11),
and the design sections it names. Base: `feat/claude-headless-2` at
`bfa141ed`. **The owner answers the five decisions at the top of
design.md before T5 starts**; tasks below assume the recommendations
(notice-only up delivery, `--bg` pull-only, `claude_approver` opt-in,
live view then a hand-off with the child's profile, `SendMessage` off for
headless). If a decision goes the other way, update the task before
spawning it.

## Order, parallelism and PRs

```
PR-A (schema, transcripts, results):   T1 → T2,   T3 ∥ T1
PR-B (mailbox, verbs, delivery):       T4 ∥ T1..T3,   T4 → T5 → T6 → T7
PR-C (attach, desktop):                T6 → T8 → T9 → T10
```

| Task | PR | Depends on | Size | Parallel with |
|---|---|---|---|---|
| T1 event schema v1 and `usage` events | A | — | medium | T3, T4 |
| T2 `ws machine logs` formats and follow, `ws machine search` | A | T1 | medium | T3, T4 |
| T3 structured results | A | — | medium | T1, T2, T4 |
| T4 `internal/mail`: store, ids, limits, framing | B | — | medium | T1, T2, T3 |
| T5 verbs (`ws machine send/ask/reply/inbox`, `ws message`), guides, `wait` | B | T4 (and PR-A merged for the `result` message) | large (split point marked) | — |
| T6 claude-headless delivery in the daemon | B | T5 | large (split point marked) | — |
| T7 remote environments and the `ws` runner | B | T5 | medium | T6 (disjoint files; see note) |
| T8 hand-off and the CLI live view (`ws attach`) | C | T6 | large (split point marked) | — |
| T9 desktop, Rust side | C | T8 | medium | — |
| T10 desktop, TypeScript side | C | T9 | medium | — |

**PRs**, each stacked: **PR-A** = T1-T3 on `feat/claude-headless-2`
(branch `feat/agent-comms-a`); **PR-B** = T4-T7 on PR-A
(`feat/agent-comms-b`); **PR-C** = T8-T10 on PR-B (`feat/agent-comms-c`).
Put the merge order at the top of every PR body. T4 touches no file of
PR-A, so it may be built beside T1-T3 on `feat/agent-comms-b` cut from
`feat/agent-comms-a`'s first commit and rebased (`merge.sh --rebase`).

T6 ∥ T7: T6 owns `internal/claudehost/*` and `internal/daemon/*`; T7 owns
`internal/envproto/*`, `internal/environment/*`, `internal/runner/*` and
`internal/agent/agent.go`. Both add one line to `internal/cli/app.go`
wiring: whoever merges second rebases.

## Environment limits for implementers

- The pod: Linux, 128 GiB, Go 1.27.3, `claude` 2.1.339 on `PATH`, cargo
  1.99.1, **Node 20.19.2** (the desktop needs Node 22.12+: install Node 24
  from the official tarball into `$CLAUDE_JOB_DIR/tmp` with its SHA256
  checked, or leave `make desktop-test` to the verifier and say so).
- No real login and no token: **never** run `claude` against Anthropic.
  Use `make fakes` and `bin/fake-anthropic` with `ANTHROPIC_API_KEY=fake`,
  or `make e2e-claude` (it sets everything up). Never read, print or store
  a credential or an environment value.
- Never run `ws daemon …`, `ws restart`, `ws restore`, `ws continue`
  against the shared daemon; the e2e tests start private daemons in temp
  dirs. Never stop or restart the Claude daemon. Never `pgrep -f`/`pkill -f`.
- No Windows or macOS: Windows-only and darwin-only code compiles with
  `GOOS=windows go vet ./...` and `GOOS=darwin go vet ./...` only.
- Heavy checks one at a time: `go test -p 2`; `make e2e-claude` alone.
- Pinned counts to check when adding things: `internal/cli/llm_test.go`
  "every command has a guide" (every new command needs
  `internal/cli/guides/<command>.md`); `internal/envproto/payloads.go`
  `Protocol = 5` (T7 bumps it to 6 and adds `ProtocolMail = 6`);
  `docs/tools/ws-machine.md` lists every `ws machine` verb.
- Repo rule: **no `Co-Authored-By` trailer** in commits (it overrides the
  role prompt).

## Rules for every implementer

- Go standards from the handbook: `interfaces.go` at the consumer with one
  `//go:generate go tool moq -out moq_test.go . <names>` line, constructor
  injection, `t.Context()`, testify `require`/`assert`, one test function
  per function with `t.Run` subtests, `t.Parallel()` only for I/O tests,
  errors wrapped `"doing x: %w"`, `log/slog` only, `encoding/json/v2` in
  new code, no `init()`.
- Commit and push after each file you finish and before the slowest suite.
- List anything you couldn't run under `## Not run here`; record `PASS` if
  everything that could run passed. Report product bugs; don't weaken
  assertions.
- Mutate each new test's target on a scratch copy and report survivors.
- Never wait with a loop on `pgrep -f`; before `ws machine result`, make
  sure no background job of yours still runs.

---

## T1. Event schema v1 and `usage` events (PR-A)

**Design:** §3.1-3.4. **Files:** `internal/agent/transcript.go`,
`internal/agent/transcript_test.go`, `internal/agent/kinds.go` (new),
`internal/agent/kinds_test.go` (new), `internal/agent/cap.go` (new),
`internal/agent/cap_test.go` (new), `internal/claudehost/events.go`,
`internal/claudehost/events_test.go`, `internal/claudehost/session.go`
(only `writeEvent` and where the transcript is opened),
`internal/session/claudeheadless.go` (`decodeNeutral`),
`internal/session/claudeheadless_test.go`, `docs/state.md` (the
transcript line).

**Do:**
1. `kinds.go`: exported constants for every kind in design §3.2
   (`KindStart = "start"`, … `KindMessageIn = "message_in"`,
   `KindMessageOut`, `KindNotice`, `KindUsage`, `KindStructuredResult`,
   `KindHandoff`), and `const SchemaVersion = 1`. Replace the unexported
   `kind…` constants in `internal/agent/transcript.go` and
   `internal/claudehost/events.go` with them (same strings).
2. `Event` gains `V int` and `Seq int64`; its JSON (marshal and the
   reader) puts `v` and `seq` beside `time`, `step`, `kind`. A line without
   `v` decodes with `V == 0`.
3. `cap.go`:
   ```go
   const (TextCap = 2 << 10; ContentCap = 8 << 10; BodyCap = 8 << 10; LineCap = 64 << 10; FileCap = 64 << 20)
   // CapEvent cuts ev's string payload fields so its line fits LineCap,
   // largest first, without splitting a rune, and sets "truncated": true when it cut.
   func CapEvent(ev *Event) error
   // NextSeq is 1 + the seq of path's last complete line; for a v0 file,
   // 1 + its number of lines; 1 for a missing or empty file.
   func NextSeq(path string) (int64, error)
   ```
4. `Transcript.Write` sets `V = SchemaVersion` and the next `Seq`, calls
   `CapEvent`, and past `FileCap` writes one `truncated`
   `{"reason":"size"}` event and then only the kinds §3.3 keeps (bodies
   dropped from `message_in`/`message_out`).
5. `claudehost`: open the transcript through a small `eventWriter` with
   the same behaviour (`newEventWriter(path string, red func(string) string) (*eventWriter, error)`,
   `(*eventWriter).write(ev agent.Event) error`) so both runners share
   seq, caps and the size rule.
6. `claudehost.Events`: for each distinct assistant `message.id` with
   tokens, emit one `usage` event (`input_tokens`, `output_tokens`,
   `cache_creation_input_tokens`, `cache_read_input_tokens`, `model`,
   `request`); later lines with the same id don't repeat it (the profile
   fix of PR #174 already tells lines apart by id; reuse that rule).
7. `decodeNeutral` reads `v` and `seq` like `time` and `step` and drops
   them from the payload.

**Acceptance:**
- A transcript written by either runner has `v:1` and `seq` 1, 2, 3 …;
  reopening a file continues the seq; a v0 file continues at lines + 1.
- A 100 KiB tool result produces a line ≤ 64 KiB with `truncated: true`.
- A four-request turn whose assistant lines repeat ids yields exactly
  four `usage` events with the per-request numbers (fixture of PR #174:
  7590, 7719, 8374, 8626 input-side tokens).
- `ws machine logs` output still parses in the existing tests.

**Verify:**
```
go test -p 2 ./internal/agent/ ./internal/claudehost/ ./internal/session/ ./internal/cli/
go vet ./... && make lint
```

## T2. `ws machine logs` formats and follow, `ws machine search` (PR-A)

**Design:** §3.5, §3.6, §8.2. **Depends on:** T1. **Files:**
`internal/agent/render.go` (new), `internal/agent/render_test.go` (new),
`internal/agent/testdata/render/` (new golden files),
`internal/cli/machine_logs.go`, `internal/cli/machine_logs_test.go`,
`internal/cli/machine_search.go` (new), `internal/cli/machine_search_test.go`
(new), `internal/cli/machine.go` (register `search`),
`internal/cli/guides/ws-machine-logs.md`,
`internal/cli/guides/ws-machine-search.md` (new), `docs/tools/ws-machine.md`.

**Do:**
1. `render.go`: `type Format string` with `FormatJSON`, `FormatText`,
   `FormatMarkdown`; `func Render(w io.Writer, events []Event, f Format) error`
   as design §3.5, unknown kinds as `[seq] HH:MM:SS <kind>` plus their
   payload's first string field. `func ParseFormat(s string) (Format, error)`.
2. `ws machine logs`: `--format json|text|markdown` (default json),
   `--kinds a,b`, `--since SEQ` (events with `seq` > SEQ), `--follow` and
   `--follow-timeout DUR` (default 10m, max 60m) exactly as design §8.2:
   JSON lines `{"event":{…}}` or `{"text":"…"}`, last line
   `{"end":"finished"|"timeout"}`; polls the file every 500 ms and the
   child's state every 5 s; only for `ws` runner and headless children
   (a `--bg` child with `--follow` is `usage`).
3. `ws machine search <REGEXP> [--child ID]... [--kinds K,K] [--limit N]`:
   transcripts of the caller and its descendants, removed ones included
   (`removedRunnerLog`'s lookup), line limit 64 KiB, at most 256 MiB read
   per call (then `"more": true` and a warning), `--limit` default 50,
   max 500. Output `{"hits":[{"id","seq","time","kind","snippet"}],"more":bool,"warnings":[]}`;
   `snippet` is 160 characters around the first match. A bad regexp is
   `usage`.

**Acceptance:** golden text and markdown for
`testdata/render/all-kinds.jsonl` (every kind, a v0 line, an unknown
kind); `--follow` ends with `finished` when the fake child records a
result; `search` never returns a sibling's or another tree's hits.

**Verify:**
```
go test -p 2 ./internal/agent/ ./internal/cli/ -run 'Render|MachineLogs|MachineSearch|LLM'
make lint
```

## T3. Structured results (PR-A)

**Design:** §5. **Files:** `internal/machine/result.go`,
`internal/machine/store.go`, `internal/machine/store_test.go`,
`internal/machine/schema.go` (new), `internal/machine/schema_test.go`
(new), `internal/config/runner.go` (role `result_schema`),
`internal/config/runner_test.go`, `internal/cli/machine.go` (spawn
`--result-schema`, prompt line), `internal/cli/machine_result.go`,
`internal/cli/machine_result_test.go`, `internal/cli/machine_wait.go`
(`resultInfo`), `internal/cli/machine_wait_test.go`,
`internal/cli/guides/ws-machine-result.md`,
`internal/cli/guides/ws-machine-spawn.md`, `docs/tools/ws-machine.md`.

**Do:**
1. Signatures of design §5.3. `CompileSchema` uses
   `github.com/santhosh-tekuri/jsonschema/v6` (already in `go.mod`, used
   by `internal/review/schema`): draft 2020-12, a loader that refuses any
   `$ref` not starting with `#` (`schema_invalid`), 64 KiB max.
2. `ws machine spawn --result-schema PATH|-` and role
   `result_schema` (path relative to the roles dir, or a string starting
   with `{`): compile, write `result-schema.json` (0600) and its sha256 in
   `spawn.toml` `result_schema`, and append the prompt line of design
   §5.2 step 2. A spawn of a `--bg`, `ws` or headless child all work the
   same.
3. `ws machine result <VERDICT> --file F [--data PATH|-] [--schema]`:
   `--schema` prints `{"schema": …|null}` and records nothing; with a
   schema, missing or invalid `--data` is exit 2 `result_invalid` with
   `details.errors` (≤ 20 `{path, message}`); a schema with
   `properties.verdict` and data whose `verdict` differs is
   `result_mismatch`; data > 256 KiB is `message_too_large`; without a
   schema, `--data` must be valid JSON. Store `result.json` (0600),
   `result.toml` `data = true`, `schema_sha256`.
4. `resultInfo` adds `data` (inline ≤ 16 KiB) and `data_file`
   (otherwise) to `wait` and `children` items.
5. When a transcript exists for the caller (headless or `ws` runner),
   append a `structured_result` event (T1's kind) to it.

**Acceptance:** the four outcomes (valid, invalid with errors, mismatch,
too large); a remote `$ref` refused at spawn; inline vs file data at the
16 KiB boundary; a child without a schema behaves as today.

**Verify:**
```
go test -p 2 ./internal/machine/ ./internal/config/ ./internal/cli/ -run 'Schema|Result|Spawn|Wait|Role|LLM'
make lint
```

## T4. `internal/mail`: store, ids, limits, framing (PR-B)

**Design:** §4.1-4.4, §4.6-4.8. **Files (all new):**
`internal/mail/message.go`, `internal/mail/message_test.go`,
`internal/mail/id.go`, `internal/mail/id_test.go`,
`internal/mail/store.go`, `internal/mail/store_test.go`,
`internal/mail/limits.go`, `internal/mail/limits_test.go`,
`internal/mail/frame.go`, `internal/mail/frame_test.go`,
`internal/mail/interfaces.go`, `internal/mail/moq_test.go`,
`docs/state.md` (the `mail/` directory).

**Do:**
1. Types of design §4.1 and §4.4: `Kind`, `State`, `Party`, `Message`,
   `Receipt`, `Entry`, `Query`, `Store`, `FileStore`, and errors
   `ErrDuplicate`, `ErrNoMessage`, `ErrTooLarge`, `ErrRateLimited`
   (with `RetryAfter time.Duration` via a typed `RateLimitError`),
   `ErrTooManyOpen`, `ErrFull`, `ErrAlreadyAnswered`.
2. `id.go`: `func NewID(now time.Time, rnd io.Reader) (string, error)`
   (`m-` + 26 Crockford base32: 48-bit ms, 80 random bits) and
   `func UUIDFor(id string) string` (RFC 9562 version 8 from SHA-256 of
   the id).
3. `FileStore` over `state/<root>/mail/log.jsonl` with
   `internal/lockfile`; dirs 0700, file 0600; `Append` fsyncs before
   unlocking; a line that fails to parse is skipped and counted
   (`Query` returns it as a warning string through
   `func (s *FileStore) Warnings() []string`), never fatal.
4. `limits.go`: every row of design §4.7 as constants and
   `func check(m *Message, log []Entry, now time.Time) error`.
5. `frame.go`:
   ```go
   // Frame is the user-turn text for m delivered to a recipient whose
   // relation to the sender is rel ("parent", "ancestor", "child", "person", "ws").
   func Frame(m *Message, rel string) (string, error) // ≤ 40 KiB, body cut with a pointer when longer
   func Notice(about string, ids []string, text string) string
   ```
   Attribute values must match `^[A-Za-z0-9._:-]{1,80}$` (else an error);
   `<ws-`/`</ws-` in any case → `&lt;ws-`/`&lt;/ws-`.

**Acceptance:** two processes appending 500 messages each (via
`internal/exectest`) give 1000 distinct ids and gapless seqs; each §4.7
limit has a test; the C10 body frames to exactly one opening and one
closing tag; folding `written` then `delivered` then `read` gives
`read`; a duplicate idempotency key returns the stored message.

**Verify:**
```
go test -race -p 2 ./internal/mail/
make lint
```

## T5. Verbs, guides and `ws machine wait` (PR-B)

**Design:** §4.5, §6.3, §6.4, §8.1, §8.3, §8.5. **Depends on:** T4 (and
PR-A for T3's `result` hook). **Files:**
`internal/cli/machine_mail.go` (new: send, ask, reply, inbox),
`internal/cli/machine_mail_test.go` (new), `internal/cli/message.go`
(new: `ws message`), `internal/cli/message_test.go` (new),
`internal/cli/machine.go` (register), `internal/cli/app.go` (wire
`mail.NewFileStore`), `internal/cli/interfaces.go` (a `mailStore`
consumer interface), `internal/cli/machine_wait.go`,
`internal/cli/machine_wait_test.go`, `internal/cli/machine_result.go`
(append the `result` message), `internal/cli/errors.go` (codes),
`internal/cli/mail_hint.go` (new: the unread hint, appended to `a.warned`
by `ws machine` commands; `App.warnings()` in `internal/cli/cache.go`
already joins `a.warned` into every output), `internal/cli/guides/ws-machine-send.md`, `ws-machine-ask.md`,
`ws-machine-reply.md`, `ws-machine-inbox.md`, `ws-message.md`,
`ws-message-send.md`, `ws-message-list.md`, `ws-message-reply.md`
(new), `internal/cli/guides/ws-machine.md`, `ws-machine-wait.md`,
`internal/cli/guides/ws-llm.md` (the §8.5 text), `docs/tools/ws-machine.md`,
`docs/tools/ws-message.md` (new), `internal/claudehost/policy.go` (deny
`Bash(ws message *)` in `strict`).

**Do (part 1, split point after this list):**
1. `send`, `ask`, `reply`, `inbox` with the flags, defaults, JSON and
   errors of §8.1; targets per §4.5 (`parent` resolves to the caller's
   parent; ancestors and descendants from the workspace list; remote ones
   from the ledger are accepted and stored with `to.environment`, delivery
   is T7's); `WS_AGENT_WORKSPACE` mismatch is `caller_mismatch`.
2. After storing a message to a local workspace whose session runner is
   `claude-headless`, call the daemon's `deliver` route if T6 has landed;
   until then, nothing (the interface method may return
   `ErrUnsupported`; ignore it).
3. `ask --wait DUR` polls the store every 1 s for an `answer` with
   `reply_to`; `inbox --wait DUR` for any new message; both cap DUR
   (§4.7). Pull reads write `delivered` and (unless `--no-mark-read`)
   `read` receipts.
4. `ws machine result` appends a `result` message (`data`: verdict,
   outcome, report path, structured data or its file) to the parent.

**Do (part 2):**
5. `ws message send|list|reply` (§8.3), refusing with `person_only` per
   §4.5; `from` is `{"kind":"person"}`.
6. `ws machine wait`: open questions and approval requests to the caller
   from a target or its descendants return the wait per §6.3 (`input` or
   `approval`, `blocked`, `messages[]`, item error `child_input`,
   `--ignore-questions`); `messages` also in `ws machine children` items.
7. The unread hint of §6.4 in every `ws machine` command's `warnings`
   except the four mail verbs.
8. Guides and `docs/tools` pages; strict deny rule for `ws message`.

**Acceptance:** a child can `ask parent` and its parent's `wait` returns
`input` with the message; `reply` answers it and a second reply is
`already_answered`; a sibling target is `not_in_tree`; `ws message` in an
agent workspace is `person_only`; `ws machine children` shows the hint;
`llm_test.go`'s guide check passes.

**Verify:**
```
go test -p 2 ./internal/cli/ -run 'MachineMail|Message|MachineWait|MachineResult|LLM|Children'
go test -p 2 ./internal/claudehost/ -run Policy
make lint
```

## T6. claude-headless delivery in the daemon (PR-B)

**Design:** §6.2, §6.5, §4.8, §3.2 (`message_in`, `notice`). **Depends
on:** T5. **Files:** `internal/claude/headless.go` (add
`--replay-user-messages`; check the minimum version),
`internal/claude/headless_test.go`, `internal/claude/stream.go` (parse
`isReplay` and `uuid` on user lines), `internal/claude/stream_test.go`,
`internal/claudehost/interfaces.go` (`mailbox`), `internal/claudehost/session.go`,
`internal/claudehost/deliver.go` (new), `internal/claudehost/deliver_test.go`
(new), `internal/claudehost/inflight.go` (`Message` field),
`internal/claudehost/manager.go` (`Deliver`, `Interrupt`),
`internal/claudehost/env.go` (`WS_AGENT_WORKSPACE`),
`internal/claudehost/moq_test.go` (regenerate), `internal/daemon/server.go`
(routes `deliver`, `interrupt`; `send` through the mailbox),
`internal/daemon/client.go`, `internal/daemon/supervisor.go`,
`internal/daemon/server_test.go`, `internal/daemon/client_test.go`,
`internal/session/session.go` (`Message.ID/UUID`, `Interrupter`),
`internal/session/claudeheadless.go`, `internal/cli/headless_start.go`
(framing paragraph appended to the instructions; pass the root),
`internal/cli/runner_control.go`, `internal/fakeanthropic/testdata/default.yaml`
(rules `ASK:` and `REPLY:` of design §10), `docs/design/agent-sessions/fake-anthropic.md`,
`e2e/claude/comms_test.go` (new).

**Do (part 1, split point after step 5):**
1. `--replay-user-messages` in the headless argv; run
   `make e2e-claude` against 2.1.339; if 2.1.337 is installable in the pod
   (`npm view` is not available offline: skip and say so), check it there
   too, else note the minimum as UNVERIFIED in the PR.
2. `deliver.go`: the delivery loop of §6.2 (query `queued` to this
   workspace in seq order; frame with `mail.Frame`; write
   `{"type":"user","uuid":…,"message":…}`; `written` receipt;
   hold while handed off or stopping). Triggers: `Open`, `Deliver`, after
   each `result`, the tick.
3. On a replay echo with a known uuid: `delivered` receipt, `message_in`
   event (body ≤ 8 KiB); if the session was idle, write the in-flight
   marker with `message`.
4. `cancel`: hold, mark the sender's undelivered messages `cancelled`,
   `interrupt` control request, then write the framed cancel.
5. `Reconcile`: `written` without `delivered` → back to `queued`, unless
   `stream.jsonl` holds an `isReplay` line with that uuid (then
   `delivered`).
6. Daemon routes of §6.5 (`deliver`, `interrupt`; `handoff`/`release`
   are T8). `POST /v1/runners/{id}/send` stores a person `instruction`
   and calls `Deliver`.
7. Notices to an idle headless parent (§6.2 last bullet), coalesced to
   one per minute, `notice` event.
8. `WS_AGENT_WORKSPACE=<id>` in `claude`'s env.
9. `e2e/claude/comms_test.go`: the four scenarios of design §10's e2e row.

**Acceptance:** the fake-`claude` session tests show a mid-turn message
acknowledged once (C1), a next-turn message with a marker (C2), cancel
dropping undelivered messages and interrupting (C4), and after a
simulated restart an unechoed message delivered exactly once (C5); the
e2e passes with the real `claude`; the C10 injection is denied.

**Verify:**
```
go test -p 2 ./internal/claude/ ./internal/claudehost/ ./internal/daemon/ ./internal/session/
make build fakes && WS_E2E_CLAUDE=1 go test -tags e2e -p 1 -timeout 15m -run 'Comms|Headless' ./e2e/claude/
GOOS=windows go vet ./internal/claudehost/ ./internal/daemon/ && GOOS=darwin go vet ./internal/claudehost/ ./internal/daemon/
make lint
```

## T7. Remote environments and the `ws` runner (PR-B)

**Design:** §4.4 (remote), §6.1 rows "ws runner" and "remote".
**Depends on:** T5. **Parallel with:** T6 (see the note at the top).
**Files:** `internal/envproto/payloads.go` (`Protocol = 6`,
`ProtocolMail = 6`), `internal/envproto/ops.go` (`OpMailAppend =
"mail.append"`, controller → agent, Since 6, 30 s; `MailAppendArgs`),
`internal/envproto/scope.go` (`OpScopeMail = "scope.mail"`, up, 30 s),
`internal/envproto/*_test.go`, `internal/environment/controller.go`,
`internal/environment/scope.go`, `internal/environment/*_test.go`,
`internal/cli/env_agent_ops.go`, `internal/cli/machine_mail.go` (remote
send and pull retry), `internal/cli/machine_mail_test.go`,
`internal/agent/agent.go` (`Config.Inbox`), `internal/agent/agent_test.go`,
`internal/runner/setup.go` and `internal/runner/exec.go` (wire `Inbox`),
`internal/runner/exec_test.go`.

**Do:**
1. `mail.append` (args: `root`, `message`) appends on the agent machine
   after checking the target workspace is there and its ancestors include
   the caller; `scope.mail` (up) appends on the controller after the
   same check in reverse. Older peers (`Protocol` < 6) answer
   `unsupported`; the sender keeps the message `queued` with a warning.
2. Messages `queued` to or from another environment are retried by each
   `ws machine` call of the sender (at most 5 per call) and by the
   daemon's environment tick.
3. `agent.Config.Inbox func(ctx context.Context) ([]string, error)`: the
   `ws` runner calls it before each model request and appends each
   returned frame as a user message; the runner's `Inbox` reads `queued`
   messages to the workspace, frames them (`mail.Frame`), and records
   `delivered` plus a `message_in` transcript event.

**Acceptance:** a controller-to-agent and an agent-to-controller message
round-trip in the environment tests' in-memory pair; a `ws` runner child
in `e2e/runner` (fake-ollama) gets a message between steps and its
transcript shows `message_in`; a peer at protocol 5 leaves the message
`queued` with a warning.

**Verify:**
```
go test -p 2 ./internal/envproto/ ./internal/environment/ ./internal/agent/ ./internal/runner/ ./internal/cli/ -run 'Mail|Scope|Protocol|Inbox|Runner'
make build fakes && go test -tags e2e -p 1 -timeout 10m ./e2e/runner/
make lint
```

## T8. Hand-off and the CLI live view (PR-C)

**Design:** §7.2 (CLI), §7.3, §8.4. **Depends on:** T6. **Files:**
`internal/session/session.go` (`HandOffer`, `HandOffTicket`,
`HandOffOptions`, `ErrHandOffBusy`), `internal/session/claudeheadless.go`,
`internal/claudehost/handoff.go` (new), `internal/claudehost/handoff_test.go`
(new), `internal/claudehost/session.go` (hold, release on a dead holder in
the tick), `internal/claudehost/manager.go`, `internal/daemon/server.go`
(`handoff`, `release`), `internal/daemon/client.go`,
`internal/daemon/server_test.go`, `internal/cli/attach.go`,
`internal/cli/attach_test.go`, `internal/cli/attach_live.go` (new),
`internal/cli/attach_live_test.go` (new), `internal/cli/attach_takeover.go`
(new), `internal/cli/attach_takeover_test.go` (new),
`internal/envproto/ops.go` (`TermTakeover` kind of `terminal.open`),
`internal/cli/guides/ws-attach.md`, `docs/tools/ws-attach.md`,
`e2e/claude/takeover_test.go` (new, `//go:build e2e && linux`).

**Do (part 1, split point after step 3):**
1. `HandOff`/`Release` in `claudehost` per §7.3 steps 1, 4, 5, 6:
   `handoff.json` (0600), `status.json` `handoff`, `handoff` events, held
   mailbox, `handoff_busy`, dead-holder release (pid and start time).
2. Daemon routes `POST /v1/runners/{id}/handoff` and `/release` (§6.5).
3. `ws attach <id>` for headless and `ws` runner agents: the live view of
   §7.2 (T2's follow and render; line input; `/ask`, `/approve`, `/deny`,
   `/cancel`, `/takeover`, `/quit`), writing person messages through
   T5's store; `--bg` agents keep `claude attach`.

**Do (part 2):**
4. `ws attach --takeover [--now] <id>`: §7.3 steps 1-4 in the CLI: call
   `handoff`, `trustKeeper.EnsureTrust` on the workspace, build the env
   with `claudehost`'s token resolution (never printing it), run `claude`
   through `internal/claude` (lint keeps `exec.Command("claude")` there)
   with the ticket's flags and `--permission-mode default`, inheriting the
   terminal; call `release` on exit, also on SIGINT/SIGTERM.
5. Remote: `--env` sends `terminal.open` with kind `takeover`.
6. `e2e/claude/takeover_test.go`: spawn a headless child against the
   fake, pre-trust the workspaces root in the test's config dir, mark
   onboarding done and the fake key approved (constraints C7.1), run
   `ws attach --takeover` under `internal/ptyproc`, type a message, see
   `saw: …`, `/exit`, then check the session resumed and a message sent
   during the hand-off was delivered after it.

**Acceptance:** `--takeover` while a turn runs waits for it (or
interrupts with `--now`); a second `--takeover` is `handoff_busy`; killing
the CLI releases within one tick; the e2e passes on Linux.

**Verify:**
```
go test -p 2 ./internal/claudehost/ ./internal/daemon/ ./internal/session/ ./internal/cli/ -run 'HandOff|Attach|Takeover|LLM'
make build fakes && WS_E2E_CLAUDE=1 go test -tags e2e -p 1 -timeout 15m -run Takeover ./e2e/claude/
GOOS=windows go vet ./internal/cli/ && GOOS=darwin go vet ./internal/cli/
make lint
```

## T9. Desktop, Rust side (PR-C)

**Design:** §7.4 (Rust rows), §3.6. **Depends on:** T8. **Files:**
`desktop/src-tauri/src/pty.rs`, `desktop/src-tauri/src/transcript.rs`,
`desktop/src-tauri/src/mail.rs` (new), `desktop/src-tauri/src/lib.rs`
(register commands), `desktop/src-tauri/src/tray/attention.rs`,
`desktop/src-tauri/src/stats/ingest.rs`, `desktop/src-tauri/src/citations.rs`,
`desktop/src-tauri/src/wiki_citations.rs`, and their `#[cfg(test)]`
modules.

**Do:**
1. `TermSpec::Takeover { workspace_id: String, environment: Option<String>, cwd: Option<String> }`
   → `ws attach --takeover [--env=<e>] -- <id>`; bad ids are `bad_args`
   (reuse `check_env_name`).
2. `transcript.rs`: `Item::Message { id, at, direction, from, kind, text }`
   and `Item::Handoff { id, at, phase }`; map `message_in`,
   `message_out`, `notice` (as `Notice`), `handoff`, `structured_result`
   (as `Notice` "Result: <verdict>"), skip `usage`; unknown kinds as
   `Notice` with the kind.
3. `mail.rs`: `#[tauri::command] mail_send(workspace_id, environment, kind, text, reply_to)`,
   `mail_list(workspace_id, environment, open_only)`,
   `mail_reply(id, text, allow: Option<bool>)` running `ws message … --json`
   through `Runner`, validating ids (`m-` + 26 base32) and kinds first.
4. `attention.rs`: open `question`/`approval_request` to the person, and
   questions open > 10 min, raise attention (reuse the existing
   mechanism; one notification per message id).
5. `stats/ingest.rs`: runner transcripts' `usage` events count per model.
6. Citations: `message_in` from the person counts as a user message;
   from an agent, not.

**Acceptance:** unit tests for each mapping and command argument check;
both cargo feature sets pass.

**Verify:**
```
cd desktop/src-tauri && cargo test && cargo clippy --all-targets -- -D warnings
cd desktop/src-tauri && cargo test --no-default-features --features online && cargo clippy --no-default-features --features online --all-targets -- -D warnings
```

## T10. Desktop, TypeScript side (PR-C)

**Design:** §7.2 (desktop), §7.4 (TS rows). **Depends on:** T9.
**Files:** `desktop/src/api.ts`, `desktop/src/api.test.ts`,
`desktop/src/features/mail/mailSlice.ts` (new), `mailSlice.test.ts` (new),
`desktop/src/features/mail/MessageComposer.tsx` (new),
`MessageComposer.test.tsx` (new), `MessageComposer.module.css` (new),
`desktop/src/features/conversation/ConversationView.tsx`,
`ConversationView.test.tsx`, `rows.ts`, `rows.test.ts`,
`desktop/src/features/agents/EntryPane.tsx`, `EntryPane.test.tsx`,
`desktop/src/features/terminals/terminalsSlice.ts`,
`terminalsSlice.test.ts`, `desktop/src/store.ts` (register the slice).

**Do:**
1. `api.ts`: `MailMessage` (fields of design §8.1's inbox item, camelCase),
   `Entry.openMessages: number`, `Entry.handoff: boolean`, and
   `mailSend`, `mailList`, `mailReply` invoking T9's commands.
2. `mailSlice`: per-workspace messages, send/reply thunks, errors as
   toasts (existing pattern).
3. `MessageComposer`: wraps `ReplyBox`'s attachment and citation pieces,
   sends a person `instruction` (Shift+Enter newline, Enter send, a kind
   menu: instruction, question, note, cancel with a confirm).
4. `ConversationView`/`rows.ts`: message rows with direction and sender,
   an approval card with Allow and Deny when a pending approval is in
   the entry, the composer for `claude-headless` and `ws` runner agents.
5. `EntryPane`: remove `headlessTerminalNote`; a "Take over in a
   terminal" action for headless agents opening a `takeover` terminal;
   a badge with `openMessages`.

**Acceptance:** vitest for the slice, the composer (send, cancel
confirm), the rows and the pane; `npm run typecheck`; no layout change for
`--bg` agents. Screenshots are the orchestrator's screenshot child's job.

**Verify (Node 22.12+ needed; see the environment limits):**
```
cd desktop && npm ci && npm run typecheck && npm test -- --maxWorkers=2 --testTimeout=60000
```
