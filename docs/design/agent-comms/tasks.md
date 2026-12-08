# agent-comms: tasks

Design: [design.md](design.md). ADR: [0096](../../adrs/0096-agent-comms.md).
**Every task: read [constraints.md](constraints.md) first** (C1 to C11),
and the design sections it names.

**Base:** `design/agent-comms` at **`a97a1e3e`** or later (check
`git log`): the head of `feat/claude-headless-2` (PR #174) merged into
`design/agent-comms`. The owner has answered the five design decisions
(all accepted; decision 4 is a **live view only**, no hand-off, no
`ws attach --takeover`, no PTY, no ConPTY). Nothing in these tasks runs
`claude --resume` in a terminal.

**Merge order, put at the top of every PR body:** #171, #172, #174, #176,
then PR-A, PR-B, PR-C.

## Three stacked PRs

| PR | Branch | Base | Content |
|---|---|---|---|
| PR-A | `feat/agent-comms-1` | `design/agent-comms` | event schema v1 and structured transcripts: events, usage, `logs` formats and `--follow`, `search`, structured results (A1-A8) |
| PR-B | `feat/agent-comms-2` | `feat/agent-comms-1` | mailbox (`internal/mail`), CLI verbs (`send`, `ask`, `reply`, `inbox`, `ws message`, guides, `wait`), delivery in the daemon including the delivered-true fix, remote environments and the `ws` runner; **D5 is the very last task** (B1-B15) |
| PR-C | `feat/agent-comms-3` | `feat/agent-comms-2` | live view (the CLI's `ws machine logs --follow` is already in PR-A): desktop Rust and TypeScript with the message box, and the `ws attach` message for headless children (C1-C4) |

```
PR-A:  A1 → A2,  A1 → A3 → A4,  A1 → A5,  A6 → A7,  A6 → A8 (A8 also needs A1)
PR-B:  B1 → B2 → B3 → B4,  B3 → B5 → B6,
       B2 → B7 → B8 → B9 → B10 → B11 → B12,   B3 → B13,   B3 → B14,   (all) → B15
PR-C:  C1 (small),  C2 → C3 → C4
```

## Task table

`small` = under about 300 changed lines and one concern. `∥` = may run in
parallel with the named tasks (disjoint files).

| Task | PR | Depends on | Size | Parallel with |
|---|---|---|---|---|
| A1 kinds, `Event` v/seq, caps, `NextSeq` | A | - | small | A6 |
| A2 `claudehost` event writer and `usage` events | A | A1 | medium | A3, A5, A6 |
| A3 `Render` text/markdown/json | A | A1 | small | A2, A5, A6 |
| A4 `ws machine logs` flags and `--follow` | A | A3 | medium | A5, A7 |
| A5 `ws machine search` | A | A1 | small | A2, A3, A4 |
| A6 result schema compile/validate and store | A | - | small | A1-A5 |
| A7 `--result-schema` on spawn, role `result_schema` | A | A6 | small | A4, A5 |
| A8 `ws machine result --data/--schema`, `wait`/`children` data | A | A1, A6 | medium | A4, A5 |
| B1 `internal/mail`: message, ids, `FileStore` | B | - (builds beside PR-A) | medium | A-tasks |
| B2 `internal/mail`: limits and framing | B | B1 | small | - |
| B3 verbs `send`, `ask`, `reply`, `inbox` | B | B2 | large (split point marked) | - |
| B4 `ws message` for people, `person_only`, strict deny rule | B | B3 | small | B5, B13, B14 |
| B5 `ws machine wait`/`children` messages, unread hint, `result` message | B | B3, A8 | medium | B4, B13, B14 |
| B6 guides and `docs/tools` pages | B | B4, B5 | small | B7 |
| B7 **bug fix**, part 1: acknowledged delivery on the echo | B | B2 | medium | B3-B6 (disjoint files) |
| B8 **bug fix**, part 2: in-flight marker and exactly-once resend | B | B7 | medium | - |
| B9 delivery loop: `deliver`, `interrupt`, `cancel`, framing paragraph, `WS_AGENT_WORKSPACE` | B | B3, B8 | large (split point marked) | B13, B14 |
| B10 notices to an idle headless parent | B | B9 | small | B11 |
| B11 `claude_approver = "parent"` | B | B9 | medium | B10 |
| B12 e2e `comms_test.go` and the fake's rules | B | B9, B10 | medium | B13, B14 |
| B13 remote environments (`mail.append`, `scope.mail`) | B | B3 | medium | B9-B12, B14 |
| B14 the `ws` runner's inbox | B | B3 | small | B9-B13 |
| B15 **D5, last:** `--bg` children without `SendMessage`; procedure text to `ws machine send` | B | B1-B14 | small | - |
| C1 `ws attach` message for headless and `ws` runner agents | C | B3 | small | C2 |
| C2 desktop Rust: transcript mapping, `mail.rs`, attention, stats, citations | C | B4 | medium | C1 |
| C3 desktop TypeScript: `api.ts`, `mailSlice`, `MessageComposer` | C | C2 | medium | - |
| C4 desktop TypeScript: conversation rows, approval card, `EntryPane` | C | C3 | medium | - |

B1 touches no file of PR-A, so it may be built beside A1-A8 on
`feat/agent-comms-2` cut from `design/agent-comms` and rebased onto
`feat/agent-comms-1` once PR-A's branch is final (`merge.sh --rebase`).
B13, B14 and B9-B12 own disjoint packages (below), but each adds one line
to `internal/cli/app.go` wiring: whoever merges second rebases.

## Security checks every task's reviewer must make

The reviewer of **each** task checks the items that the task touches, and
says which it checked in its report:

1. **Tree isolation.** A child cannot read or write another workspace's
   mailbox: no verb, route or file path reaches a sibling's, a cousin's or
   another tree's messages (`not_in_tree`; `inbox --child` only for a
   descendant; the daemon routes and the environment ops check the same).
   `caller_mismatch` holds when `WS_AGENT_WORKSPACE` and the working
   directory disagree.
2. **No child text in a parent's user role.** A child's words reach a
   parent only as tool output (`ws machine inbox`, `ask --wait`, `wait`
   JSON); the only thing written into a headless parent's stdin is a
   `ws`-authored `<ws-notice>` (decision 1). No code path frames an `up`
   message with `mail.Frame` into a parent's input.
3. **Forged frames arrive escaped.** A `<ws-message ...>` (any case, also
   `</ws-`) in a child's text is written `&lt;ws-` / `&lt;/ws-`; frame
   attributes come only from the stored message and match
   `^[A-Za-z0-9._:-]{1,80}$` (C10).
4. **Size and rate limits hold.** Every §4.7 limit is enforced at the
   store, not only in the CLI; a loop of 1000 sends stops at the rate
   limit; a 33 KiB body, a 65 KiB `data`, the 6th open question and a
   full mailbox are refused; follow and search have their time and byte
   budgets.
5. **No token or environment value** in any message, state file, event,
   log line, error or test fixture: transcripts and `status.json` keep
   passing through the redactor, `WS_AGENT_WORKSPACE` is a workspace id
   only, nothing prints `os.Environ()` or a token path's content.
6. **Files:** new files 0600 in 0700 directories; no new world-readable
   path; the strict policy still denies the config dir.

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
- Heavy checks one at a time: `go test -p 2`; `npm test -- --maxWorkers=2
  --testTimeout=60000`; `make e2e-claude` alone.
- Pinned counts to check when adding things: `internal/cli/llm_test.go`
  "every command has a guide" (every new command needs
  `internal/cli/guides/<command>.md`); `internal/envproto/payloads.go`
  `Protocol = 5` (B13 bumps it to 6 and adds `ProtocolMail = 6`);
  `docs/tools/ws-machine.md` lists every `ws machine` verb.
- Repo rule: **no `Co-Authored-By` trailer** in commits (it overrides the
  role prompt).

## Rules for every implementer

- **Failing test first:** write the test, run it and see it fail for the
  right reason, then write the code. Say so in the report.
- Go standards from the handbook: `interfaces.go` at the consumer with one
  `//go:generate go tool moq -out moq_test.go . <names>` line, constructor
  injection, `t.Context()`, testify `require`/`assert`, one test function
  per function with `t.Run` subtests, `t.Parallel()` only for I/O tests,
  errors wrapped `"doing x: %w"`, `log/slog` only, `encoding/json/v2` in
  new code, no `init()`. TypeScript and Rust per the handbook pages.
- Commit and push after each file you finish and before the slowest suite.
- List anything you couldn't run under `## Not run here`; record `PASS` if
  everything that could run passed. Report product bugs; don't weaken
  assertions.
- **Mutation line:** mutate the target of each new test on a scratch copy
  and confirm the test fails; report survivors.
- Never wait with a loop on `pgrep -f`; before `ws machine result`, make
  sure no background job of yours still runs.

## Facts about the base head (`a97a1e3e`), re-checked for this file

- **Permission policy:** `internal/claudehost/policy.go` holds the policy
  names, `ValidatePermissions` and `RunPermissions`; the strict lists are
  `DefaultAllow` and `DefaultDeny` in **`internal/claudehost/settings.go`**
  (`Bash(ws machine *)` is already allowed, so new `ws machine` verbs need
  no allow change). The deny rule for `ws message` goes in `DefaultDeny`.
- **`status.json`:** `runner.Status` in `internal/runner/state.go`, written
  by `(*loop).writeStatus` in `internal/claudehost/session.go` through
  `runner.Files.WriteStatus`; **no task adds a field** (the old `handoff`
  field is gone). `sameStatus` ignores fields it does not list; add none.
- **In-flight marker:** `claudehost.InFlight{Step, Since}` in
  `internal/claudehost/inflight.go`, `WriteInFlight`/`ReadInFlight`,
  written by `(*loop).writeUser` before the line.
- **Send route:** `handleSend` in `internal/daemon/server.go` →
  `Supervisor.Send` (`internal/daemon/supervisor.go`) →
  `Manager.Send` → `Session.Send` → `loop.send`/`send1`/`writeUser`; it
  answers `deliverResponse{Delivered: true}` regardless of the model.
- **Strict-policy scope:** `internal/claude/start.go` builds `claude --bg`
  argv (`StartOptions`); headless argv is in `internal/claude/headless.go`.

---

# PR-A: `feat/agent-comms-1` (base `design/agent-comms`)

## A1. Kinds, `Event` `V`/`Seq`, caps, `NextSeq` (small)

**Design:** §3.1-3.4. **Files:** `internal/agent/kinds.go` (new),
`internal/agent/kinds_test.go` (new), `internal/agent/cap.go` (new),
`internal/agent/cap_test.go` (new), `internal/agent/transcript.go`,
`internal/agent/transcript_test.go`, `docs/state.md` (the transcript line).

**Do:**
1. `kinds.go`: exported constants for every kind in design §3.2
   (`KindStart = "start"`, … `KindMessageIn`, `KindMessageOut`,
   `KindNotice`, `KindUsage`, `KindStructuredResult`; **no** `KindHandoff`)
   and `const SchemaVersion = 1`. Replace the unexported `kind…` constants
   in `internal/agent/transcript.go` with them (same strings).
2. `Event` gains `V int` and `Seq int64`; its JSON (marshal and reader)
   puts `v` and `seq` beside `time`, `step`, `kind`. A line without `v`
   decodes with `V == 0`.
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
   `CapEvent`, and past `FileCap` writes one `truncated` `{"reason":"size"}`
   event and then only the kinds of §3.3 (bodies dropped from
   `message_in`/`message_out`).

**Acceptance:**
- A transcript written by the `ws` runner has `v:1` and `seq` 1, 2, 3 …;
  reopening continues the seq; a v0 file continues at lines + 1.
- A 100 KiB tool result gives a line ≤ 64 KiB with `truncated: true`; a
  multi-byte rune is never split.
- Past 64 MiB only the §3.3 kinds are written, bodies dropped.
- `ws machine logs` output still parses in the existing tests.

**Verify:**
```
go test -p 2 ./internal/agent/ ./internal/cli/ -run 'Transcript|Kind|Cap|NextSeq|Logs'
go vet ./... && make lint
```

## A2. `claudehost` event writer and `usage` events (medium)

**Design:** §3.1-3.4. **Depends on:** A1. **Files:**
`internal/claudehost/events.go`, `internal/claudehost/events_test.go`,
`internal/claudehost/eventwriter.go` (new),
`internal/claudehost/eventwriter_test.go` (new),
`internal/claudehost/session.go` (only `writeEvent` and where the
transcript is opened), `internal/session/claudeheadless.go`
(`decodeNeutral`), `internal/session/claudeheadless_test.go`.

**Do:**
1. `newEventWriter(path string, red func(string) string) (*eventWriter, error)`
   and `(*eventWriter).write(ev agent.Event) error`: same seq, caps and
   size rule as `agent.Transcript` (shares `agent.CapEvent`, `NextSeq`).
2. `claudehost.Events`: one `usage` event per distinct assistant
   `message.id` with tokens (`input_tokens`, `output_tokens`,
   `cache_creation_input_tokens`, `cache_read_input_tokens`, `model`,
   `request`); later lines with the same id don't repeat it (PR #174's
   profile fix already tells lines apart by id; reuse that rule).
3. `decodeNeutral` reads `v` and `seq` like `time` and `step` and drops
   them from the payload.

**Acceptance:** a headless transcript has `v:1` and gapless `seq`; a
four-request turn whose assistant lines repeat ids yields exactly four
`usage` events with the per-request numbers (PR #174's fixture: 7590,
7719, 8374, 8626 input-side tokens); `ClaudeHeadless.Events` returns
events without `v`/`seq` in the payload; `status.json` is unchanged.

**Verify:**
```
go test -p 2 ./internal/claudehost/ ./internal/session/ -run 'Event|Usage|Writer|Neutral'
go vet ./... && make lint
```

## A3. `Render` text, markdown, json (small)

**Design:** §3.5. **Depends on:** A1. **Files:** `internal/agent/render.go`
(new), `internal/agent/render_test.go` (new),
`internal/agent/testdata/render/all-kinds.jsonl` (new),
`internal/agent/testdata/render/all-kinds.text.golden`,
`internal/agent/testdata/render/all-kinds.md.golden` (new).

**Do:** `type Format string` (`FormatJSON`, `FormatText`, `FormatMarkdown`),
`func Render(w io.Writer, events []Event, f Format) error`,
`func ParseFormat(s string) (Format, error)`. Unknown kinds render as
`[seq] HH:MM:SS <kind>` plus the payload's first string field; a v0 line
renders like a v1 line.

**Acceptance:** golden text and markdown for a file with every kind, a v0
line and an unknown kind; `ParseFormat("yaml")` is an error naming the
three formats.

**Verify:**
```
go test -p 2 ./internal/agent/ -run 'Render|ParseFormat'
make lint
```

## A4. `ws machine logs` flags and `--follow` (medium)

**Design:** §3.5, §8.2. **Depends on:** A3. **Files:**
`internal/cli/machine_logs.go`, `internal/cli/machine_logs_test.go`,
`internal/cli/guides/ws-machine-logs.md`, `docs/tools/ws-machine.md`.

**Do:** `--format json|text|markdown` (default json; text and markdown put
the rendering in the existing `text` field), `--kinds a,b`, `--since SEQ`
(events with `seq` > SEQ), `--follow` and `--follow-timeout DUR` (default
10m, max 60m): one JSON object per line (`{"event":{…}}` or
`{"text":"…"}`), last line `{"end":"finished"|"timeout"}`; polls the file
every 500 ms and the child's state every 5 s. Only for `ws` runner and
headless children (`--follow` on a `--bg` child is `usage`).

**Acceptance:** `--follow` ends with `finished` when the fake child records
a result and with `timeout` at `--follow-timeout`; `--since` skips seen
events; `--kinds` filters; the default output is today's plus `v`/`seq`.

**Verify:**
```
go test -p 2 ./internal/cli/ -run 'MachineLogs|LLM'
make lint
```

## A5. `ws machine search` (small)

**Design:** §3.5, §8.2. **Depends on:** A1. **Files:**
`internal/cli/machine_search.go` (new), `internal/cli/machine_search_test.go`
(new), `internal/cli/machine.go` (register `search`),
`internal/cli/guides/ws-machine-search.md` (new), `docs/tools/ws-machine.md`.

**Do:** `ws machine search <REGEXP> [--child ID]... [--kinds K,K] [--limit N]`
over the transcripts of the caller and its descendants, removed ones
included (`removedRunnerLog`'s lookup); line limit 64 KiB; at most 256 MiB
read per call (then `"more": true` and a warning); `--limit` default 50,
max 500. Output `{"hits":[{"id","seq","time","kind","snippet"}],"more":bool,"warnings":[]}`;
`snippet` is 160 characters around the first match; a bad regexp is `usage`.

**Acceptance:** never returns a sibling's or another tree's hit
(security check 1); the byte budget stops a read and sets `more`.

**Verify:**
```
go test -p 2 ./internal/cli/ -run 'MachineSearch|LLM'
make lint
```

## A6. Result schema: compile, validate, store (small)

**Design:** §5.3. **Files:** `internal/machine/schema.go` (new),
`internal/machine/schema_test.go` (new), `internal/machine/result.go`,
`internal/machine/store.go`, `internal/machine/store_test.go`.

**Do:** `CompileSchema` and `ValidateData` as in design §5.3, using
`github.com/santhosh-tekuri/jsonschema/v6` (already in `go.mod`): draft
2020-12, a loader that refuses any `$ref` not starting with `#`
(`schema_invalid`), 64 KiB max. `Spawn.ResultSchema`, `Result.Data`,
`Result.SchemaSHA256`, `WriteSchema`, `ReadSchema`, `WriteResultData`
(`result-schema.json` and `result.json`, 0600).

**Acceptance:** a remote `$ref` is refused; an oversize schema is refused;
`ValidateData` returns ≤ 20 `{path, message}` errors; files are 0600.

**Verify:**
```
go test -p 2 ./internal/machine/ -run 'Schema|Result|Store'
make lint
```

## A7. `--result-schema` on spawn, role `result_schema` (small)

**Design:** §5.2 steps 1-2. **Depends on:** A6. **Files:**
`internal/config/runner.go`, `internal/config/runner_test.go`,
`internal/cli/machine.go` (spawn flag and prompt line),
`internal/cli/machine_spawn_test.go` (or the existing spawn test file),
`internal/cli/guides/ws-machine-spawn.md`, `docs/tools/ws-machine.md`.

**Do:** `ws machine spawn --result-schema PATH|-` and role `result_schema`
(a path relative to the roles dir, or a string starting with `{`): compile,
write `result-schema.json` and its sha256 in `spawn.toml`, append the
prompt line of §5.2 step 2. Works for `--bg`, `ws` and headless children.

**Acceptance:** an invalid or remote-`$ref` schema fails the spawn before
anything starts; a role with `result_schema` applies it; no schema, no
change.

**Verify:**
```
go test -p 2 ./internal/config/ ./internal/cli/ -run 'Spawn|Role|Schema|LLM'
make lint
```

## A8. `ws machine result --data/--schema`, `wait`/`children` data (medium)

**Design:** §5.2 steps 3-6. **Depends on:** A1, A6. **Files:**
`internal/cli/machine_result.go`, `internal/cli/machine_result_test.go`,
`internal/cli/machine_wait.go` (`resultInfo`),
`internal/cli/machine_wait_test.go`, `internal/cli/guides/ws-machine-result.md`,
`docs/tools/ws-machine.md`.

**Do:** `ws machine result <VERDICT> --file F [--data PATH|-] [--schema]`:
`--schema` prints `{"schema": …|null}` and records nothing; with a schema,
missing or invalid `--data` is exit 2 `result_invalid` with
`details.errors` (≤ 20); `properties.verdict` present and data `verdict`
different is `result_mismatch`; data > 256 KiB is `message_too_large`;
without a schema `--data` must be valid JSON. `resultInfo` adds `data`
(inline ≤ 16 KiB) and `data_file`. When the caller has a transcript,
append a `structured_result` event.

**Acceptance:** the four outcomes (valid, invalid with errors, mismatch,
too large); inline vs file data at the 16 KiB boundary; a child without a
schema behaves as today; nothing recorded on failure.

**Verify:**
```
go test -p 2 ./internal/cli/ ./internal/machine/ -run 'Result|Wait|Children|LLM'
make lint
```

---

# PR-B: `feat/agent-comms-2` (base `feat/agent-comms-1`)

## B1. `internal/mail`: message, ids, `FileStore` (medium)

**Design:** §4.1-4.4, §4.8. **Files (all new):** `internal/mail/message.go`,
`internal/mail/message_test.go`, `internal/mail/id.go`,
`internal/mail/id_test.go`, `internal/mail/store.go`,
`internal/mail/store_test.go`, `internal/mail/interfaces.go`,
`internal/mail/moq_test.go`, `docs/state.md` (the `mail/` directory).

**Do:**
1. Types of §4.1 and §4.4: `Kind`, `State`, `Party`, `Message`, `Receipt`,
   `Entry`, `Query`, `Store`, `FileStore`, errors `ErrDuplicate`,
   `ErrNoMessage`, `ErrTooLarge`, `ErrRateLimited` (typed `RateLimitError`
   with `RetryAfter`), `ErrTooManyOpen`, `ErrFull`, `ErrAlreadyAnswered`.
2. `id.go`: `NewID(now time.Time, rnd io.Reader) (string, error)` (`m-` +
   26 Crockford base32: 48-bit ms, 80 random bits) and `UUIDFor(id string)
   string` (RFC 9562 version 8 from SHA-256 of the id).
3. `FileStore` over `state/<root>/mail/log.jsonl` with
   `internal/lockfile`; dirs 0700, file 0600; `Append` fsyncs before
   unlocking; a line that fails to parse is skipped and counted
   (`Warnings() []string`), never fatal; receipts fold onto messages.

**Acceptance:** two processes appending 500 messages each (via
`internal/exectest`) give 1000 distinct ids and gapless seqs; folding
`written` then `delivered` then `read` gives `read`; a duplicate
idempotency key returns the stored message with `ErrDuplicate`; ids sort
by time and are unique across 10 000; the uuid is stable per id.

**Verify:**
```
go test -race -p 2 ./internal/mail/
make lint
```

## B2. `internal/mail`: limits and framing (small)

**Design:** §4.6, §4.7. **Depends on:** B1. **Files (new):**
`internal/mail/limits.go`, `internal/mail/limits_test.go`,
`internal/mail/frame.go`, `internal/mail/frame_test.go`.

**Do:**
1. `limits.go`: every row of design §4.7 as constants and
   `check(m *Message, log []Entry, now time.Time) error`, called by
   `FileStore.Append` (security check 4: the store enforces them).
2. `frame.go`:
   ```go
   // Frame is the user-turn text for m delivered to a recipient whose
   // relation to the sender is rel ("parent", "ancestor", "child", "person", "ws").
   func Frame(m *Message, rel string) (string, error) // ≤ 40 KiB, body cut with a pointer when longer
   func Notice(about string, ids []string, text string) string
   ```
   Attribute values must match `^[A-Za-z0-9._:-]{1,80}$` (else an error);
   `<ws-`/`</ws-` in any case → `&lt;ws-`/`&lt;/ws-`.

**Acceptance:** each §4.7 limit has a test (body 32 KiB, data 64 KiB,
subject, options, 30/min and 300/h with `RetryAfter`, 5 open questions,
50 000 messages or 64 MiB); the C10 body frames to exactly one opening and
one closing tag; an attribute with a space or quote is refused.

**Verify:**
```
go test -race -p 2 ./internal/mail/
make lint
```

## B3. Verbs `send`, `ask`, `reply`, `inbox` (large)

**Design:** §4.5, §8.1. **Depends on:** B2. **Files:**
`internal/cli/machine_mail.go` (new), `internal/cli/machine_mail_test.go`
(new), `internal/cli/machine.go` (register), `internal/cli/app.go` (wire
`mail.NewFileStore`), `internal/cli/interfaces.go` (a `mailStore` consumer
interface), `internal/cli/errors.go` (codes).

**Do (part 1, split point after step 3):**
1. `send`, `ask`, `reply`, `inbox` with the flags, defaults, JSON and
   errors of §8.1; targets per §4.5 (`parent` resolves to the caller's
   parent; ancestors and descendants from the workspace list; remote ones
   from the ledger are accepted and stored with `to.environment`, their
   delivery is B13's); `WS_AGENT_WORKSPACE` mismatch is `caller_mismatch`.
2. `ask --wait DUR` polls the store every 1 s for an `answer` with
   `reply_to`; `inbox --wait DUR` for any new message; both cap DUR (§4.7).
   Pull reads write `delivered` and (unless `--no-mark-read`) `read`
   receipts.
3. After storing a message to a local `claude-headless` workspace, call
   the daemon's `deliver` route if B9 has landed; until then nothing (the
   client method may return `ErrUnsupported`; ignore it).

**Do (part 2):**
4. `reply` idempotent by `reply_to` (`already_answered`), `--allow/--deny`
   only for an `approval_request` (`not_a_question`), `--idempotency-key`
   no-op with `"duplicate": true`, `inbox --child` limited to descendants.

**Acceptance:** a sibling target is `not_in_tree`; a second reply is
`already_answered`; `caller_mismatch` when the env names another
workspace; the 6th open question is `too_many_open`; a `reply` to a
question addressed to someone else is refused; JSON shapes match §8.1.

**Verify:**
```
go test -p 2 ./internal/cli/ -run 'MachineMail|LLM'
make lint
```

## B4. `ws message` for people, `person_only`, strict deny rule (small)

**Design:** §4.5, §8.3. **Depends on:** B3. **Files:**
`internal/cli/message.go` (new), `internal/cli/message_test.go` (new),
`internal/cli/app.go` (register), `internal/claudehost/settings.go`
(`DefaultDeny` gains `Bash(ws message *)`), `internal/claudehost/settings_test.go`,
`internal/claudehost/policy_test.go` (the settings verification test, if it
lists the deny rules).

**Do:** `ws message send|list|reply` per §8.3, `from` is
`{"kind":"person"}`; refused with `person_only` inside a workspace that
has an agent session or with `WS_AGENT_WORKSPACE` set; the strict deny
list adds `Bash(ws message *)`.

**Acceptance:** in an agent workspace every subcommand is `person_only`;
outside one, a message to any local workspace is stored with a person
`from`; a strict settings file contains the new deny rule and
`VerifySettings` still passes.

**Verify:**
```
go test -p 2 ./internal/cli/ -run 'Message|LLM'
go test -p 2 ./internal/claudehost/ -run 'Settings|Policy'
make lint
```

## B5. `wait` and `children` messages, unread hint, `result` message (medium)

**Design:** §6.3, §6.4, §4.2 (`result`). **Depends on:** B3, A8. **Files:**
`internal/cli/machine_wait.go`, `internal/cli/machine_wait_test.go`,
`internal/cli/machine_result.go`, `internal/cli/machine_result_test.go`,
`internal/cli/mail_hint.go` (new), `internal/cli/mail_hint_test.go` (new),
`internal/cli/machine_children.go` (or where `children` items are built).

**Do:**
1. `ws machine wait`: an open question or approval request to the caller
   from a target or its descendants returns the wait (`input` or
   `approval`, `blocked`, `messages[]`, item error `child_input`,
   `--ignore-questions`); a recorded verdict still wins; `children` items
   get `messages` too. The messages carry subject and options only, as
   JSON in the caller's tool output (security check 2).
2. The unread hint of §6.4 appended to `a.warned` by every `ws machine`
   command except `send`, `ask`, `reply`, `inbox` (`App.warnings()` in
   `internal/cli/cache.go` already joins `a.warned`).
3. `ws machine result` appends a `result` message (`data`: verdict,
   outcome, report path, structured data or its file) to the parent.

**Acceptance:** a child's `ask parent` makes the parent's `wait` return
`input` with the message; other items stay `pending`; `--ignore-questions`
restores today's behaviour; the hint shows in `children` and not in
`inbox`; a verdict wins over an open question.

**Verify:**
```
go test -p 2 ./internal/cli/ -run 'MachineWait|MachineResult|Children|Hint|LLM'
make lint
```

## B6. Guides and `docs/tools` pages (small)

**Design:** §8.5. **Depends on:** B4, B5. **Files:**
`internal/cli/guides/ws-machine-send.md`, `ws-machine-ask.md`,
`ws-machine-reply.md`, `ws-machine-inbox.md`, `ws-message.md`,
`ws-message-send.md`, `ws-message-list.md`, `ws-message-reply.md` (new),
`internal/cli/guides/ws-machine.md`, `ws-machine-wait.md`, `ws-llm.md`
(the §8.5 text), `docs/tools/ws-machine.md`, `docs/tools/ws-message.md`
(new).

**Do:** write the guides and pages; the `ws llm` text says a message is
not the person and that a child's words come only from `ws machine inbox`.
Do **not** change the orchestration procedure text yet (B15).

**Acceptance:** `internal/cli/llm_test.go`'s "every command has a guide"
passes; `docs/tools/ws-machine.md` lists every new verb.

**Verify:**
```
go test -p 2 ./internal/cli/ -run 'LLM|Guide'
make lint
```

## B7. Bug fix, part 1: acknowledged delivery on the echo (medium)

**This is a bug fix that affects PR #174's code** (the send route and the
headless session it merged into this branch), not a new feature. Today
`handleSend` in `internal/daemon/server.go` answers
`deliverResponse{Delivered: true}` as soon as `loop.writeUser` has written
the line to `claude`'s stdin; a line the model has not yet taken is lost
when `claude` is stopped (SIGTERM) and `--resume` does not replay it
(C5), so the route reports a lost message as delivered. The ADR names the
route's changed behaviour; the PR body for PR-B must state that it fixes
a PR #174 bug.

**Design:** §6.2 "Acknowledged delivery", §4.8. **Depends on:** B2.
**Files:** `internal/claude/headless.go` (`--replay-user-messages`),
`internal/claude/headless_test.go`, `internal/claude/stream.go` (parse
`isReplay` and `uuid` on user lines), `internal/claude/stream_test.go`,
`internal/claudehost/session.go` (`writeUser` takes a uuid; the echo
handler), `internal/claudehost/session_test.go`,
`internal/claudehost/interfaces.go` (`mailbox`),
`internal/claudehost/moq_test.go` (regenerate), `internal/daemon/server.go`
(`handleSend`), `internal/daemon/server_test.go`,
`internal/daemon/client.go`, `internal/daemon/client_test.go`,
`internal/session/session.go` (`Message.ID/UUID`),
`internal/cli/runner_control.go`.

**Failing tests first** (write them, run them, see them fail on today's
code):
1. `claudehost` with the fake `claude`: write a line while the fake is
   mid-turn and **do not echo it**: the message is not `delivered`; today
   it is reported delivered.
2. The same line echoed with its uuid (`isReplay`): exactly one
   `delivered` receipt and one `message_in` event.
3. `daemon` server test: `POST /v1/runners/{id}/send` against a session
   that has not echoed answers `{"delivered": false, "state": "written"}`
   (status 200; the key stays); after the echo the stored message is
   `delivered`.
4. An echo with an unknown uuid is ignored (no receipt, one warning log).

**Do:** (1) `--replay-user-messages` in the headless argv; (2) `send`
stores a person `instruction` in the mailbox (B1) before writing, writes
the line with `uuid = mail.UUIDFor(id)`, adds a `written` receipt; (3) the
stream reader's `isReplay` echo with a known uuid writes `delivered` and
the `message_in` event (body ≤ 8 KiB, redacted); (4) the send route
reports the state truthfully; (5) run `make e2e-claude` against 2.1.339
and note the minimum version for `--replay-user-messages` as UNVERIFIED if
2.1.337 can't be installed offline.

**Acceptance:** the four tests pass; a message mid-turn is acknowledged
once (C1, C3); `ws continue` (which uses the route) still works against
the fake; no status.json field was added.

**Verify:**
```
go test -p 2 ./internal/claude/ ./internal/claudehost/ ./internal/daemon/ ./internal/session/
make build fakes && WS_E2E_CLAUDE=1 go test -tags e2e -p 1 -timeout 15m -run 'Headless' ./e2e/claude/
make lint
```

## B8. Bug fix, part 2: in-flight marker and exactly-once resend (medium)

**Same bug fix as B7 (affects PR #174's code).** **Design:** §6.2, §4.8,
constraints C2 and C5. **Depends on:** B7. **Files:**
`internal/claudehost/inflight.go` (`Message` field),
`internal/claudehost/inflight_test.go`, `internal/claudehost/session.go`
(echo that starts a turn, `Reconcile`), `internal/claudehost/session_test.go`,
`internal/claudehost/manager.go`, `internal/claudehost/manager_test.go`.

**Failing tests first:**
1. **Next turn started by a streamed message (C2):** the session is idle,
   a message is written, and the echo starts a turn: `inflight.json`
   holds `{"step", "since", "message": "m-…"}`. Today the marker has no
   message and a restart cannot tell which message started the turn.
2. **Lost on SIGTERM (C5):** a message written, not echoed, then a
   simulated daemon restart (`Reconcile`): the message is `queued` again
   and written **once** after the resume, with the same uuid. Today it is
   never resent.
3. **Exactly once:** the echo is in `stream.jsonl` but no receipt was
   recorded (crash between the two): after `Reconcile` it is `delivered`
   and **not** written again; a late second echo adds no receipt and no
   second `message_in`.
4. **Two unechoed messages** are resent in `seq` order, each once.

**Do:** `InFlight` gains `Message string \`json:"message,omitempty"\``
(still no message text); `writeUser` and the echo handler set it for a turn
a streamed message started and clear it at the `result`; `Reconcile`
returns `written` messages without an echo to `queued`, unless
`stream.jsonl` holds their uuid (then `delivered`); the resend reuses the
uuid.

**Acceptance:** the four tests pass; `ReadInFlight` of an old marker (no
`message`) still decodes; a daemon restart with an unacknowledged message
delivers it exactly once after resume (C9 path unchanged).

**Verify:**
```
go test -p 2 ./internal/claudehost/ ./internal/daemon/ -run 'InFlight|Reconcile|Resume|Deliver|Send'
make lint
```

## B9. Delivery loop: `deliver`, `interrupt`, `cancel`, framing, `WS_AGENT_WORKSPACE` (large)

**Design:** §6.2, §6.5, §4.8, §3.2. **Depends on:** B3, B8. **Files:**
`internal/claudehost/deliver.go` (new), `internal/claudehost/deliver_test.go`
(new), `internal/claudehost/session.go`, `internal/claudehost/manager.go`
(`Deliver`, `Interrupt`), `internal/claudehost/env.go`
(`WS_AGENT_WORKSPACE`), `internal/claudehost/env_test.go`,
`internal/daemon/server.go` (routes `deliver`, `interrupt`),
`internal/daemon/client.go`, `internal/daemon/supervisor.go`,
`internal/daemon/server_test.go`, `internal/session/session.go`
(`Interrupter`), `internal/session/claudeheadless.go`,
`internal/cli/headless_start.go` (the framing paragraph appended to the
instructions; pass the root), `internal/cli/runner_control.go`.

**Do (part 1, split point after step 3):**
1. `deliver.go`: the loop of §6.2: query `queued` to this workspace in seq
   order; frame with `mail.Frame`; write the line with the uuid; `written`
   receipt; hold while a cancel is in progress or the session is
   `stopping`. Triggers: `Open`, `Deliver`, after each `result`, the tick.
2. Daemon routes `POST /v1/runners/{id}/deliver` and
   `/interrupt` (§6.5); B3's `send`/`ask`/`reply` call `deliver`.
3. `WS_AGENT_WORKSPACE=<id>` in `claude`'s env (an id only, security check
   5).

**Do (part 2):**
4. `cancel`: hold, mark the sender's undelivered messages `cancelled`,
   `interrupt` control request, then write the framed cancel (C4).
5. The framing paragraph of §4.6 in the child's system prompt at its first
   start.

**Acceptance:** with the fake `claude`: a mid-turn message acknowledged
once (C1), a next-turn message with a marker (C2), a cancel dropping
undelivered messages and interrupting (C4), a held queue during a cancel;
a forged `<ws-message>` in a body arrives escaped.

**Verify:**
```
go test -p 2 ./internal/claudehost/ ./internal/daemon/ ./internal/session/ ./internal/cli/ -run 'Deliver|Cancel|Interrupt|Env|Headless|Frame'
GOOS=windows go vet ./internal/claudehost/ ./internal/daemon/ && GOOS=darwin go vet ./internal/claudehost/ ./internal/daemon/
make lint
```

## B10. Notices to an idle headless parent (small)

**Design:** §6.2 last bullet, decision 1. **Depends on:** B9. **Files:**
`internal/claudehost/notice.go` (new), `internal/claudehost/notice_test.go`
(new), `internal/claudehost/session.go` (the call site).

**Do:** when an up `question`, `approval_request` or `result` is stored
for a workspace whose session is claude-headless and `idle`, write one
`<ws-notice>` line (`mail.Notice`, wholly `ws`'s text: a count, a sender
workspace id, message ids), coalesced to at most one a minute; a `notice`
event.

**Acceptance:** the notice never contains a child's subject or body
(security check 2: a test with a hostile subject asserts the line has no
part of it); coalescing; no notice to a busy or `--bg` parent.

**Verify:**
```
go test -p 2 ./internal/claudehost/ -run 'Notice'
make lint
```

## B11. `claude_approver = "parent"` (medium)

**Design:** §6.2 `approval_request`, decision 3. **Depends on:** B9.
**Files:** `internal/config/runner.go` (role field, default `"person"`),
`internal/config/runner_test.go`, `internal/claudehost/approver.go` (new),
`internal/claudehost/approver_test.go` (new),
`internal/claudehost/session.go` (`onControl`),
`internal/cli/machine_mail.go` (`reply --allow/--deny` of an
`approval_request` calls `Approve`), `internal/cli/headless_start.go`.

**Do:** under the `ask` policy with `claude_approver = "parent"`, a
`can_use_tool` request that no deny rule settles becomes an
`approval_request` (`data`: tool, redacted input, `request_id`) to the
parent; the parent's `decision` calls the existing `Approve`; the `ask`
timeout (10 min) still denies. **Never over a deny rule:** a request the
deny list matches is denied without asking.

**Acceptance:** default role unchanged (the person approves); a denied
command is denied and no request is sent; an `allow` from the parent
approves once; a `decision` from a non-parent is refused; timeout denies.

**Verify:**
```
go test -p 2 ./internal/claudehost/ ./internal/config/ ./internal/cli/ -run 'Approver|Approval|Role|MachineMail'
make lint
```

## B12. e2e `comms_test.go` and the fake's rules (medium)

**Design:** §10. **Depends on:** B9, B10. **Files:**
`e2e/claude/comms_test.go` (new), `internal/fakeanthropic/testdata/default.yaml`
(rules `ASK:<text>` and `REPLY:<id> <text>`),
`internal/fakeanthropic/*_test.go`, `docs/design/agent-sessions/fake-anthropic.md`.

**Do:** the four scenarios of §10's e2e row with the real `claude` against
the fake API: a child asks and the parent's `wait` returns `input`, the
reply reaches the child as `<ws-message>`, the child finishes `PASS`; a
mid-turn instruction is acknowledged; a daemon restart with an
unacknowledged message delivers it once after resume; the C10 injection is
denied under `strict`.

**Acceptance:** `make e2e-claude`'s comms tests pass; no credential is
used.

**Verify:**
```
make build fakes && WS_E2E_CLAUDE=1 go test -tags e2e -p 1 -timeout 15m -run 'Comms' ./e2e/claude/
go test -p 2 ./internal/fakeanthropic/
make lint
```

## B13. Remote environments (`mail.append`, `scope.mail`) (medium)

**Design:** §4.4 (remote), §6.1 "remote". **Depends on:** B3. **Files:**
`internal/envproto/payloads.go` (`Protocol = 6`, `ProtocolMail = 6`),
`internal/envproto/ops.go` (`OpMailAppend = "mail.append"`, controller →
agent, Since 6, 30 s; `MailAppendArgs`), `internal/envproto/scope.go`
(`OpScopeMail = "scope.mail"`, up, 30 s), `internal/envproto/*_test.go`,
`internal/environment/controller.go`, `internal/environment/scope.go`,
`internal/environment/*_test.go`, `internal/cli/env_agent_ops.go`,
`internal/cli/machine_mail.go` (remote send and retry),
`internal/cli/machine_mail_test.go`.

**Do:** `mail.append` (args `root`, `message`) appends on the agent
machine after checking the target workspace is there and its ancestors
include the caller; `scope.mail` appends on the controller after the same
check in reverse (security check 1 across machines). A peer at `Protocol`
< 6 answers `unsupported`; the message stays `queued` with a warning.
Messages `queued` to or from another environment are retried by each
`ws machine` call of the sender (at most 5 per call). A message going down is
also retried by the controller's sweep (at most 5 per sweep), and one going up
by the environment agent's loop tick (at most 5 per pass). Only a child's own
parent may send down to it.

**Acceptance:** a controller-to-agent and an agent-to-controller message
round-trip in the in-memory pair; a message naming a workspace outside the
caller's tree is refused on both sides; a protocol-5 peer leaves the
message `queued` with a warning.

**Verify:**
```
go test -p 2 ./internal/envproto/ ./internal/environment/ ./internal/cli/ -run 'Mail|Scope|Protocol'
make lint
```

## B14. The `ws` runner's inbox (small)

**Design:** §6.1 "ws runner". **Depends on:** B3. **Files:**
`internal/agent/agent.go` (`Config.Inbox`), `internal/agent/agent_test.go`,
`internal/runner/setup.go`, `internal/runner/exec.go`,
`internal/runner/exec_test.go`.

**Do:** `agent.Config.Inbox func(ctx context.Context) ([]string, error)`:
the runner calls it before each model request and appends each returned
frame as a user message; its `Inbox` reads `queued` messages to the
workspace, frames them (`mail.Frame`), records `delivered` and a
`message_in` event.

**Acceptance:** a `ws` runner child in `e2e/runner` (fake-ollama) gets a
message between steps and its transcript shows `message_in`; an empty
inbox changes nothing.

**Verify:**
```
go test -p 2 ./internal/agent/ ./internal/runner/ -run 'Inbox|Runner'
make build fakes && go test -tags e2e -p 1 -timeout 10m ./e2e/runner/
make lint
```

## B15. D5, the very last task: `--bg` children without `SendMessage` (small)

**Design:** decision 5. **Depends on:** **all of B1-B14 merged into the
branch and passing**, in particular that `ws machine send` works end to
end (B12 green). Do not start it earlier: until the mailbox works, the
orchestration procedure has no other way to wake a nested orchestrator.
**Files:** `internal/claude/start.go` (`StartOptions` gains
`DisallowedTools []string`; argv gets `--disallowedTools
SendMessage,ListAgents`), `internal/claude/start_test.go`,
`internal/cli/machine.go` (the `--bg` spawn path) and the file where roles
are read (`internal/config/runner.go`, an opt-in `claude_send_message =
true` that keeps the tools), `internal/cli/guides/ws-machine.md`,
`internal/cli/guides/ws-llm.md`, `docs/tools/ws-machine.md`.

**Do:** `--bg` children start with `--disallowedTools SendMessage,ListAgents`
unless the role opts in; the orchestration procedure text **in this
repo's guides** says `ws machine send` where it said `SendMessage` to wake
a nested orchestrator. The Outline handbook page "Procedure: multi-agent
feature build" is not in this repo: the PR body lists it for the owner to
update, and the report records that it was not changed.

**Acceptance:** the `--bg` argv contains the flag by default and not with
the opt-in; headless argv is unchanged (it already has it off, C11); a
grep of `internal/cli/guides` for `SendMessage` finds none except the line
saying why it is disabled.

**Verify:**
```
go test -p 2 ./internal/claude/ ./internal/config/ ./internal/cli/ -run 'Start|Role|LLM|Spawn'
grep -rn "SendMessage" internal/cli/guides docs/tools
make lint
```

---

# PR-C: `feat/agent-comms-3` (base `feat/agent-comms-2`)

`ws machine logs --follow` (the CLI live view) is already in PR-A (A4).
There is no hand-off, no `ws attach --takeover`, no PTY work and no
ConPTY work in this PR.

## C1. `ws attach` message for headless and `ws` runner agents (small)

**Design:** §7.2, §8.4. **Depends on:** B3. **Files:**
`internal/cli/attach.go`, `internal/cli/attach_test.go`,
`internal/cli/guides/ws-attach.md`, `docs/tools/ws-attach.md`.

**Do:** for a workspace whose session runner is `claude-headless` or `ws`,
`ws attach` (local or `--env NAME`) prints the §7.2 text to stderr and
exits 2 (`usage`) without opening a terminal or calling `claude`; a `--bg`
agent keeps running `claude attach` as today. The text names the desktop's
Conversation tab, `ws machine logs <id> --follow --format text`,
`ws message send <id>` for a person and `ws machine send` for an agent.

**Acceptance:** headless and `ws` runner (local and `--env`) print the
text and exit 2; `--bg` is unchanged; no `claude` process starts; the
guide and `docs/tools/ws-attach.md` match.

**Verify:**
```
go test -p 2 ./internal/cli/ -run 'Attach|LLM'
GOOS=windows go vet ./internal/cli/ && GOOS=darwin go vet ./internal/cli/
make lint
```

## C2. Desktop, Rust side (medium)

**Design:** §7.3 (Rust rows), §3.6. **Depends on:** B4. **Files:**
`desktop/src-tauri/src/transcript.rs`, `desktop/src-tauri/src/mail.rs`
(new), `desktop/src-tauri/src/lib.rs` (register commands),
`desktop/src-tauri/src/tray/attention.rs`,
`desktop/src-tauri/src/stats/ingest.rs`, `desktop/src-tauri/src/citations.rs`,
`desktop/src-tauri/src/wiki_citations.rs`, and their `#[cfg(test)]`
modules. (`pty.rs` does not change.)

**Do:**
1. `transcript.rs`: `Item::Message { id, at, direction, from, kind, text }`;
   map `message_in`, `message_out`, `notice` (as `Notice`),
   `structured_result` (as `Notice` "Result: <verdict>"), skip `usage`;
   unknown kinds as `Notice` with the kind.
2. `mail.rs`: `#[tauri::command] mail_send(workspace_id, environment, kind, text, reply_to)`,
   `mail_list(workspace_id, environment, open_only)`,
   `mail_reply(id, text, allow: Option<bool>)` running `ws message … --json`
   through `Runner`, validating ids (`m-` + 26 base32) and kinds first.
3. `attention.rs`: open `question`/`approval_request` to the person, and
   questions open > 10 min, raise attention (one notification per id).
4. `stats/ingest.rs`: runner transcripts' `usage` events count per model.
5. Citations: `message_in` from the person counts as a user message; from
   an agent, not.

**Acceptance:** unit tests for each mapping and each argument check (bad
id, bad kind, a flag-looking id are `bad_args`); both cargo feature sets
pass.

**Verify:**
```
cd desktop/src-tauri && cargo test && cargo clippy --all-targets -- -D warnings
cd desktop/src-tauri && cargo test --no-default-features --features online && cargo clippy --no-default-features --features online --all-targets -- -D warnings
```

## C3. Desktop TypeScript: `api.ts`, `mailSlice`, `MessageComposer` (medium)

**Design:** §7.2, §7.3. **Depends on:** C2. **Files:** `desktop/src/api.ts`,
`desktop/src/api.test.ts`, `desktop/src/features/mail/mailSlice.ts` (new),
`mailSlice.test.ts` (new), `desktop/src/features/mail/MessageComposer.tsx`
(new), `MessageComposer.test.tsx` (new), `MessageComposer.module.css`
(new), `desktop/src/store.ts` (register the slice).

**Do:** `MailMessage` (fields of §8.1's inbox item, camelCase),
`Entry.openMessages: number`, `mailSend`, `mailList`, `mailReply`
invoking C2's commands; `mailSlice` with per-workspace messages and
send/reply thunks (errors as toasts, the existing pattern);
`MessageComposer` wraps `ReplyBox`'s attachment and citation pieces and
sends a person `instruction` (Enter sends, Shift+Enter newline, a kind
menu: instruction, question, note, cancel with a confirm).

**Acceptance:** vitest for the slice and the composer (send, cancel
confirm, an error toast); `npm run typecheck`.

**Verify (Node 22.12+ needed; see the environment limits):**
```
cd desktop && npm ci && npm run typecheck && npm test -- --maxWorkers=2 --testTimeout=60000
```

## C4. Desktop TypeScript: conversation rows, approval card, `EntryPane` (medium)

**Design:** §7.2, §7.3. **Depends on:** C3. **Files:**
`desktop/src/features/conversation/ConversationView.tsx`,
`ConversationView.test.tsx`, `rows.ts`, `rows.test.ts`,
`desktop/src/features/agents/EntryPane.tsx`, `EntryPane.test.tsx`.

**Do:** message rows with direction and sender; an approval card with
Allow and Deny when a pending approval is in the entry; the composer for
`claude-headless` and `ws` runner agents; `EntryPane`: replace
`headlessTerminalNote` with a pointer to the Conversation tab's message
box, and a badge with `openMessages`. No terminal and no takeover action.

**Acceptance:** vitest for the rows, the card and the pane; no layout
change for `--bg` agents; no reference to `takeover` anywhere in
`desktop/`. Screenshots are the orchestrator's screenshot child's job.

**Verify (Node 22.12+ needed):**
```
cd desktop && npm ci && npm run typecheck && npm test -- --maxWorkers=2 --testTimeout=60000
grep -rni "takeover" desktop/src desktop/src-tauri/src
```
