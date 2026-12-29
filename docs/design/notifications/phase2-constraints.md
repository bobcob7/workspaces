# Notifications, phase 2: constraints

Everything here was **run** on 2026-12-29 at `3ae53197`, unless it says "not
run" or "read". Setup: `ws` built from that commit, Claude Code 2.1.358 against
`fake-anthropic`, the ws runner against `fake-ollama`, all in a scratch folder
with its own `WS_CONFIG_DIR` and daemon. No real model was used.

## 1. Verify commands

`V-…` commands are in [phase 1's constraints](constraints.md#1-verify-commands).
Times here are from three groups running at once.

| Name | Command | Result |
|---|---|---|
| V-mail | as phase 1 | ok; `mail` 50 s |
| V-daemon | as phase 1 | ok, 10 s |
| V-cli | as phase 1 | ok, 110 s |
| V-lint | as phase 1 | exit 0, 8 s |
| V-runner | `go test ./internal/agent/... ./internal/runner/ ./internal/loop/` | ok, 3 s |
| V-headless | `go test ./internal/claude/ ./internal/claudehost/` | ok, 10 s |
| V-e2e-claude | `make build fakes && WS_E2E_CLAUDE=1 go test -tags e2e -p 1 -timeout 5m -run '<Test>/<case>' ./e2e/claude/` | `TestComms/a_child_asks`: ok, 9 s. The whole suite: not run |
| V-e2e-runner | `make build fakes && go test -tags e2e -p 1 -timeout 5m -run 'TestScenarios/<case>' ./e2e/runner/` | `ws-inbox`, `ws-inbox-empty`, `loop-runner` and `daemon-restart`: ok, 41 s. The rest: not run |
| V-ts, V-rust, V-rust-online, V-clippy, V-mockups | as phase 1 | Not run for phase 2 |

## 2. Headless

| # | What was run | Result |
|---|---|---|
| C1 | A top-level strict agent runs `ws machine ask person --option … --file - <<'EOF'`, with backticks, `$(…)`, `claude` and `sudo` in the text | Permitted, exit 0, listed as a `question`. Top-level `ws machine result PASS` works too |
| C2 | The same without `--wait`, the turn ends, the person replies | The answer arrives as a `<ws-message>` and a new turn starts. The feed's `delivery` stays `notified` |
| C3 | `ask --wait` in the foreground | The answer is the command's output; `delivery` is `read` |
| C4 | `ws daemon stop`, then the person replies | The reply starts a daemon, the session resumes with `resume: true`, the answer is delivered |
| C5 | `ws runner stop`, then the person replies | `exit` is `stopped`; the answer stays `queued`, `delivery` `waiting`. No command starts the agent again |
| C6 | A child asks `person`; a hidden agent asks `person`; a child asks `parent` | `use_parent`, exit 4; `quiet: true`; the parent's `ws machine wait` returns `outcome: "input"`, and its reply starts the child's next turn |
| C7 | A child with policy `ask` and approver `person` runs something no rule settles | It reads `needs_approval`; no feed item; denied after 10 minutes |

**C8. `AskUserQuestion` in `claude -p`** (run directly, then through `ws`):

| Start | Offered |
|---|---|
| `dontAsk` or `bypassPermissions`, also with it in `--tools` | No. A call answers "No such tool available: AskUserQuestion" |
| `--permission-prompt-tool stdio` (policy `ask`), default tools or named in `--tools` | **Yes** |
| Any of these with `--disallowedTools=AskUserQuestion` | No |

With the flag added to `HeadlessArgs` in a prototype, a policy `ask` child whose
role names the tool in `claude_tools` isn't offered it either.

**C9. The `PermissionDenied` hook in `-p`**, with `--setting-sources=` and `--settings`:

| Denied by | Hook runs |
|---|---|
| `dontAsk` (policy `strict`) | No. Only a `system/permission_denied` stream event |
| The classifier of `--permission-mode auto` | Yes, with the same fields as in phase 1 |

In a prototype with the hook in the session's settings, an `auto` child's denied
`python3 -c 1` became a `blocked_action` item. The fake API has no classifier, so
the reason was "Classifier unavailable" and `allow_refused` `no_reviewer`. A
denial by the real classifier: not run.

## 3. ws runner

| # | What was run | Result |
|---|---|---|
| C10 | `ws machine ask`, `send` and `inbox` through `run` | "command refused: ws may only run …" |
| C11 | A reply while a step runs | The next request has it as a user message (`message_in`); `delivery` stays `notified` |
| C12 | A reply after the run ended | Stays `queued`, `delivery` `waiting`. Not woken |

**C13. A prototype of `ask`** (idempotency key, then a long poll of the inbox):

| Case | Result |
|---|---|
| The person answers | The tool returns, the answer follows as `message_in`, the run goes on |
| An instruction arrives first | The tool returns with it; the question stays open |
| A child with a 6 s timeout waits 11 s for its parent | Not timed out |
| `ws daemon stop --keep-runners`, then a reply | The reply starts a daemon, which adopts the runner; the tool returns. The polls failed with "the mail service failed" and "the ws daemon is not running" meanwhile |
| `ws daemon stop`, then a reply | The tool's result is "context canceled", the run resumes and reads the answer |

**C14.** Send an instruction, let the runner read it, `ws daemon stop`, start a
daemon: the transcript has the same `message_in` id **twice**. The unread list
includes `delivered`, and a resumed run starts again at seq 0.

**C15. Loop runs** (`ws loop add … --runner ws`):

- `ask person` is refused with `loop_run`, exit 4.
- `record_result` refuses `BLOCKED`: "is not one of".
- `ws machine result BLOCKED` through `run` makes the `loop_blocked` item, but the
  run doesn't notice and goes on.
- `record_result` PASS: `ws loop history` still says `running` with verdict
  `null`, and the run reads `needs_attention`.

## 4. The feed

**C16.** `ws message read` on an open question of a live agent: `marked` is 1, the
question stays open, and a reply after it is accepted.

Read in the code:

- `ws claude` has no `--role`, so a top-level headless agent is always `strict`.
- A loop takes the runners `claude` and `ws`, never `claude-headless`.
- A run stopped by a daemon shutdown leaves `exit` empty in `status.json`
  (`runner.interrupted`, `claudehost` shutdown). Any `exit` is final.
- An agent may have 4 long polls at once and wait up to 1 hour in one
  (`mailsvc/polls.go`, `mail.MaxInboxWait`).
- The feed is worked out again when mail is written, or at each poll (25 s).
- An agent that calls `ws message …` gets `person_only`.
- `feed.rs` drops item fields it doesn't know.

## 5. Branch `fix/notify-phase1-bugs`

Not merged when this was written. It changes these files that phase 2 also
touches; start phase 2 from a `main` that has it.

| File | Its change | Phase 2 |
|---|---|---|
| `internal/mailsvc/report.go` | A run blocked again gives a new item | T4 relies on it |
| `internal/cli/machine_result.go` | A `BLOCKED` result starts the daemon | T4 doesn't edit it |
| `internal/cli/guides/ws-machine-ask.md` | `timed_out` and `closed` are `null` | T3 edits other parts |
| `desktop/src-tauri/src/feed.rs` | `blocked_runs` | T5 adds two fields |

## Not run here

- A real model, and the real auto mode classifier in a headless session.
- The Rust, TypeScript and mockup checks, and the whole e2e suites.
- Windows and macOS.
