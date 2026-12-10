# agent-comms: tasks

Design: [design.md](design.md). ADR: [0096](../../adrs/0096-agent-comms.md).
**Every task: read [constraints.md](constraints.md) first** (C1 to C11),
and the design sections it names.

> ## STATUS (2026-12-08): A1-A8, B1-B15 and C1-C4 are DONE, and are being reworked
>
> PR-A, PR-B and PR-C are **built and merged** into `feat/agent-comms-1`,
> `feat/agent-comms-2` and `feat/agent-comms-3` (head `f2cc43c1`). Their
> sections below stay as history, each marked **DONE**. The owner then
> decided that **the daemon owns the mailbox** (ADR 0096 D1, design
> decision 6, issue #179 for the later database). The new tasks
> **R1 to R14** at the end of this file rework the built code:
> PR-B rework **R1-R11 on `feat/agent-comms-2`**, PR-C rework
> **R12-R14 on `feat/agent-comms-3`**. Read "Rework" below before any R task.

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

**Status: every task above (A1 to C4) is DONE** (built and merged on the three branches); the rework tasks R1 to R14 are at the end of this file.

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
7. **One writer (rework).** No `flock`, no `lockfile` import and no
   `os.OpenFile` of `log.jsonl` anywhere but the store the daemon builds;
   `grep -rn "NewFileStore" internal cmd` (non-test) finds only the
   daemon's wiring; the desktop never names `mail/log.jsonl`.
8. **Identity (rework).** `from` is never taken from a request (a request
   with one is `usage`); a bound caller's claim is checked against the
   session the daemon started; an unbound caller cannot claim a
   daemon-held workspace; no request carries a `root`. Try the attacks of
   design §4.10 (impersonate the parent, read another tree, forged
   `ws-message` frames, oversized bodies, rate and open-question limits,
   double-fork escape) and say which you ran.
9. **Daemon down (rework).** Every verb fails with `daemon_unavailable`
   and the hint; nothing is written to a file instead; a restart mid-send
   stores the message once.
10. **Honest wording.** No doc, guide or error says the mailbox isolates
    same-user processes; the limit of §4.10 is stated where identity is
    described.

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

# PR-A: `feat/agent-comms-1` (base `design/agent-comms`) — DONE, built and merged

## A1. Kinds, `Event` `V`/`Seq`, caps, `NextSeq` (small) — DONE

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

## A2. `claudehost` event writer and `usage` events (medium) — DONE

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

## A3. `Render` text, markdown, json (small) — DONE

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

## A4. `ws machine logs` flags and `--follow` (medium) — DONE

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

## A5. `ws machine search` (small) — DONE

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

## A6. Result schema: compile, validate, store (small) — DONE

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

## A7. `--result-schema` on spawn, role `result_schema` (small) — DONE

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

## A8. `ws machine result --data/--schema`, `wait`/`children` data (medium) — DONE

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

# PR-B: `feat/agent-comms-2` (base `feat/agent-comms-1`) — DONE, built and merged; B1-B3, B5, B7-B9, B13, B14 are partly replaced by R1-R9 (table in "Rework")

## B1. `internal/mail`: message, ids, `FileStore` (medium) — DONE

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

## B2. `internal/mail`: limits and framing (small) — DONE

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

## B3. Verbs `send`, `ask`, `reply`, `inbox` (large) — DONE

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

## B4. `ws message` for people, `person_only`, strict deny rule (small) — DONE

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

## B5. `wait` and `children` messages, unread hint, `result` message (medium) — DONE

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

## B6. Guides and `docs/tools` pages (small) — DONE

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

## B7. Bug fix, part 1: acknowledged delivery on the echo (medium) — DONE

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

## B8. Bug fix, part 2: in-flight marker and exactly-once resend (medium) — DONE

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

## B9. Delivery loop: `deliver`, `interrupt`, `cancel`, framing, `WS_AGENT_WORKSPACE` (large) — DONE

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

## B10. Notices to an idle headless parent (small) — DONE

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

## B11. `claude_approver = "parent"` (medium) — DONE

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

## B12. e2e `comms_test.go` and the fake's rules (medium) — DONE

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

## B13. Remote environments (`mail.append`, `scope.mail`) (medium) — DONE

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

## B14. The `ws` runner's inbox (small) — DONE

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

## B15. D5, the very last task: `--bg` children without `SendMessage` (small) — DONE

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

# PR-C: `feat/agent-comms-3` (base `feat/agent-comms-2`) — DONE, built and merged; C2's `mail.rs` stays (see R13)

`ws machine logs --follow` (the CLI live view) is already in PR-A (A4).
There is no hand-off, no `ws attach --takeover`, no PTY work and no
ConPTY work in this PR.

## C1. `ws attach` message for headless and `ws` runner agents (small) — DONE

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

## C2. Desktop, Rust side (medium) — DONE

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

## C3. Desktop TypeScript: `api.ts`, `mailSlice`, `MessageComposer` (medium) — DONE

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

## C4. Desktop TypeScript: conversation rows, approval card, `EntryPane` (medium) — DONE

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

---

# Rework: the daemon owns the mailbox (R1 to R14)

**Owner decision, 2026-12-08** (ADR 0096 D1, D2, D4; design decision 6 and
§4.4, §4.9 to §4.11): the `ws` daemon is the single writer of the mailbox,
the JSONL file stays as its backing behind `mail.Store`, no `flock`, the
CLI verbs become thin clients, delivery to headless children happens in the
daemon itself, and the database is later (issue #179). **Design:**
[§4.9 the service API](design.md), [§4.10 identity and scope](design.md),
[§4.11 daemon down](design.md).

**Branches.** PR-B rework **R1-R11 go on `feat/agent-comms-2`**, PR-C
rework **R12-R14 go on `feat/agent-comms-3`**. First merge
`design/agent-comms` forward (`git merge`, never rebase) into
`feat/agent-comms-1`, then `-2`, then `-3`; each R task is a branch cut from
the current `feat/agent-comms-2` (or `-3`) and merged back into it.
**R1-R8 are one series:** after R1 the store can run lock-free for the
daemon while the CLI still uses the lock, and the branch is only
consistent again at R6 and clean at R8, so **do not merge PR-B while R1-R8
are partly done**. Keep every commit green.

## Dependency graph and table

```
R1 → R2 → R3 → R4 → R5
              R4 → R6
         R3, R4 → R7
    R4, R6, R7 → R8
         R4, R5 → R9
      R5 … R9 → R10
             R6 → R11
PR-C:  R4, R6 → R12 → R13 → R14
```

| Task | Branch | Depends on | Size | Parallel with |
|---|---|---|---|---|
| R1 `mail.Store` single writer (mutex, in-memory view, torn-line recovery) | -2 | - | medium | - |
| R2 `mailapi` types and `mailsvc` write path (Send, Ask, Reply, Cancel, AppendRemote) | -2 | R1 | large (split point marked) | - |
| R3 `mailsvc` read path and wake-ups (Inbox, Wait, Receipt, Watch) | -2 | R2 | medium | - |
| R4 daemon routes `POST /v1/mail/*`, `daemon.Client` methods, wiring, bounds | -2 | R3 | medium | - |
| R5 caller identity: peer pid binding, scope enforcement, impersonation tests | -2 | R4 | large (split point marked) | R6, R7 |
| R6 verbs and `ws message` as clients, `daemon_unavailable`, retry by key | -2 | R4 | large (split point marked) | R5, R7 |
| R7 delivery to headless children in the daemon, simplified | -2 | R3, R4 | medium | R5, R6 |
| R8 remove `flock` and every direct file access; lint rule | -2 | R4, R6, R7 | medium | R9 |
| R9 remote environments onto the service | -2 | R4, R5 | medium | R8 |
| R10 e2e through a real private daemon | -2 | R5-R9 | medium | R11 |
| R11 guides, `docs/tools`, `docs/state.md` | -2 | R6 | small | R10 |
| R12 `ws message watch` and `logs --follow` mail rows | -3 | R4, R6 | small | - |
| R13 desktop Rust: `mail_watch`, attention, no-file test | -3 | R12 | medium | - |
| R14 desktop TypeScript: live view from watch events | -3 | R13 | medium | - |

## What is replaced of the built tasks

| Built task | Code (on `feat/agent-comms-3`, `f2cc43c1`) | Fate |
|---|---|---|
| B1 `FileStore` | `internal/mail/store.go`: `lockMailbox`, `lockfile.Shared` in `Query`, `lockfile.Exclusive`, `load` per call; `store_test.go`'s two-process `exectest` test and lock tests | **R1** adds the single-writer path; **R8** deletes the lock code and those tests. `message.go`, `id.go`, `Store`, `Entry`, `Query` stay |
| B2 limits and framing | `internal/mail/limits.go`, `frame.go`, `policy.go` | **kept**; called by the service inside the daemon (R2) |
| B3 verbs | `internal/cli/machine_mail.go` (`mailActor`, `resolveTarget`, `appendMail`, `checkAnswerable`, `replyMessage`, `waitAnswer`/`pullAnswer` 1 s polling, `markPulled`, `approveChild`), `machine_mail_remote.go` (`retryRemoteMail`, `pushRemoteMail`) | policy and checks **move** to `internal/mailsvc` (R2, R3); the CLI keeps flags, body reading, JSON shaping and becomes a client (R6); retries move to the daemon (R9) |
| B4 `ws message` | `internal/cli/message.go`, strict deny rule | **kept**; `person_only` also enforced by the daemon (R5); client only (R6) |
| B5 wait, hint, `result` message | `machine_wait.go`, `machine_result.go`, `mail_hint.go` read `a.stores.mail` | use `Mail.Inbox` (`count_only`) and `Mail.Send` (R6) |
| B7, B8 acknowledged delivery, marker, resend once | `internal/claudehost/session.go`, `inflight.go`, `manager.go`, `internal/daemon/server.go` `handleSend` | **kept, with their tests** (R7 must not weaken them); `handleSend` goes through the service |
| B9 delivery loop | `internal/claudehost/deliver.go` (tick reading the store), routes `deliver`/`interrupt`, `Client.DeliverRunner`/`InterruptRunner`, `runner_control.go` `Deliver`/`Interrupt`/`nudgeRunningDaemon` | the loop, framing, cancel and `WS_AGENT_WORKSPACE` **stay**; the routes, client methods and the CLI nudge are **deleted** and the tick becomes a 30 s safety read of the in-memory store (R7) |
| B10, B11 notices, approver | `notice.go`, `approver.go`, `approveChild` in the CLI | kept; the `reply --allow/--deny` decision is applied in the daemon (R7) |
| B13 remote | `internal/cli/env_agent_mail.go` (agent's own `FileStore`), `internal/environment/scope.go` `LocalMail`, `internal/envproto` | wire ops and protocol 6 **unchanged**; handlers call the daemon (R9) |
| B14 runner inbox | `internal/runner/inbox.go` over `mail.Store` built in `internal/cli/runner.go:195` | reads through the daemon client (R8) |
| B6, B12, B15 | guides, e2e, `--bg` flags | guides updated (R11), e2e extended (R10), B15 untouched |
| C1, C2, C3, C4 | `ws attach`, `mail.rs` (runs `ws message … --json`), TS | **kept**; `mail.rs` gains `mail_watch` (R13), TS reacts to it (R14) |

## Required tests (the reviewer checks each exists, ran failing first, and survives mutation)

| Behaviour | Task |
|---|---|
| concurrent writers through the daemon, no lost, duplicate or torn line (64 goroutines in R1; 8 `ws machine send` processes in R10) | R1, R4, R10 |
| daemon-down errors: every verb `daemon_unavailable` with the hint and no file written | R6, R10 |
| scope enforcement: sibling, cousin, other tree, `child` and `from` outside the tree | R2, R5, R10 |
| impersonation attempt denied (claim of the parent, `WS_AGENT_WORKSPACE`, `cd`, double-fork escape, person from a bound child) | R5, R10 |
| restart: unacknowledged messages resent exactly once | R7, R10 |
| daemon restart mid-send: the message is stored once (retry by idempotency key) | R6, R10 |
| forged `ws-message` frame arrives escaped; oversized body and data refused; rate and open-question limits through the socket | R2, R5, R10 |
| no flock and no direct file access remain | R8 |

## Rework rules (in addition to "Rules for every implementer")

- Each R task names its failing tests first; write them, see them fail for
  the right reason, then change the code. For the "remove" tasks (R7, R8)
  the failing test is the one that asserts the removal (route gone, import
  gone, no file written).
- **Mutation line** as before; for R5 mutate the claim check, the
  bound-session lookup and each limit constant.
- Go standards as in the handbook; wire types in `internal/mailapi` use
  `encoding/json/v2` with strict decoding of requests (unknown field is
  `usage`).
- `GOOS=windows go vet` and `GOOS=darwin go vet` for every package that
  gains platform files (R5).
- Never run `ws daemon …` against the shared daemon; tests start private
  daemons in temp dirs (`internal/daemon` test helpers, `e2e/claude`).

## R1. `mail.Store` single writer (medium)

**Design:** §4.4. **Depends on:** none. **Files:** `internal/mail/store.go`,
`internal/mail/store_test.go`, `internal/mail/store_singlewriter_test.go`
(new), `internal/mail/interfaces.go` (doc only), `docs/state.md` (the
`mail/` directory: daemon-owned, no lock file).

**Do:**
1. `NewFileStore(stateDir, clock, opts ...Option)` and `WithSingleWriter()`:
   with it the store keeps one in-process mutex per root and an in-memory
   folded view per root (loaded lazily at first use from `log.jsonl`),
   appends under the mutex, fsyncs before returning, and **takes no
   lockfile**. A torn last line (no trailing newline, or not JSON) is
   truncated off at load with a warning (`Warnings()`), never fatal.
2. Without the option the store behaves as built (flock) until R8 deletes
   that path.
3. `Query` reads the in-memory view: no file read per call.

**Failing tests first:** (a) 64 goroutines x 50 appends to one root, run
under `-race`: 3200 distinct ids, gapless seqs, `log.jsonl` has 3200
well-formed message lines and a reload gives the same folded view (fails:
there is no single-writer path); (b) a log whose last line is cut
mid-JSON loads, the line is gone from the file and a warning is recorded;
(c) `Query` after `Append` performs no `os.ReadFile` of the log (inject a
`readFile` hook that fails the test when called); (d) the mailbox
directory is 0700 and the log 0600; (e) idempotency key and limits still
hold under concurrency (30 per minute stops exactly at 30 with 64
goroutines).

**Acceptance:** the tests pass; the existing store tests still pass for the
default path.

**Verify:**
```
go test -race -p 2 ./internal/mail/
make lint
```

## R2. `mailapi` types and `mailsvc` write path (large)

**Design:** §4.1-4.2, §4.5, §4.7, §4.9. **Depends on:** R1. **Files (new
unless noted):** `internal/mailapi/mailapi.go`, `internal/mailapi/mailapi_test.go`,
`internal/mailsvc/service.go`, `send.go`, `ask.go`, `reply.go`, `cancel.go`,
`remote.go`, `tree.go`, `interfaces.go`, `moq_test.go`,
`internal/mailsvc/service_test.go`, `send_test.go`, `reply_test.go`,
`cancel_test.go`, `remote_test.go`.

**Do (part 1, split point after step 3):**
1. `mailapi`: the request and answer types of §4.9, strict JSON decode
   (`DisallowUnknownFields` semantics), `Caller`, `Sent`, `Entry` JSON as
   §8.1's items.
2. `mailsvc.Service` (`New(store mail.Store, tree Tree, notify Notifier,
   clock)`), `Identity`, `Tree`, `Notifier`, `Interrupter` consumer
   interfaces.
3. `Send`, `Ask`: resolve `to` (`parent`, ancestor, descendant) from
   `Tree`, kind/direction rules of §4.2 (`usage` for `instruction` or
   `cancel` up), **`from` taken from `Identity`**, limits via the store,
   idempotency key, `Notifier.Notify(recipient)` after a store.

**Do (part 2):**
4. `Reply` (answer or decision, idempotent by `reply_to`,
   `already_answered`, `not_a_question`, `--allow/--deny` only for an
   `approval_request`), `Cancel` (hold, drop the sender's undelivered
   messages, call `Interrupter`, store the `cancel`; the actual
   hold/interrupt/frame stays in `claudehost`, R7).
5. `AppendRemote` (the checks of `checkRemoteEnds`, `checkRemoteMail`,
   `checkReplyTo`, `checkOpenRequest` moved from `internal/cli/env_agent_mail.go`).
6. Move, do not copy: the logic of `resolveTarget`, `relationOf`,
   `checkAnswerable`, `replyMessage`, `linkReply`, `priorReply` from
   `internal/cli/machine_mail.go` (R6 deletes the originals).

**Failing tests first (against a moq `Store`, a fake `Tree`):**
- a request JSON containing `"from"` or any unknown field is rejected by
  `mailapi` decoding with a usage error;
- `Send` to a sibling or cousin is `not_in_tree`; to `parent` of a root is
  `no_parent`; an up `instruction` is `usage`;
- the stored message's `from` equals the `Identity`, whatever the body
  claims;
- a second `Reply` is `already_answered`; the same idempotency key returns
  the stored message with `duplicate: true`;
- the 6th open question is `too_many_open` (the store's limit surfaces as
  the error code);
- a forged `<ws-message …>` in body, subject and an option is stored raw
  and framed escaped (`mail.Frame` round trip);
- `Cancel` calls `Interrupter` once and `Notifier` for the recipient;
- `AppendRemote` refuses a sender or target outside the tree and a
  non-`ValidID` workspace.

**Acceptance:** tests pass; no HTTP and no file I/O in `mailsvc`.

**Verify:**
```
go test -race -p 2 ./internal/mailapi/ ./internal/mailsvc/ ./internal/mail/
make lint
```

## R3. `mailsvc` read path and wake-ups (medium)

**Design:** §4.3, §4.8, §6.3, §6.4. **Depends on:** R2. **Files:**
`internal/mailsvc/inbox.go`, `wait.go`, `receipt.go`, `watch.go`,
`notify.go` (a `mail.Store` decorator that broadcasts after `Append` and
`Receipt`), and their `_test.go`.

**Do:**
1. `Inbox`: filters of §4.9 (`from`, `child` descendants only, `kinds`,
   `open`, `all`, `id`, `thread`, `since_seq`, `limit`), `mark_read`
   writes `delivered` (pull runners) and `read` receipts, `count_only`
   returns `{unread, questions}`, `wait_ms` blocks until news. The root is
   derived from `Identity`; there is no `root` input.
2. `Wait` (`ask --wait`): blocks until the question has an answer or
   `wait_ms` (≤ 570000) passes; `entry: null, timed_out: true`.
3. `Receipt`: only the **recipient** may record `delivered`/`read`;
   monotonic (as the store's `advances`).
4. `Watch`: messages to or from `workspace` after `after_seq`, for the
   person (any workspace) or an ancestor (descendants only); `wait_ms` ≤
   30000.
5. The notifying store decorator wakes waiters (per-root broadcast
   channel), so no loop polls; the daemon gives **this** decorated store
   to delivery (R7).
6. Per-identity cap of 4 blocked long-polls (`rate_limited`).

**Failing tests first:** (a) `Wait` returns within 50 ms of the answer
being stored (no 1 s poll); (b) `Inbox` with `child` naming a sibling or
the caller's parent is `not_in_tree`; (c) a child cannot `Inbox` its
parent's other mail; (d) `Receipt` by a non-recipient is `not_in_tree`;
(e) `count_only` equals the length of the unread list; (f) a 5th
concurrent long-poll by one identity is refused; (g) a cancelled context
unblocks a waiter; (h) `Watch` by a child of another workspace is refused.

**Verify:**
```
go test -race -p 2 ./internal/mailsvc/
make lint
```

## R4. Daemon routes, `daemon.Client` methods, wiring, bounds (medium)

**Design:** §4.9. **Depends on:** R3. **Files:** `internal/daemon/mail.go`
(new), `internal/daemon/mail_test.go` (new), `internal/daemon/server.go`
(register `POST /v1/mail/{op}`, body limit), `internal/daemon/client.go`
(`MailSend` … `MailWatch`), `internal/daemon/client_test.go`,
`internal/daemon/interfaces.go` (`MailService` consumer interface, one
`go:generate` line), `internal/daemon/moq_test.go`, `internal/cli/daemon.go`
(build the single-writer `FileStore`, the `mailsvc.Service`, pass it to
`daemon.Serve`; replaces the store built at `daemon.go:98`).

**Do:** one handler per op in the style of `handleScope` and
`handleSend`: strict decode with `readBodyUpTo` (128 KiB for send/ask/reply/
remote, 16 KiB for the others), long-polls lift the body read deadline only
after the body is read and cap at their `wait_ms`, errors through the
existing envelope with the statuses of §4.9; `Client` methods use `do`;
`ErrNotRunning` is untouched.

**Failing tests first (private socket in a temp dir):** each route round
trips; a 129 KiB body is 413 `usage`-class `message_too_large`; a body with
an unknown field is 400 `usage`; **8 concurrent clients x 100 sends** give
800 stored messages, no duplicate seq, a valid log; a long-poll `wait`
returns when the answer is stored through another connection; a request
with `"from"` is refused; the client returns `ErrNotRunning` when nothing
listens. (Identity is faked as a fixed `Identity` here; R5 makes it real.)

**Verify:**
```
go test -race -p 2 ./internal/daemon/ ./internal/mailsvc/ ./internal/cli/ -run 'Mail|Daemon|Client|Serve'
GOOS=windows go vet ./internal/daemon/ && GOOS=darwin go vet ./internal/daemon/
make lint
```

## R5. Caller identity: pid binding, scope enforcement, impersonation tests (large)

**Design:** §4.10. **Depends on:** R4. **Files:** `internal/peerid/peerid.go`,
`peerid_linux.go`, `peerid_darwin.go`, `peerid_windows.go`,
`peerid_test.go` (new package: peer pid of a `net.Conn`, and
`Lookup(pid) (Proc{PID, PPID, PGID, SID, Start}, error)`),
`internal/daemon/identity.go`, `identity_test.go`, `identity_linux_test.go`
(new), `internal/daemon/server.go` (`ConnContext` records the peer pid per
connection; the existing `peerUID` stays), `internal/daemon/supervisor.go`
and `interfaces.go` (a `Sessions()` listing: workspace id, pid, process
group of each daemon-held headless `claude` and `ws` runner),
`internal/daemon/mail.go` (resolve `Identity` per request),
`internal/mailsvc/identity.go` if the rule table lives there.

**Do (part 1, split point after step 3):**
1. `peerid`: Linux `SO_PEERCRED` pid and `/proc/<pid>/stat` (ppid, pgrp,
   session, starttime); macOS `LOCAL_PEERPID` and `sysctl`; Windows returns
   `ErrUnsupported` (every connection unbound).
2. The rule table of §4.10 as a pure function
   `resolve(proc, sessions, claim) (Identity, error)`.
3. Wire it: each request's `Identity` comes from the connection's pid, the
   session list and the request's `caller`; start-time check against pid
   reuse; `Bound` is true only for a match.

**Do (part 2):**
4. Limits: at most 16 in-flight requests per pid, 4 blocked long-polls per
   identity (R3), body bounds (R4), unknown field refused.
5. `person_only` from a bound caller; unbound `kind: "person"` allowed.

**Failing tests first:**
- pure table: bound + equal claim, bound + other claim (`caller_mismatch`),
  unbound claiming a daemon-held workspace (`caller_mismatch`), unbound
  claiming a non-held workspace (accepted, `Bound` false), bound person
  (`person_only`), no claim person (accepted);
- Linux, with real processes (an `exectest` helper that connects to the
  private socket): a child in a session's own process group sends as itself
  (bound); the same helper claims the **parent's** workspace, sets
  `WS_AGENT_WORKSPACE` to it or `cd`s into it: `caller_mismatch` each time;
  a `setsid`'d child of the session process (claude's Bash tool shell) is
  bound by its parent chain and claiming its parent is `caller_mismatch`; a
  double-forked grandchild reparented to init claiming its own held
  workspace: `caller_mismatch`; claiming a non-held workspace: accepted and
  marked unbound; an unreadable ancestor or a chain deeper than 64 is
  refused (the rule is ancestry: a pid whose parent chain reaches the
  session's pid, or in its group; honest limit: any process in the child's
  tree acts as that child); a helper in the group asks for `child`/`from` naming a sibling's
  tree: `not_in_tree`;
- a pid reused by an unrelated process (start time differs) is unbound;
- 17 simultaneous requests from one pid: the 17th is `rate_limited`;
- a 1 MiB body and a 33 KiB body are refused without memory growth (assert
  `message_too_large`);
- 1000 sends from one bound child stop at the store's rate limit.

**Acceptance:** the attacks listed in §4.10 each have a test that passes;
`GOOS=windows`/`darwin` vet clean; the ADR security note is quoted in the
package doc.

**Verify:**
```
go test -race -p 2 ./internal/peerid/ ./internal/daemon/ ./internal/mailsvc/
GOOS=windows go vet ./internal/peerid/ ./internal/daemon/ && GOOS=darwin go vet ./internal/peerid/ ./internal/daemon/
make lint
```

## R6. Verbs and `ws message` as clients, `daemon_unavailable`, retry by key (large)

**Design:** §4.11, §8. **Depends on:** R4 (R2/R3 for the moved logic).
**Files:** `internal/cli/machine_mail.go` (shrink to flags, body reading,
JSON shaping), `internal/cli/machine_mail_test.go`,
`internal/cli/mailclient.go` (new: dial, claim, retry, error mapping),
`internal/cli/mailclient_test.go` (new), `internal/cli/machine_mail_remote.go`
(delete the push/retry that R9 moves; keep `toOtherEnvironment` if used),
`internal/cli/mail_hint.go`, `internal/cli/mail_hint_test.go`,
`internal/cli/machine_wait.go`, `internal/cli/machine_result.go` (the
`result` message via `Mail.Send` as the child), `internal/cli/message.go`,
`internal/cli/message_test.go`, `internal/cli/interfaces.go`
(`mailClient` consumer interface replaces `mailStore`; moq),
`internal/cli/errors.go` (the hint), `internal/cli/app.go` (stop
constructing `mail.NewFileStore`; R8 finishes the removal).

**Do (part 1, split point after step 3):**
1. `mailclient.go`: `claim()` (working-directory workspace and
   `WS_AGENT_WORKSPACE`), the dial of `runner_control.go` (autostart unless
   `WS_DAEMON_AUTOSTART=0`), mapping `daemon.ErrNotRunning` to
   `daemon_unavailable` with `details.socket`, `details.log` and the
   one-line hint of §4.11.
2. `send`, `ask`, `reply`, `inbox` call `MailSend`/`MailAsk`/`MailReply`/
   `MailInbox`; `ask --wait` calls `MailWait`; `inbox --wait` the
   long-poll; JSON shapes of §8.1 unchanged.
3. Every send/ask/reply gets an idempotency key when none is given; a
   connection error after the request is retried up to three times over 3 s
   with the same key; then `daemon_unavailable` with
   `details.idempotency_key` and the "may have been stored" hint.

**Do (part 2):**
4. `ws message send|list|reply` as a person (`kind: "person"`, no claim);
   `person_only` inside an agent workspace stays client-side as guidance
   (the daemon enforces it for bound callers, R5).
5. The unread hint: `MailInbox{count_only}` without autostart, 1 s timeout,
   silent when the daemon is down; `wait`/`children`/`result` use the
   client.
6. Delete the moved logic (R2/R3) from `machine_mail.go`.

**Failing tests first:** with no daemon (`WS_DAEMON_AUTOSTART=0`, no
socket) **every** verb (`send`, `ask`, `reply`, `inbox`, `ask --wait`,
`ws message send|list|reply`, `ws machine cancel` if present) exits 1 with
`daemon_unavailable`, the one-line hint, and **the config dir contains no
`mail/` directory** (nothing was written); a fake client that drops the
connection after the request and answers the retry: the verb succeeds with
`duplicate: true` and one stored message; after three drops it fails with
`details.idempotency_key`; `ask --wait` that loses the daemon prints the id;
the hint is absent, silently, when the daemon is down; JSON of each verb
equals the built shapes (golden from the old tests).

**Verify:**
```
go test -p 2 ./internal/cli/ -run 'MachineMail|Message|Hint|MachineWait|MachineResult|Mailclient|LLM'
GOOS=windows go vet ./internal/cli/ && GOOS=darwin go vet ./internal/cli/
make lint
```

## R7. Delivery to headless children in the daemon, simplified (medium)

**Design:** §6.2, §6.5. **Depends on:** R3, R4. **Files:**
`internal/claudehost/deliver.go`, `deliver_test.go`, `session.go`,
`session_delivery_test.go`, `manager.go`, `manager_test.go`,
`internal/daemon/supervisor.go` (`Notify(workspace)`, an `Interrupt` for the
service), `internal/daemon/server.go` (delete `handleDeliver`,
`handleInterrupt` and their routes), `internal/daemon/client.go` (delete
`DeliverRunner`, `InterruptRunner`), `internal/daemon/server_test.go`,
`client_test.go`, `internal/cli/runner_control.go` (delete `Deliver`,
`Interrupt`, `nudgeRunningDaemon`), `runner_control_test.go`,
`internal/session/session.go`, `claudeheadless.go`, `interfaces.go`
(`Delivery`, `Interrupter` kept only if used in process), `moq_test.go`,
`internal/cli/runner.go` or the daemon wiring that gives sessions
`SessionConfig.Mail`: the **service's notifying store** (R3).

**Do:** (1) the service's `Notifier` is the supervisor: `Notify(ws)` signals
that session's loop; (2) the loop runs on `Open`, `Notify`, after each
`result`, and a 30 s safety read of the in-memory store; (3) delete the
routes, client methods and the CLI nudge; (4) `Mail.Cancel` drives hold,
interrupt and frame in process (B9 step 4 logic unchanged); (5) a `reply
--allow/--deny` for an `approval_request` calls the session's `Approve` in
process (replaces `approveChild`'s CLI call), still never over a deny rule;
(6) `handleSend` stores a person `instruction` through the service.

**Keep, and run unchanged:** every B7/B8 guarantee and test: `delivered`
only on the replay echo, the in-flight marker with `message`, resend after
a restart exactly once with the same uuid, the late second echo ignored,
two unechoed messages in `seq` order; and B9's mid-turn (C1), next-turn
(C2), cancel (C4) and held-queue cases.

**Failing tests first:** (a) with the safety tick set to an hour, a message
sent through the service reaches the fake `claude`'s stdin within 200 ms
(today only the tick or the CLI nudge does it); (b) `POST
/v1/runners/{id}/deliver` and `/interrupt` are 404; (c) `Mail.Cancel`
interrupts exactly once and drops undelivered messages from that sender;
(d) a parent's `allow` approves once in process; a deny-rule match is
denied without a request; (e) **restart:** a message `written` with no
echo, the daemon restarted (new `Manager` over the same state), is written
again exactly once and a second restart after the echo writes nothing.

**Verify:**
```
go test -race -p 2 ./internal/claudehost/ ./internal/daemon/ ./internal/session/ ./internal/cli/ -run 'Deliver|Cancel|Interrupt|InFlight|Reconcile|Resume|Send|Notice|Approver|Runner'
GOOS=windows go vet ./internal/claudehost/ ./internal/daemon/ && GOOS=darwin go vet ./internal/claudehost/ ./internal/daemon/
make lint
```

## R8. Remove `flock` and every direct file access; lint rule (medium)

**Design:** §4.4 table, security check 7. **Depends on:** R4, R6, R7.
**Files:** `internal/mail/store.go` (delete `lockMailbox`, the
`lockfile.Shared`/`Exclusive` calls, the non-single-writer path and the
`Option`; the single writer is the only mode), `internal/mail/store_test.go`
(delete the two-process `exectest` test and every lock test; keep the
rest), `internal/mail/nolock_test.go` (new), `internal/runner/inbox.go`,
`inbox_test.go`, `interfaces.go`, `exec.go`, `internal/cli/runner.go:195`
(the `ws` runner's `Mail` becomes a client of the daemon, bound by its pid:
`Mail.Inbox` and `Mail.Receipt`; a small adapter in `internal/cli`
implementing the runner's consumer interface), `internal/cli/app.go`
(remove the `mail` store from `stores`), `internal/cli/direct_access_test.go`
(new), `.golangci.yml` (a `forbidigo` or `depguard` rule: `mail.NewFileStore`
only in `internal/cli/daemon.go`, tests excepted; `lockfile` not importable
from `internal/mail`), `docs/state.md`.

**Failing tests first:** (a) `nolock_test.go` parses `internal/mail`'s
non-test files and fails if any imports `internal/lockfile` or calls
`flock`/`syscall.Flock`; (b) `direct_access_test.go` walks `internal/` and
`cmd/` non-test files and fails if `mail.NewFileStore` appears outside
`internal/cli/daemon.go`, or any file other than `internal/mail/store.go`
mentions `log.jsonl`; (c) the `ws` runner's inbox test, fed by a fake
daemon client (no store, no state dir), still frames and records
`delivered` and `message_in`, and does so when the runner process has no
`mail/` directory at all; (d) the e2e `e2e/runner/inbox_test.go` scenario
still passes against a private daemon.

**Acceptance:** `grep -rn "lockfile" internal/mail` empty;
`grep -rn "NewFileStore" internal cmd | grep -v _test` is one line; every
earlier test that needed the lock is gone, not skipped.

**Verify:**
```
go test -race -p 2 ./internal/mail/ ./internal/runner/ ./internal/cli/ -run 'Mail|Inbox|NoLock|DirectAccess|Runner'
make build fakes && go test -tags e2e -p 1 -timeout 10m ./e2e/runner/
make lint
```

## R9. Remote environments onto the service (medium)

**Design:** §4.4 "Remote environments". **Depends on:** R4, R5. **Files:**
`internal/cli/env_agent_mail.go`, `env_agent_mail_test.go` (the handler
calls `Mail.Remote` on this machine's daemon; no `FileStore`),
`internal/daemon/mail.go` (`POST /v1/mail/remote`, refused for a bound
caller), `internal/daemon/environments.go` (the environment tick retries
`queued` remote mail: replaces `retryRemoteMail`/`retryQueuedMail`/
`flushRemoteMail` of `internal/cli/machine_mail_remote.go`),
`internal/environment/scope.go` and `mail_test.go` (`LocalMail` is the
service's `AppendRemote`, in process), `internal/environment/controller.go`
if needed, `internal/mailsvc/remote.go`. **`internal/envproto` is
unchanged** (`Protocol = 6`, `OpMailAppend`, `OpScopeMail`).

**Failing tests first:** (a) a controller-to-agent and an
agent-to-controller message round-trip in the in-memory pair, both ends
using services over their own stores; (b) a message naming a workspace
outside the caller's tree is refused on both sides by the service (no
change in codes); (c) the agent machine's daemon down: `mail.append`
answers `daemon_unavailable`, the controller keeps the message `queued`,
and the daemon's environment tick delivers it after the daemon returns,
**with no `ws machine` call involved**; (d) a bound caller to
`/v1/mail/remote` is `person_only`-class refused; (e) a protocol-5 peer
leaves the message `queued` with a warning, as built.

**Verify:**
```
go test -race -p 2 ./internal/envproto/ ./internal/environment/ ./internal/daemon/ ./internal/cli/ -run 'Mail|Scope|Protocol|Remote'
make lint
```

## R10. e2e through a real private daemon (medium)

**Design:** §10. **Depends on:** R5-R9. **Files:** `e2e/claude/comms_test.go`
(extend), `e2e/claude/mailbox_daemon_test.go` (new), `e2e/claude/harness_test.go`
(helpers to start and kill a private daemon), `internal/fakeanthropic/testdata/default.yaml`
(rules only if a scenario needs one), `docs/design/agent-sessions/fake-anthropic.md`.

**Scenarios (real `claude` against `cmd/fake-anthropic`, a real private
daemon in a temp config dir, no credential):**
1. **Concurrent writers:** 8 `ws machine send` processes x 25 messages from
   a child's workspace at once: 200 stored (up to the rate limit: lower
   `--rate` via test config or send from 8 distinct children), a valid log,
   gapless seqs, all delivered once.
2. **Daemon down:** with the daemon stopped, `send`, `ask`, `reply`,
   `inbox` and `ws message send` each fail `daemon_unavailable` with the
   hint and no `mail/` file appears.
3. **Daemon restart mid-send:** kill the daemon while a `send` is in
   flight; restart it; the CLI's retry stores the message exactly once
   (`duplicate: true` or a single message).
4. **Daemon restart mid-wait:** `ask --wait` loses the daemon, prints the
   id; after the restart and a `reply` the answer is read with `inbox --id`.
5. **Unacknowledged resend once:** a message written to a mid-turn child
   whose echo does not arrive, the daemon killed and restarted: the
   message is delivered exactly once after the resume (B12's scenario
   against the new path).
6. **Impersonation denied:** from the child's own workspace and process
   group a `ws machine send` claiming the parent (via
   `WS_AGENT_WORKSPACE`, via `cd`) is `caller_mismatch`; a double-fork
   escape (reparented to init) claiming the child's own workspace is `caller_mismatch`; the
   C10 injection stays denied under `strict`.
7. **Cross-tree read:** a child asks `inbox --child <sibling>` and gets
   `not_in_tree`; a forged `<ws-message>` body arrives escaped.
8. **Oversized and rate:** a 33 KiB body and the 31st message in a minute
   are refused with the documented codes.

**Verify (alone, one at a time):**
```
make build fakes && WS_E2E_CLAUDE=1 go test -tags e2e -p 1 -timeout 20m -run 'Comms|MailboxDaemon' ./e2e/claude/
make lint
```

## R11. Guides, `docs/tools`, `docs/state.md` (small)

**Depends on:** R6. **Files:** `internal/cli/guides/ws-machine-send.md`,
`ws-machine-ask.md`, `ws-machine-reply.md`, `ws-machine-inbox.md`,
`ws-message.md`, `ws-message-send.md`, `ws-message-list.md`,
`ws-message-reply.md`, `ws-machine.md`, `ws-llm.md`,
`internal/cli/mail_docs_test.go`, `docs/tools/ws-machine.md`,
`docs/tools/ws-message.md`, `docs/state.md`.

**Do:** every mail guide's error table gains `daemon_unavailable` (exit 1,
"nothing was stored; ask the person to start the daemon; with
`details.idempotency_key` the message may have been stored: run `inbox
--all`"); the `ws llm` text says the mailbox lives in the daemon and that
identity is the workspace the daemon started, **not a security boundary
against other code of the same user** (§4.10 wording); `docs/state.md`: the
mail directory is daemon-owned, no lock file.

**Failing test first:** `mail_docs_test.go` fails when a mail guide lacks
`daemon_unavailable` or a guide still says `flock`, "lock file" or tells the
agent to run a `ws daemon` command.

**Verify:**
```
go test -p 2 ./internal/cli/ -run 'LLM|Guide|MailDocs'
make lint
```

## R12. `ws message watch` and `logs --follow` mail rows (small, `feat/agent-comms-3`)

**Design:** §7.3. **Depends on:** R4, R6. **Files:** `internal/cli/message.go`
(`watch`), `internal/cli/message_test.go`, `internal/cli/machine_logs.go`,
`internal/cli/machine_logs_test.go`, `internal/cli/guides/ws-message-watch.md`
(new), `ws-machine-logs.md`, `docs/tools/ws-message.md`.

**Do:** `ws message watch [<WORKSPACE>] [--after-seq N] [--wait DUR]
[--json]` is one `Mail.Watch` call. `ws machine logs --follow` keeps
tailing `transcript.jsonl` for events and, through `Mail.Watch`, adds
`{"mail": {id, kind, state, from, to}}` lines for messages `queued`,
`held` or `cancelled` (the ones that are not yet events); it never opens a
mailbox file; the end condition stays the child's state.

**Failing tests first:** a follow against a fake daemon client emits a
`mail` line for a `queued` message before any `message_in` event exists and
stops emitting it once the event appears; with the daemon down `--follow`
keeps following events and adds one warning (not an error); `watch` with no
daemon is `daemon_unavailable`; no test or source opens `log.jsonl`.

**Verify:**
```
go test -p 2 ./internal/cli/ -run 'Message|MachineLogs|LLM'
make lint
```

## R13. Desktop Rust: `mail_watch`, attention, no-file test (medium, `feat/agent-comms-3`)

**Design:** §7.3 (Tauri side). **Depends on:** R12. **Files:**
`desktop/src-tauri/src/mail.rs` (add `mail_watch(workspace_id,
environment, after_seq)` running `ws message watch --json --after-seq N
--wait 25s`, sends each batch over a per-call Tauri `Channel<MailBatch>` (not a `mail://` event); argument
checks as the other commands), `desktop/src-tauri/src/lib.rs` (register,
both cfgs), `desktop/src-tauri/src/tray/watcher.rs` (feeds the unchanged `attention::mail_step`
from watch batches instead of polling `list_open`), tests in
`desktop/src-tauri/tests/no_mailbox_file.rs` (new).

**Failing tests first:** (a) with a fake `ws` script, `mail_watch` emits
one event per batch, passes `after_seq`, validates ids (`bad_args` for a
flag-looking id); (b) attention raises for an open `question` that arrives
in a batch and notifies once per id; (c) **no desktop source names
`mail/log.jsonl` or `state/` mail paths** (walk `desktop/src-tauri/src` and
`desktop/src`); (d) when `ws` exits with `daemon_unavailable` the command
returns that code and the UI state is "mailbox offline", not a crash.
Transcript reads (`transcript.rs`, citations, stats) are unchanged: they
read the event streams that already come from disk.

**Verify:**
```
cd desktop/src-tauri && cargo test && cargo clippy --all-targets -- -D warnings
cd desktop/src-tauri && cargo test --no-default-features --features online && cargo clippy --no-default-features --features online --all-targets -- -D warnings
```

## R14. Desktop TypeScript: live view from watch events (medium, `feat/agent-comms-3`)

**Depends on:** R13. **Files:** `desktop/src/api.ts`, `api.test.ts`
(`mailWatch`), `desktop/src/features/mail/mailSlice.ts`, `mailSlice.test.ts`
(apply batches by `seq`, dedupe against transcript rows),
`desktop/src/features/conversation/ConversationView.tsx`, `rows.ts`,
`rows.test.ts` (rows for `queued`/`held`/`cancelled` messages, an "offline"
banner on `daemon_unavailable`), `desktop/src/features/agents/EntryPane.tsx`
(badge from the slice), their tests.

**Failing tests first:** a `queued` message shows as a pending row and is
replaced by the `message_in` transcript row once it is delivered; a watch
error `daemon_unavailable` shows the banner and the message box is
disabled with the hint text; `grep -rni "takeover" desktop/` and `grep -rn
"log.jsonl" desktop/` find nothing.

**Verify (Node 22.12+ needed; see the environment limits):**
```
cd desktop && npm ci && npm run typecheck && npm test -- --maxWorkers=2 --testTimeout=60000
grep -rn "log.jsonl" desktop/src desktop/src-tauri/src
```

## Open questions for the owner

1. **Autostart.** The mail verbs use the existing dial, which starts a
   daemon when none runs (unless `WS_DAEMON_AUTOSTART=0`), as `spawn
   --runner ws` does; `daemon_unavailable` is when that fails or is off.
   The stricter alternative is "never autostart from an agent workspace".
2. **Desktop client.** The Tauri commands call `ws message … --json`
   (a thin daemon client) rather than speaking HTTP over the socket from
   Rust (design §7.3 says why). A native Rust client is a later swap.
3. **`--bg` children and the person** are identified by claim only, and
   everything is by claim on Windows. Accept this limit, or ask Claude's
   daemon for the `--bg` session pid to bind it (not designed here).
4. **Read fallback.** The ADR rejects a read-only direct read when the
   daemon is down; say if offline `inbox` matters enough to revisit.
