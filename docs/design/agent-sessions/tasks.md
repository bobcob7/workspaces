# agent-sessions: tasks

Design: [design.md](design.md). ADR: [0093](../../adrs/0093-agent-sessions.md).
**Every task: read [constraints.md](constraints.md) first**, especially
"Environment limits for implementers".

## Order, parallelism and PRs

```
PR-1 (items 1-3, 6):   T1 ∥ T2 ∥ T3,  T2 → T10
PR-2 (items 4-5, 7):   T4 ∥ T5  →  T6  →  T7  →  T8  →  T9   (PR-2 stacks on PR-1; T8 needs T1, T2, T3)
```

**Revised 2026-12-06** after the owner's review of PR #171 (design
"Revised" note, ADR 0093 D2, D10, D11): T1-T8 were built as first
written. T7 and T8 built a host process per session (`ws runner claude`,
an inbox spool, `host.go`); **T9 removes it** and moves the session into
the `ws` daemon with finer resume. T7 and T8 below are kept as the
record of what was built, with each part T9 removes marked
**(removed by T9)** or **(changed by T9)**. T10 adds a store interface in
front of the session record on the PR-1 branch.

| Task | Item | Depends on | Size | Parallel with |
|---|---|---|---|---|
| T1 blocked status for `--bg` children | 1 | — | medium | T2, T3 |
| T2 session record v3 | 2 | — | medium | T1, T3 |
| T3 fake-anthropic | 3 | — | medium | T1, T2 |
| T4 session types, stream parser, headless argv | 4 | — | medium | T5 |
| T5 token source, child env, settings file, measure script | 5 | — | small | T4 |
| T6 event → status and transcript mapping | 4 | T4 | small | — |
| T7 the host process and daemon wiring | 4 | T5, T6 | large (split point marked) | — |
| T8 spawn, status in `ws`, provider, e2e | 4, 5 | T7, T1, T2, T3 | large (split point marked) | — |
| T9 remove the host process; the daemon holds `claude`'s pipes; finer resume | 7 | T8 | large (split point marked) | — |
| T10 session-record store interface | 6 | T2 | small | T1, T3 (on the PR-1 branch) |

Proposed PRs, each stacked on the design PR: **PR-1** = T1-T3 and T10
(status, records and their store, fake; nothing starts differently),
branch `feat/claude-headless-1`. **PR-2** = T4-T9 (the opt-in runner),
branch `feat/claude-headless-2`. Put the merge order at the top of each PR body.

## Rules for every implementer

- Go standards from the handbook: `interfaces.go` at the consumer with one
  `//go:generate go tool moq -out moq_test.go . <names>` line, constructor
  injection, `t.Context()`, testify `require`/`assert`, one test function
  per function with `t.Run` subtests, `t.Parallel()` only for I/O tests,
  errors wrapped `"doing x: %w"`, `log/slog` only, no blank lines inside
  function bodies, `encoding/json/v2` in new code.
- Heavy checks one at a time: `go test -p 2`. Never two Go test suites at
  once. `make lint` runs golangci-lint over the repo; run it once at the
  end.
- **Never** run `claude` against Anthropic. Only the fake (T3) with
  `ANTHROPIC_API_KEY=fake`. Never print, read or store a real credential.
  Never stop or restart the Claude daemon, never run `ws restart`, never
  `pgrep -f`/`pkill -f`.
- Commit and push after each file you finish and before the slowest suite.
  **No `Co-Authored-By` trailer** in commit messages (project rule; it
  overrides the role prompt).
- List anything you couldn't run under `## Not run here`; record `PASS` if
  everything that could run passed. Report product bugs you find; don't
  weaken assertions.
- Before tests that check the new code, mutate it on a scratch copy and
  report which mutations survived.

---

## T1. `--bg` children report blocked and signed-out (item 1)

**Files:** `internal/claude/agents.go`, `internal/claude/agents_test.go`,
`internal/lifetime/lifetime.go`, `internal/lifetime/judge.go`,
`internal/lifetime/judge_test.go`, `internal/cli/list.go`,
`internal/cli/machine_wait.go`, `internal/cli/machine_wait_test.go`,
`internal/cli/machine_logs.go`, `internal/cli/machine_logs_test.go`,
`internal/cli/guides/ws-machine-wait.md`,
`internal/cli/guides/ws-machine-children.md`,
`internal/cli/guides/ws-machine-logs.md`, `docs/tools/ws-machine.md`.

**Do:**
1. `claude.StateFailed State = "failed"`; `Session.WaitingFor string`;
   `agentEntry.WaitingFor string \`json:"waitingFor"\``; copy it in
   `session()`.
2. In `lifetime`: the `Blocked` type and the five `Blocked*` constants
   exactly as design §2; `Session.Blocked *Blocked`.
3. `func blockedOf(s *claude.Session) *Blocked` in `judge.go`, per the
   design §2 table; `describe` sets `out.Blocked = blockedOf(s)`. Do
   **not** change `stateOf` (ADR 0024).
4. `listSessionJSON` gains `Blocked *listBlockedJSON \`json:"blocked"\``
   (`{"reason":…,"detail":…}`, `null` when nil), so `ws list`,
   `ws machine children` and `ws machine wait` all show it.
5. `childState` gains `blocked *lifetime.Blocked` (set in `pollChild`
   from `entry.Session.Blocked`); `machineWaitItemJSON` gains
   `Blocked *listBlockedJSON \`json:"blocked"\``; `waitOutcome` returns
   the reason for a finished child with no result and a non-nil blocked;
   `childFinishedError`'s message for that case is
   `"<id> is blocked (<reason>: <detail>) and recorded no verdict"`
   (still `codeChildFailed`).
6. `machineLogsJSON` gains `Blocked`; when the claude session isn't
   listed, the warning says `session not listed by Claude Code` (find the
   current "session not found" text in `claudeLog`).
7. Guides and `docs/tools/ws-machine.md`: the new `outcome` values
   (`approval`, `input`, `signed_out`, `limited`, `failed`) and the
   `blocked` field; one line: "`signed_out`: the child's Claude Code
   isn't signed in; tell a person, don't respawn".

**Acceptance:**
- `parseAgents` on `[{"kind":"background","id":"a1","sessionId":"u1","state":"blocked","status":"waiting","waitingFor":"permission prompt","pid":5,"startedAt":1}]`
  gives `WaitingFor: "permission prompt"`, `State: "blocked"`.
- `blockedOf`: `login required` → signed_out; `Sign in to continue` →
  signed_out; `permission prompt` → approval; `sandbox request` →
  approval; `input needed` → input; `something new` → input; state
  `failed`, no waitingFor → failed; state `blocked`, no waitingFor → nil;
  state `done` → nil.
- `waitOutcome`: finished + result → its outcome; finished + no result +
  blocked signed_out → `"signed_out"`; finished + no result + nil →
  `"missing"`; not finished → `"pending"`.
- Existing tests pass unchanged except where they assert the full JSON of
  a list or wait item (add `"blocked":null`).

**Verify:**
```sh
go build ./... && go test -p 2 ./internal/claude/ ./internal/lifetime/ ./internal/cli/ && make lint
```

---

## T2. Session record version 3 (item 2)

**Files:** `internal/workspace/session.go`,
`internal/workspace/session_test.go`, `internal/claude/start.go`,
`internal/claude/start_test.go`, `internal/claude/pool.go`,
`internal/claude/pool_test.go`, `internal/cli/interfaces.go`,
`internal/cli/moq_test.go` (regenerated), `internal/cli/claude.go`,
`internal/cli/claude_test.go`, `internal/cli/runner_start.go`,
`internal/cli/runner_start_test.go`, `internal/lifetime/interfaces.go`,
`internal/lifetime/moq_test.go` (regenerated), `internal/lifetime/restore.go`,
`internal/lifetime/restart.go`, `internal/lifetime/continue.go`, their
`_test.go` files, `docs/state.md`.

**Do:**
1. `workspace`: `sessionVersion = 3`; `Ref`, the new `Session` fields,
   `AgentSession`, `RecordAgentSession`, `(*Session).Ref()` exactly as
   design §3. Constants `RunnerClaudeBG = "claude-bg"`,
   `RunnerClaudeHeadless = "claude-headless"`, `RunnerWS = "ws"`,
   `ProviderClaude = "claude"`, `ProviderWS = "ws"`. `check()`: version 3
   accepted; `runner = "claude-headless"` needs `kind = "runner"` and a
   `provider_session` that parses as a UUID (`github.com/google/uuid` is
   already in go.mod as indirect; make it direct, or check the 8-4-4-4-12
   hex form by hand).
2. `claude.Started.SessionID string`, set from the listed session's
   `SessionID` in `findStarted` (or wherever `Start` reads the listing);
   empty when unknown.
3. `claude.Pool.Route(id, dir string)`: records `dir` as the session's
   route (`setRoute`), so the next call for `id` uses that config dir
   without listing. `dir == ""` means the base.
4. `cli`: `workspaceStore` (in `interfaces.go`) gains
   `RecordAgentSession(id string, a workspace.AgentSession) error`;
   `go generate ./internal/cli`. `startAgent` records
   `AgentSession{Kind: SessionClaude, ClaudeSessionID: started.ID, Ref: {ProviderClaude, started.ID}, Runner: RunnerClaudeBG, Conversation: started.SessionID, ConfigDir: configDir}`
   instead of `RecordSession`. `launchRunner` records
   `AgentSession{Kind: SessionRunner, RunnerSessionID: l.session, Ref: {ProviderWS, l.session}, Runner: RunnerWS}`.
5. `lifetime`: its `claudeClient` gains `Route(id, dir string)`;
   regenerate mocks. Before every `Respawn` (`restore.go`, `restart.go`)
   and `Send` (`continue.go`) of a session whose workspace record has a
   non-empty `ConfigDir`, call `m.claude.Route(sessionID, rec.ConfigDir)`.
   Where the record isn't at hand, read it with the store's `Session(id)`.
6. `docs/state.md`: the version-3 fields in the session-record section.

**Acceptance:**
- Round trip: `RecordAgentSession` then `Session` returns every field;
  the file is 0600 (as `writeTOML` already does).
- `Ref()`: v1 claude record `{claude, <claude_session_id>}`; v2 runner
  record `{ws, <rn-id>}`; v3 returns `{provider, provider_session}`.
- `check()` rejects `runner = "claude-headless"` with `kind = "claude"`,
  and with `provider_session = "nope"`.
- A fake `claude` (the existing test seams in `claude_test.go`) start
  records `runner = "claude-bg"` and the listed `sessionId` as
  `conversation`.
- `restore` with a record whose `config_dir = "/x"` calls `Route(id, "/x")`
  before `Respawn` (moq call order).

**Verify:**
```sh
go generate ./internal/cli ./internal/lifetime && go build ./... && go test -p 2 ./internal/workspace/ ./internal/claude/ ./internal/lifetime/ ./internal/cli/ && make lint
```

---

## T3. fake-anthropic (item 3)

**Files:** `internal/fakeanthropic/server.go`, `config.go`, `reply.go`,
`fault.go`, `control.go`, `sse.go`, each with its `_test.go`,
`internal/fakeanthropic/testdata/default.yaml`,
`internal/fakeanthropic/fakecmd/cmd.go`, `cmd/fake-anthropic/main.go`,
`Makefile`, `e2e/claude/harness_test.go`, `e2e/claude/fake_test.go`,
`docs/design/agent-sessions/fake-anthropic.md` (a short reference: flags,
rules, faults, control API).

**Do:** design §4, modelled on `internal/fakeollama` (read its `server.go`,
`fault.go`, `control.go` and `cmd/` first; you can't import its
`internal/` packages, so write the small SSE writer yourself).

```go
// Config is the YAML file.
type Config struct {
	Models []string `yaml:"models"` // served model ids; default ["claude-haiku-5-5","claude-sonnet-5-5","claude-opus-5-5"]
	Rules  []Rule   `yaml:"rules"`
	Faults []Fault  `yaml:"faults"`
}
type Rule struct {
	Name    string            `yaml:"name"`
	Match   string            `yaml:"match"`    // regexp on the last user text
	Text    string            `yaml:"text"`     // text/template; .Match (submatches), .Last, .ToolResult
	Tool    string            `yaml:"tool"`     // tool_use name instead of text
	Input   map[string]string `yaml:"input"`    // values are templates
	AfterTool bool            `yaml:"after_tool"` // applies when the last user message holds a tool_result
}
type Fault struct {
	Model   string            `yaml:"model" json:"model"`   // "" = all
	Count   int               `yaml:"count" json:"count"`   // 0 = until removed
	Effect  string            `yaml:"effect" json:"effect"` // "status", "hang", "slow_first_token", "drop_after_events"
	Status  int               `yaml:"status" json:"status"`
	Type    string            `yaml:"type" json:"type"`     // error.type in the body
	Message string            `yaml:"message" json:"message"`
	Headers map[string]string `yaml:"headers" json:"headers"`
	DelayMS int               `yaml:"delay_ms" json:"delay_ms"`
	Events  int               `yaml:"events" json:"events"`
}
func New(cfg Config, log *slog.Logger) (*Server, error)
func (s *Server) API() http.Handler
func (s *Server) Control() http.Handler
```

The last user text: the text of the **last message whose role is
`user`**, skipping any later `role: "system"` message (C§d). Text blocks
and `tool_result` contents count; a `tool_result` content may be a string
or a list of text blocks.

`default.yaml` holds the design §4 table's rules, including
`RESULT:<verdict>` → Bash `printf done | ws machine result <verdict> --file -`
(a one-word report on stdin).

Makefile: `fakes` also builds `$(BIN)/fake-anthropic`; the lint rule for
fake imports becomes `internal/fake(ollama|mcp|anthropic)`; new target

```make
e2e-claude: build fakes
	WS_E2E_CLAUDE=1 go test -tags e2e -p 1 -timeout 15m ./e2e/claude/
```

`e2e/claude/harness_test.go`: start `bin/fake-anthropic` with
`--ready-file`, a temp `CLAUDE_CONFIG_DIR`, a helper
`runClaude(t, dir string, args ...string) []map[string]any` that runs the
real `claude` with `env -i`-style env (`HOME`, `PATH`, `CLAUDE_CONFIG_DIR`,
`ANTHROPIC_BASE_URL`, `ANTHROPIC_API_KEY=fake`,
`CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`) and returns the stream-json
events. Skip unless `WS_E2E_CLAUDE=1` and `exec.LookPath("claude")`
works. The lint rule greps every `.go` file for
`exec.Command(… "claude")`, e2e included, so build the command from a
variable: `bin, err := exec.LookPath("claude")`, then
`exec.CommandContext(ctx, bin, …)`, which the rule doesn't match.

`e2e/claude/fake_test.go`: (1) `say hi` → a `result` with `result: "ok"`;
(2) `TOOL:echo hi` with `--allowedTools Bash` → `result: "done: hi"`;
(3) a 401 fault → an `api_retry` event with `error_status: 401` within 5 s
(kill the process then).

**Acceptance:** unit tests cover rule matching (including the trailing
system message), SSE framing (golden: the exact event names and order for
a text reply and a tool_use reply), every fault effect, the control API,
and the ready file. `go run ./cmd/fake-anthropic --help` works. With
`claude` on `PATH`: `make e2e-claude` passes.

**Verify:**
```sh
go build ./... && go test -p 2 ./internal/fakeanthropic/... && make fakes && make lint && make e2e-claude
```
(`make e2e-claude` needs `claude` on `PATH`; it is in this pod at
`~/.local/bin/claude`. If it isn't, list it under `## Not run here`.)

---

## T4. Session types, the stream-json parser and the headless argv (item 4)

**Files:** `internal/session/session.go`, `internal/session/session_test.go`,
`internal/claude/stream.go`, `internal/claude/stream_test.go`,
`internal/claude/testdata/stream/*.jsonl` (fixtures),
`internal/claude/headless.go`, `internal/claude/headless_test.go`.

**Do:**
1. `internal/session/session.go`: every type, constant, interface and
   error in design §5.1, verbatim. `Event` is `= agent.Event` (type
   alias). Add `func (s State) Blocked() bool` (true for
   `needs_approval`, `signed_out`, `limited`, `failed`). No
   implementation of `Provider` here.
2. `internal/claude/stream.go`:

   ```go
   // StreamEvent is one stream-json line, with the fields ws reads.
   type StreamEvent struct {
   	Type, Subtype string
   	SessionID     string
   	Raw           []byte        // the line as read
   	Init          *StreamInit   // system/init
   	Message       *StreamMessage // assistant, user
   	Result        *StreamResult
   	Denied        *StreamDenied  // system/permission_denied
   	Retry         *StreamRetry   // system/api_retry
   	Control       *StreamControl // control_request can_use_tool
   }
   type StreamInit struct { Model, CWD, PermissionMode, Version string; Tools, MCPServers []string }
   type StreamMessage struct { Role string; Error string; Blocks []StreamBlock }
   type StreamBlock struct { Type, Text, ID, Name, ToolUseID string; Input json.RawMessage; IsError bool; Content string }
   type StreamResult struct { Subtype string; IsError bool; NumTurns int; Text, StopReason, TerminalReason, APIErrorType string; APIErrorStatus int; Usage StreamUsage; CostUSD float64; Denials int }
   type StreamUsage struct { InputTokens, OutputTokens, CacheCreationInputTokens, CacheReadInputTokens int }
   type StreamDenied struct { Tool, ToolUseID, Message string }
   type StreamRetry struct { Attempt, MaxRetries, DelayMS, Status int; Error string }
   type StreamControl struct { RequestID, Subtype, Tool, BlockedPath, ToolUseID string; Input json.RawMessage }

   // ParseStreamEvent parses one line. Unknown types parse with only
   // Type, Subtype and Raw set; malformed JSON is an error.
   func ParseStreamEvent(line []byte) (StreamEvent, error)

   // UserTurn is the stdin line for one user message.
   func UserTurn(text string) []byte
   // ControlResponse is the stdin line answering a can_use_tool request.
   func ControlResponse(requestID string, allow bool, input json.RawMessage, message string) []byte
   ```

   Field names on the wire are in C§c and C§d (`num_turns`,
   `api_error_status`, `permission_denials` (count its length),
   `total_cost_usd`, `retry_delay_ms`, `error_status`, `request_id`,
   `request.subtype`, `request.tool_name`, `request.input`,
   `request.blocked_path`, `request.tool_use_id`, `message.content`).
   `tool_result.content` may be a string or a list of text blocks: join
   them. Lines up to 8 MiB.
3. Fixtures: one `.jsonl` per case, built from the shapes in
   constraints.md (init, assistant text, assistant tool_use, user
   tool_result, result success, result 429, result 401 after retries,
   api_retry 401, permission_denied, control_request, not-logged-in
   assistant+result). Keep ids fake.
4. `internal/claude/headless.go`: `HeadlessSpec`,
   `DefaultHeadlessTools`, `HeadlessArgs`, `HeadlessProcess`,
   `(*Client).StartHeadless`, `(*HeadlessProcess).Wait` as design §6.2,
   argv order exactly as listed there. `StartHeadless` uses the client's
   claude binary path, `cmd.Dir = spec.Dir`, `cmd.Env = spec.Env`,
   process group (`SysProcAttr` via a small `headless_unix.go` /
   `headless_windows.go` pair if needed), and pipes for stdin, stdout,
   stderr. `HeadlessArgs` puts `--append-system-prompt` only when
   `!spec.Resume && spec.Instructions != ""`.

**Acceptance:**
- Golden argv for: first start with policy auto (`--permission-mode auto
  --permission-prompts none`); resume (`--resume`, no
  `--append-system-prompt`); policy ask (`--permission-mode default
  --permission-prompt-tool stdio`); custom tools. The argv never contains
  `--bare`, `--system-prompt`, `--no-session-persistence` or
  `-p` followed by a prompt.
- Every fixture parses to the expected struct; an unknown type keeps
  `Raw`; a malformed line is an error.
- `UserTurn("hi")` is `{"type":"user","message":{"role":"user","content":"hi"}}\n`;
  `ControlResponse` matches C§c's allow and deny shapes.
- `StartHeadless` with the binary set to a test helper (`os.Args[0]` with
  an env switch, the pattern `internal/claude` tests already use) echoes a
  line through stdin/stdout and `Wait` returns its exit code.

**Verify:**
```sh
go build ./... && go test -p 2 ./internal/session/ ./internal/claude/ && make lint
```

---

## T5. Token source, child env, settings file, measure script (item 5) — small

**Files:** `internal/claudehost/token.go`, `token_test.go`, `env.go`,
`env_test.go`, `settings.go`, `settings_test.go`,
`internal/claudehost/interfaces.go`, `internal/claudehost/moq_test.go`,
`scripts/measure-profile.sh`, `Makefile`.

**Do:**
1. `token.go`: `Source`, its constants, `DefaultTokenFile`,
   `ResolveToken` exactly as design §6.1, with
   `type fileReader interface { Stat(path string) (fs.FileInfo, error); ReadFile(path string) ([]byte, error) }`
   in `interfaces.go` (an `osFiles` implementation in `token.go`).
   Sentinel errors: `errTokenFileUnreadable`, `errTokenFileMode`,
   `errTokenFileEmpty`, `errTokenFileTooBig`; messages name the path and
   rule, **never** content. A group/other-readable `WS_CLAUDE_TOKEN_FILE`
   returns the token and a warning in `Resolved.Warning`.
2. `env.go`: `func ChildEnv(host map[string]string, r Resolved, configDir, workspace string) []string`
   per design §6.1 (sorted output).
3. `settings.go`:
   ```go
   type Settings struct {
   	AutoMemoryEnabled bool              `json:"autoMemoryEnabled"`
   	Permissions       Permissions       `json:"permissions"`
   	Hooks             map[string]any    `json:"hooks"`
   	Env               map[string]string `json:"env"`
   }
   type Permissions struct { Allow []string `json:"allow"`; Deny []string `json:"deny"` }
   // DefaultAllow and DefaultDeny are design §5.5's lists.
   var DefaultAllow, DefaultDeny []string
   func WriteSettings(path string, s Settings) error // atomic (internal/atomicfile), 0600, dir 0700
   ```
   `Hooks` and `Env` encode as `{}` when nil.
4. `scripts/measure-profile.sh` and `make measure-profile`: design §6.3.
   Default mode starts `bin/fake-anthropic` (from T3; if T3 hasn't
   merged, the script exits 2 with "run make fakes first"), runs the five
   flag sets of C§b (default; `--setting-sources=`; plus
   `--strict-mcp-config --disable-slash-commands`; plus
   `--tools=Bash,Read,Edit,Write,Glob,Grep`; plus a `--settings` file
   with `autoMemoryEnabled:false`) against a temp `CLAUDE_CONFIG_DIR`
   with `--no-session-persistence`, and prints a table of request
   characters from the fake's `GET /requests` (add `body_bytes` to that
   record if T3 lacks it; coordinate by reading T3's code). `REAL=1`
   runs the same five against the user's login with `--model haiku`,
   printing `input+cache` tokens from each `result`; it never prints env
   values and refuses to start unless `claude -p --output-format json
   "say ok"` returns `is_error: false`.

**Acceptance:**
- `ResolveToken` order (table test): API key in env → `env`, no name;
  OAuth token in env → `env`; `WS_CLAUDE_TOKEN_FILE` set and readable →
  `file`, `Name = "CLAUDE_CODE_OAUTH_TOKEN"`; set but missing → error;
  default file 0600 → `file`; default file 0644 → `errTokenFileMode`;
  `WS_CLAUDE_TOKEN_FILE` 0644 → value plus warning; 0666 → error; empty
  file → error; 5 KiB → error; nothing → `cli-login`. A canary value never
  appears in any error string (assert with `assert.NotContains`).
- `ChildEnv` drops every `WS_RUNNER_SECRET_NAMES` name except the two
  auth names, drops `WS_RUNNER_SECRET_NAMES` and `WS_CLAUDE_TOKEN_FILE`,
  sets `WS_RUNNER=claude-headless`, `WS_WORKSPACE`, and
  `CLAUDE_CONFIG_DIR` only when non-empty.
- `WriteSettings` output is exactly the design's JSON for the defaults
  (golden) and the file mode is 0600.

**Verify:**
```sh
go generate ./internal/claudehost && go build ./... && go test -p 2 ./internal/claudehost/ && make lint && bash -n scripts/measure-profile.sh
```

---

## T6. Event → status and transcript mapping (item 4) — small

**Files:** `internal/claudehost/state.go`, `state_test.go`,
`internal/claudehost/events.go`, `events_test.go`.

**Do:**
1. `state.go`:
   ```go
   // Tracker turns stream events into the session's status (design §7).
   type Tracker struct{ /* state, detail, turns, pending, usage, profileTokens, resetsAt */ }
   func NewTracker(now func() time.Time) *Tracker
   // Observe applies one event and reports whether the state changed.
   func (t *Tracker) Observe(ev claude.StreamEvent) bool
   // Wrote records a user turn the host wrote (→ working).
   func (t *Tracker) Wrote()
   // Answered clears a pending approval.
   func (t *Tracker) Answered(requestID string)
   func (t *Tracker) Status() session.Status
   ```
   Rules exactly design §7's table: `signed_out` on the first `api_retry`
   with status 401 or 403, on a `result` whose text starts with `Not
   logged in` or `Invalid API key`, or on an `assistant` with
   `error = "authentication_failed"`; `limited` on a result with
   `api_error_status = 429` (and `usage_limit_reached` text: set
   `ResetsAt` from a `resetsAt`/`resets_at` unix time when present in
   `Raw`); `idle` on a successful result; a successful result clears
   `signed_out`/`limited`; `needs_approval` only via
   `Observe(control_request)` when the caller doesn't answer at once (the
   host calls `Answered` right after a policy answer). `ProfileTokens` is
   set from the first main-thread API request's usage (input + cache
   creation + cache read), found by `message.id` and read from that id's last
   line, as design §6.3 defines; never changed after. The first result's
   usage is the fallback only when no assistant line had tokens.
2. `events.go`:
   ```go
   // Events maps one stream event to transcript events (design §5.4);
   // red redacts every string. step is the number of results so far.
   func Events(ev claude.StreamEvent, step int, now time.Time, red func(string) string) []agent.Event
   // UserEvent, ApprovalEvent, ExitEvent, RestartEvent, BlockedEvent build the host's own events.
   func UserEvent(text string, step int, now time.Time, red func(string) string) agent.Event
   func ApprovalEvent(requestID string, allow bool, by string, step int, now time.Time) agent.Event
   func ExitEvent(reason string, code int, message string, step int, now time.Time, red func(string) string) agent.Event
   func RestartEvent(restarts int, reason string, step int, now time.Time) agent.Event
   func BlockedEvent(st session.State, detail string, step int, now time.Time) agent.Event
   ```
   Truncation limits as in §5.4 (2 KiB, 8 KiB); `Payload` is a
   `map[string]any` with exactly the §5.4 field names.

**Acceptance:** table tests over T4's fixtures: the state after each
fixture sequence (success turn → idle; 401 retry → signed_out; 429 →
limited, then a success → idle; control_request → needs_approval, then
`Answered` → working); `ProfileTokens` from the first request only (a multi-request fixture); each
fixture's events have the §5.4 kinds and fields; a canary string passed
through `red` never appears unredacted.

**Verify:**
```sh
go build ./... && go test -p 2 ./internal/claudehost/ && make lint
```

---

## T7. The host process and daemon wiring (item 4) — large

> **Superseded in part by T9.** Built as written. T9 removes: `host.go`,
> `host_test.go`, `spool.go`, `spool_test.go` (steps 2-3), `ws runner
> claude` (step 5), `runnerArgs`' `claude-headless` branch and the inbox
> delivery (step 6), and the lint allowance for `"runner", "claude"`
> (step 7). T9 keeps: `runner.Run`'s `Kind` and `ClaudeRun`, the
> `runner.Status` fields (step 1), `fakeclaude` (step 4, extended), the
> `send` and `approve` routes and `daemon.Client.SendRunner` /
> `ApproveRunner` (step 6, rewired to the in-memory session).

**Split point:** part A (steps 1-4) may be recorded `PASS` with part B
under `## Unfinished`; the orchestrator then spawns part B on the same
branch.

**Files:** part A: `internal/runner/run.go`, `internal/runner/state.go`,
their tests, `internal/claudehost/host.go`, `host_test.go`,
`internal/claudehost/spool.go`, `spool_test.go`,
`internal/claudehost/interfaces.go` (+ regenerated `moq_test.go`),
`internal/claudehost/testdata/fakeclaude/main.go`. Part B:
`internal/cli/runner.go`, `internal/cli/runner_test.go`,
`internal/daemon/supervisor.go`, `supervisor_test.go`,
`internal/daemon/server.go`, `server_test.go`,
`internal/daemon/client.go`, `client_test.go`, `Makefile` (lint rule).

**Do (A):**
1. `runner.Run` gains `Kind string \`toml:"kind,omitempty"\`` (`""` = the
   ws runner) and `Claude *ClaudeRun \`toml:"claude,omitempty"\``:
   ```go
   type ClaudeRun struct {
   	Conversation    string        `toml:"conversation"`
   	ConfigDir       string        `toml:"config_dir"`
   	Model           string        `toml:"model"`
   	Tools           []string      `toml:"tools"`
   	Policy          string        `toml:"policy"` // auto | accept-edits | bypass | ask
   	Allow           []string      `toml:"allow"`
   	Deny            []string      `toml:"deny"`
   	ApprovalTimeout time.Duration `toml:"approval_timeout"`
   	IdleExit        time.Duration `toml:"idle_exit"`
   	Instructions    string        `toml:"instructions"`
   }
   const KindClaudeHeadless = "claude-headless"
   ```
   `runner.Status` gains the design §5.3 fields with `omitzero`.
2. **(removed by T9)** `spool.go`: `type Inbox struct{ Dir string }`;
   `func (b Inbox) Put(item InboxItem) error` (temp + rename,
   `<unix-nanos>-<seq>.json`, 0600, dir 0700);
   `func (b Inbox) Take() ([]InboxItem, error)` (name order, deletes each
   after reading; a malformed file is moved to `inbox/bad/` and logged);
   `type InboxItem struct { Type string; Text string; RequestID string; Allow bool; Message string }`
   (`json` tags `type`, `text`, `request_id`, `allow`, `message`; 64 KiB
   max per file).
3. **(removed by T9; its loop, policy and stop code move to
   `session.go`)** `host.go`:
   ```go
   type Config struct {
   	Files     runner.Files
   	Run       runner.Run
   	Dir       string            // workspace dir
   	HostEnv   map[string]string
   	ConfigDir string            // ws CONFIG_DIR, for the default token file
   	Resume    bool
   	Grace     time.Duration     // 5 s (was 30 s; stop interrupts the turn)
   	KillWait  time.Duration     // 5 s
   	Poll      time.Duration     // 250 ms
   }
   func New(cfg Config, starter headlessStarter, files fileReader, clock func() time.Time, log *slog.Logger) *Host
   // Run runs the session until stop, a failure, or ctx ends; design §5.2.
   func (h *Host) Run(ctx context.Context) error
   ```
   `headlessStarter` (interfaces.go): `StartHeadless(ctx, *claude.HeadlessSpec) (headlessProcess, error)`,
   with `headlessProcess` an interface over `*claude.HeadlessProcess`
   (`Stdin() io.WriteCloser`, `Stdout() io.Reader`, `Stderr() io.Reader`,
   `PID() int`, `Signal(syscall.Signal) error` to the group, `Wait() (int, error)`)
   — add those methods to `claude.HeadlessProcess` in this task.
   Implement steps 1-7 and idle exit of design §5.2, the policy of §5.5
   (rule matching: `Tool(prefix *)` glob on the Bash command or the tool
   name alone), using T5 (`ResolveToken`, `ChildEnv`, `WriteSettings`)
   and T6 (`Tracker`, `Events`). Transcript writes go through
   `agent.OpenTranscript` with a redactor seeded with the token value
   and `WS_RUNNER_SECRET_NAMES`' values.
4. `testdata/fakeclaude`: a tiny Go program built in `TestMain` into
   `t.TempDir()`: reads stdin lines; on a user turn `hi` writes init +
   assistant + result; on `ask` writes a control_request and waits for the
   response; on `die` exits 3; on EOF exits 0; on SIGTERM waits
   `FAKECLAUDE_TERM_MS` then exits 143; writes its argv to
   `$FAKECLAUDE_ARGV`.

**Acceptance (A):** with fakeclaude: first start passes `--session-id`,
writes the prompt, reaches `idle` with one result, `status.json` has the
host pid, `conversation_started: true`, `token_source`; a resume passes
`--resume` and no prompt; an inbox `user` item reaches the process and a
second result follows; policy `ask` + no rule → `needs_approval` in
status, then an inbox `approve` item → `control_response` written and
state `working`; `approval_timeout` 100 ms → deny with `by: timeout`;
the stop file → stdin closed, exit recorded `stopped`; fakeclaude
ignoring SIGTERM for 2 s with `Grace`=100 ms, `KillWait`=200 ms → killed,
`stopped`; `die` → `Run` returns an error and `exit` stays nil; a canary
token from a token file appears in no file under the state dir.

**Do (B):**
5. **(removed by T9)** `ws runner claude [--resume] <id>` (hidden), like `newRunnerRunCmd`:
   loads the workspace and `run.toml`, refuses a run whose `kind` isn't
   `claude-headless`, builds `claudehost.Config` from `os.Environ()`,
   wires `a.claude`'s client as the starter, SIGTERM/SIGINT → ctx cancel →
   the host's stop sequence.
6. **(changed by T9: no `runner claude` argv, no inbox; the routes call
   the in-memory session)** `daemon`: `runnerArgs(id string, resume bool, kind string)` gives
   `["runner","claude",…]` for `claude-headless`; `spawn` reads the kind
   from `run.toml`. Routes `POST /v1/runners/{id}/send` and
   `POST /v1/runners/{id}/approve` (`readBodyUpTo` 64 KiB), writing an
   `InboxItem`; errors `workspace_not_found` (no run, or kind isn't
   headless), `session_not_running` (`Runners()` has no live entry),
   `usage` (empty text, empty request id). `daemon.Client.SendRunner(ctx,
   id, text string) error` and `ApproveRunner(ctx, id string, d
   session.Decision) error`.
7. **(removed by T9)** Makefile lint: allow `"runner", "claude"` where `"runner", "run"` is
   allowed.

**Acceptance (B):** supervisor tests with the moq starter: a
`claude-headless` run starts `runner claude <id>`, `--resume` on resume;
route tests: send writes one inbox file with the text, a 65 KiB body is
`usage`, a stopped run is `session_not_running`; `ws runner claude` on a
`ws` run fails with a clear error.

**Verify:**
```sh
go generate ./internal/claudehost ./internal/daemon && go build ./... && go test -p 2 ./internal/runner/ ./internal/claudehost/ && go test -p 2 ./internal/daemon/ ./internal/cli/ && make lint
```

---

## T8. Spawn, status in `ws`, the provider, and e2e (items 4, 5) — large

> **Changed by T9.** Built as written. T9 keeps spawn, the config keys,
> `lifetime`'s mapping and the provider, and changes: the spawn's wait
> for `status.json` (now written by the daemon's session, with the
> daemon's pid), `lifetime`'s mapping (adds `interrupted`), and e2e
> scenario "kill the host pid → resumed" (replaced by "stop the daemon
> mid-turn → interrupted, no resend, a send resumes"). The docs of step 6
> lose the host process and the inbox.

**Split point:** part A (steps 1-4) may be recorded `PASS` with part B
(steps 5-6) under `## Unfinished`.

**Files:** part A: `internal/config/runner.go` (+test),
`internal/cli/machine.go`, `internal/cli/headless_start.go`,
`internal/cli/headless_start_test.go`, `internal/cli/claude.go` (the
`--runner` flag on `ws claude`), `internal/lifetime/judge.go`,
`internal/lifetime/judge_test.go`, `internal/lifetime/lifetime.go`
(`RunnerClaudeHeadless = "claude-headless"`), `internal/session/claudeheadless.go`,
`internal/session/claudeheadless_test.go`, `internal/session/interfaces.go`
(+ `moq_test.go`). Part B: `e2e/claude/headless_test.go`,
`internal/cli/guides/ws-machine-spawn.md`, `ws-machine-wait.md`,
`docs/tools/ws-machine.md`, `docs/config.md`, `docs/state.md`,
`README.md` (one line under runners).

**Do (A):**
1. `config.RunnerClaudeHeadless = "claude-headless"`; `RunnerFor`
   returns it when configured; `[runner.roles.<role>]` gains optional
   `claude_policy`, `claude_allow`, `claude_deny`, `claude_tools` (strings
   / lists; validate the policy name).
2. `spawnRunner` accepts `claude-headless`; `--endpoint` with it is
   `usage`. `runMachineSpawnHeadless` + `startHeadlessAgent`
   (`headless_start.go`), design §5.6: new uuid v4, `run.toml` with
   `kind` and `[claude]` (policy from the role or `auto`; allow/deny =
   `claudehost.DefaultAllow/DefaultDeny` plus the role's; instructions =
   the role preamble the `--bg` path uses plus the three unattended lines;
   `idle_exit` 15 min; `approval_timeout` 10 min), `settings.json` via
   `claudehost.WriteSettings`, `RecordAgentSession` (`Kind: SessionRunner`,
   `RunnerSessionID: rn-…`, `Ref{"claude", uuid}`,
   `Runner: RunnerClaudeHeadless`, `Conversation: uuid`, `ConfigDir: ""`),
   `StartRunner`, wait for `status.json` (reuse `awaitRunnerStatus`). A
   failure after creation removes the workspace (as `startRunnerAgent`
   does). Output: `runner: "claude-headless"`, `session: <uuid>`,
   `model`.
3. `lifetime`: a record with `runner = "claude-headless"` is judged by
   the runner path (`r.runner`), with `Session.Runner =
   RunnerClaudeHeadless` and `Blocked` mapped from `status.json`'s state
   (`needs_approval` → approval, `signed_out`, `limited`, `failed`;
   `Detail` from `detail`).
4. `internal/session/claudeheadless.go`: `type ClaudeHeadless struct`
   implementing `session.Provider` over a consumer interface
   (`runnerDaemon`-like: `StartRunner`, `StopRunner`, `SendRunner`,
   `ApproveRunner`) and the state dir: `Status` reads `status.json`,
   `Events` reads `transcript.jsonl` from a byte offset cursor. `Start`
   returns `ErrUnsupported` (spawn does it in the CLI for now; note it).

**Acceptance (A):** spawn with a moq daemon writes `run.toml` (kind,
claude table, uuid), `settings.json` (0600) and a v3 record; prints the
JSON; `--endpoint x --runner claude-headless` is `usage`; judge maps each
extended state to the right `Blocked`; provider `Send` calls
`SendRunner`; `Events` returns events after the cursor.

**Do (B):**
5. `e2e/claude/headless_test.go` (tag `e2e`, `WS_E2E_CLAUDE=1`): the
   built `bin/ws` with its own temp `CONFIG_DIR` and daemon socket dir
   (`XDG_RUNTIME_DIR` in a temp dir), `ANTHROPIC_BASE_URL` → fake-anthropic
   in the daemon's env, `ANTHROPIC_API_KEY` unset, a canary token in a
   `WS_CLAUDE_TOKEN_FILE` (0600) — the fake accepts any bearer. Scenarios
   from design §10 rows (3)-(6): spawn with prompt `RESULT:PASS` → `ws
   machine wait` `outcome: pass`; a 401 fault → `outcome: signed_out`
   within 15 s; kill the host pid → resumed, a later `ws machine wait`
   still works **(replaced by T9)**; `grep -rF <canary>` over `CONFIG_DIR` and all captured
   `ws` stdout/stderr finds nothing. Stop the daemon with `ws daemon
   stop` against **its own temp** `CONFIG_DIR` only.
6. Docs and guides: `--runner claude-headless`, the new outcome values,
   `WS_CLAUDE_TOKEN_FILE` and the default token file, the role keys,
   the files under `state/<id>/runner/`, and that `claude agents`/`attach`
   don't show these children.

**Acceptance (B):** `make e2e-claude` passes in this pod; docs build no
broken links (`grep` the new anchors).

**Verify:**
```sh
go generate ./internal/session && go build ./... && go test -p 2 ./internal/config/ ./internal/lifetime/ ./internal/session/ && go test -p 2 ./internal/cli/ && make lint && make e2e-claude
```

---

## T9. Remove the host process: the daemon holds `claude`'s pipes, with finer resume (item 7) — large

Branch `feat/claude-headless-2` (on top of T8). Design §5.2, §5.3, §5.4,
§7, §8; ADR 0093 D2, D10.

**Split point:** part A (steps 1-5: the session in the daemon, the
marker, boot resume, with their unit tests) may be recorded `PASS` with
part B (steps 6-9: wiring out of `ws`, lifetime, e2e, docs) under
`## Unfinished`; the orchestrator then spawns part B on the same branch.

**Files:** part A: delete `internal/claudehost/host.go`, `host_test.go`,
`spool.go`, `spool_test.go`; new `internal/claudehost/session.go`,
`session_test.go`, `manager.go`, `manager_test.go`, `inflight.go`,
`inflight_test.go`; `internal/claudehost/interfaces.go` (+ regenerated
`moq_test.go`); `internal/claudehost/testdata/fakeclaude/main.go`;
`internal/runner/state.go` (+ test); `internal/session/session.go`
(+ test). Part B: `internal/daemon/supervisor.go`, `supervisor_test.go`,
`internal/daemon/server.go`, `server_test.go`, `internal/daemon/interfaces.go`
(+ `moq_test.go`), `internal/cli/daemon.go` (wiring, shutdown),
`internal/cli/runner.go`, `runner_test.go` (drop `ws runner claude`),
`internal/cli/headless_start.go` (+ test), `internal/cli/machine_wait.go`
(+ test), `internal/lifetime/lifetime.go`, `judge.go`, `judge_test.go`,
`Makefile` (lint), `e2e/claude/headless_test.go`,
`internal/cli/guides/ws-machine-wait.md`, `ws-machine-children.md`,
`ws-machine-logs.md`, `docs/tools/ws-machine.md`, `docs/state.md`,
`docs/tools/ws-daemon.md`, `README.md`. **Keep** unchanged in
substance: `token.go`, `env.go`, `settings.go`, `state.go` (`Tracker`),
`events.go`, `internal/claude/stream.go` and `headless.go`.

**Do (A):**
1. `runner.Status` gains `ChildPID int \`json:"child_pid,omitzero"\``,
   `ChildStartedAt time.Time \`json:"child_started_at,omitzero"\``,
   `Interrupted *session.Interrupted \`json:"interrupted,omitzero"\``
   (import cycle: if `runner` can't import `session`, define the struct
   in `runner` and alias it from `session`). `internal/session`: the
   `Interrupted` type and the `Status.ChildPID`, `Status.Interrupted`
   fields of design §5.1.
2. `inflight.go`: `type InFlight struct { Step int \`json:"step"\`; Since time.Time \`json:"since"\` }`;
   `func WriteInFlight(dir string, f InFlight) error` (atomic via
   `internal/atomicfile`, 0600, `inflight.json`); `func ReadInFlight(dir string) (*InFlight, error)`
   (nil, nil when absent); `func ClearInFlight(dir string) error`
   (absent is fine). No message text in the file.
3. `session.go`: `type Session` driven by one goroutine, built from
   `host.go`'s stdout loop, policy (§5.5), redaction, stream log and stop
   escalation:
   ```go
   type SessionConfig struct {
   	Files     runner.Files
   	Run       runner.Run
   	Dir       string            // workspace dir
   	RunnerEnv map[string]string // daemon env plus RunnerEnv (secrets.env)
   	ConfigDir string            // ws CONFIG_DIR, for the default token file
   	OwnerPID  int               // the daemon's pid, written as status.json pid
   	OwnerStartedAt time.Time
   	Grace, KillWait, ShutdownWait time.Duration // 5 s, 5 s, 10 s
   }
   func NewSession(cfg SessionConfig, starter headlessStarter, files fileReader, clock func() time.Time, log *slog.Logger) *Session
   // Open recovers the session at daemon boot or after Start (design §8
   // boot step) and leaves it idle with no claude, or starts the first
   // turn for a new run.
   func (s *Session) Open(ctx context.Context) error
   func (s *Session) Send(ctx context.Context, text string) error
   func (s *Session) Approve(ctx context.Context, d session.Decision) error
   // Stop is the person's stop: interrupt control_request, close stdin, Grace,
   // SIGTERM group, KillWait, SIGKILL group; exit = "stopped".
   func (s *Session) Stop(ctx context.Context) error
   // Shutdown is the daemon's: SIGTERM group now, ShutdownWait, SIGKILL; exit stays unset, the marker stays.
   func (s *Session) Shutdown(ctx context.Context) error
   ```
   Write the marker before every user line (prompt or `Send`), clear it
   on `result`. `Send` with no `claude` running starts it with
   `--resume` (or `--session-id` plus the prompt in the one resend case
   of design §8), records a `restart` event (`reason: "message"`), and
   clears `Interrupted`. A `claude` exit with a marker present →
   `interrupted` event (`reason: "claude_exited"`), status `idle`,
   `child_pid` 0, marker cleared; three exits before `system/init` in a
   row (backoff 5 s, 30 s, 2 min) → `exit = "failed"`. Idle exit as
   design §5.2.
4. `Open` at boot (design §8): if `child_pid` and `child_started_at`
   match a live process (`procs` reader from `internal/proc`), stop its
   group (SIGTERM, `ShutdownWait`, SIGKILL); then if `ReadInFlight`
   returns a marker and the conversation is on disk, append an
   `interrupted` event (`reason: "daemon_restart"`), set
   `status.json` `interrupted` and `state = "idle"`, `child_pid = 0`, and
   clear the marker. **Never** write the last user message again. If the
   conversation is not on disk, the next `Send` (or `Open` for a run whose
   only turn is the prompt) starts with `--session-id` and the prompt.
5. `manager.go`: `type Manager` holding `map[string]*Session` under a
   mutex: `Start(ctx, id)`, `Resume(ctx, id)` (= `Open`), `Send`,
   `Approve`, `Stop`, `Shutdown(ctx)` (every session in parallel, bounded
   by `ShutdownWait`), `Live(id) bool`. `fakeclaude` gains a `hold` turn
   (emits init and an assistant line, then waits until signalled) and a
   `$FAKECLAUDE_LOG` file recording every stdin line it read, so a test
   can assert that nothing was resent.

**Acceptance (A):** with fakeclaude: first start writes the marker
before the prompt line (assert file order through `$FAKECLAUDE_LOG` and a
`fileReader` moq) and clears it on the result; `Shutdown` during a `hold`
turn → SIGTERM to the group, `exit` nil, marker kept; a new `Session`'s
`Open` on that state dir → one `interrupted` event with `reason:
daemon_restart`, status `idle` with `interrupted.step` set, `child_pid`
0, marker gone, and `$FAKECLAUDE_LOG` of the next process shows **no**
copy of the held message; a following `Send("go on")` starts fakeclaude
with `--resume`, clears `interrupted` and reaches `idle` after the
result; `Open` with no marker → idle, no event; `Open` with a live stale
fakeclaude (pid + start time) stops it first; fakeclaude `die` mid-turn
→ `interrupted` with `reason: claude_exited`; three deaths before init →
`exit = "failed"`; `Stop` → interrupt control_request, stdin closed,
`exit = "stopped"`, marker removed; the T7 acceptance items that still apply (policy `ask`,
approval timeout, stop escalation, canary token in no file) are ported
from `host_test.go` to `session_test.go`.

**Do (B):**
6. `daemon`: the supervisor takes a `headlessSessions` consumer interface
   (`Start`, `Resume`, `Stop`, `Shutdown`, `Live`, `Send`, `Approve`; moq)
   implemented by `claudehost.Manager`. `spawn` for `kind =
   "claude-headless"` calls the manager instead of starting a process;
   `Reconcile` with `ResumeOnStart` calls `Resume` for each headless run
   whose `exit` is unset; `Watch`'s death handling skips headless runs
   (the session handles its own `claude`); `runnerArgs` loses its `kind`
   argument and the `runner claude` branch; `Deliver` and the inbox go,
   the `send` and `approve` routes call the manager; `Shutdown(keepRunners)`
   calls `Manager.Shutdown` whatever `keepRunners` says (it keeps `ws`
   runners only; say so in its doc comment and `docs/tools/ws-daemon.md`).
   `internal/cli/daemon.go` builds the manager with the daemon's pid and
   start time and `a.claude`'s client as the starter. Delete `ws runner
   claude` from `internal/cli/runner.go` and its tests. Makefile lint:
   back to `"runner", "run"` only.
7. `lifetime`: `BlockedInterrupted = "interrupted"`; a headless status
   with `interrupted` set maps to `Blocked{Reason: "interrupted", Detail:
   "the ws daemon restarted during turn <n>; the message was not resent"}`
   (or `"claude exited during turn <n>; …"`). `waitOutcome` returns
   `interrupted` for such a finished child without a verdict
   (`child_failed`, message as T1's). `ws continue <id>` by a person on an
   interrupted headless child sends `ContinueMessage` through
   `SendRunner`; the automatic pass doesn't.
8. `e2e/claude/headless_test.go`: replace "kill the host pid → resumed"
   with: spawn with a `slow_first_token` fault (`delay_ms` 30000) set on
   the fake, wait until `status.json` is `working`, `ws daemon stop`
   (its own temp `CONFIG_DIR` only), start the daemon again, assert
   `ws machine wait` reports `blocked.reason = "interrupted"`, the fake's
   `GET /requests` shows no request after the restart, then clear the
   fault, send `RESULT:PASS` through the daemon client (or `ws continue`
   for the temp config) and assert `outcome: pass`.
9. Docs and guides: the `interrupted` outcome and `blocked` reason; the
   files under `state/<id>/runner/` (`inflight.json`, no `inbox/`,
   `status.json`'s `pid` is the daemon's, `child_pid`); `ws daemon stop`
   ends headless turns; README's line links
   `docs/adrs/0093-agent-sessions.md` and `docs/design/agent-sessions/design.md`;
   `git mv docs/design/claude-headless/fake-anthropic.md docs/design/agent-sessions/`
   if a rebase left it under the old directory; grep for
   `claude-headless-runner`, `design/claude-headless` and `ws runner
   claude` across the repo (code comments included) and fix every hit.

**Acceptance (B):** supervisor tests with the moq manager: a
`claude-headless` run's `Start` calls `Manager.Start` and starts no
process; `Reconcile` calls `Resume` for an unfinished headless run and
not for one with `exit` set; `Shutdown(keepRunners=true)` still calls
`Manager.Shutdown`; route tests: send reaches `Manager.Send` with the
text, a 65 KiB body is `usage`, a run with `exit` set is
`session_not_running`; `ws runner claude` is an unknown command; judge
maps `interrupted`; `waitOutcome` gives `interrupted`; `make e2e-claude`
passes with the new scenario; `grep -rn 'claude-headless-runner\|design/claude-headless\|runner claude'`
finds nothing outside `docs/adrs/` history text.

**Verify:**
```sh
go generate ./internal/claudehost ./internal/daemon ./internal/session && go build ./... && go test -p 2 ./internal/runner/ ./internal/claudehost/ ./internal/session/ && go test -p 2 ./internal/daemon/ ./internal/lifetime/ && go test -p 2 ./internal/cli/ && make lint && make e2e-claude
```

---

## T10. A store interface in front of the session record (item 6) — small

Branch `feat/claude-headless-1` (PR-1, on top of T2). Design §3.1; ADR
0093 D11; ADR 0094 is why. **No behaviour change.**

**Files:** `internal/workspace/sessionstore.go`,
`internal/workspace/sessionstore_test.go`, `internal/workspace/session.go`,
`internal/workspace/session_test.go`, `internal/workspace/store.go` (the
field, set in `New`), `docs/state.md` (one sentence).

**Do:**
1. `sessionstore.go`: `SessionStore` (`Session(id) (Session, error)`,
   `Put(id string, sess Session) error`) and `FileSessionStore`
   (`NewFileSessionStore(stateDir string)`) exactly as design §3.1. The
   file store does only I/O: read `state/<id>/session` (`ErrNoSession`
   when absent), TOML-decode with unknown-key detection, write with
   `writeTOML` (temp file, rename, 0600). It owns the only reference to
   the file name `session`.
2. `workspace.Store` holds a `sessions SessionStore` field that `New`
   sets to the file store (`New`'s signature doesn't change; package
   tests replace the field, and a later store gets a constructor of its
   own). `Store.Session` keeps the version default (`0` →
   `formatVersion`), `checkVersion`, the unknown-key error and `check()`,
   applied to what the store returns; `RecordSession`,
   `RecordRunnerSession`, `RecordAgentSession` build the record and call
   `Put`; `Abandoned` goes through `Store.Session`. Remove
   `sessionPath` from `session.go`.
3. No caller outside `internal/workspace` changes: `cli`, `lifetime` and
   `find.go` keep using `Store`'s methods.

**Acceptance:**
- Every existing `internal/workspace` test passes unchanged.
- Version-1 (no `version`), version-2 runner and version-3 records
  written as bytes on disk read back through `Store.Session` as before
  (table test with the literal TOML).
- A `Store` with an in-memory `SessionStore` (a small test double, or
  moq) records and reads a session with no file under `state/<id>/`.
- `Store.Session` rejects a version-4 record and a `kind = "nope"` record
  returned by the in-memory store (checks run above the store).
- `grep -rn '"session")' internal --include=*.go | grep -v _test` finds
  only `sessionstore.go`.

**Verify:**
```sh
go build ./... && go test -p 2 ./internal/workspace/ ./internal/lifetime/ ./internal/cli/ && make lint
```

---

## Pinned values and things that break counts

- `workspace.sessionVersion` goes 2 → 3 (T2); tests that pin the version
  or the session record's bytes need updating.
- `ws list`/`children`/`wait` JSON gains `blocked` (T1): tests and the
  desktop's fixtures that compare whole objects must add `"blocked":null`.
  The desktop parses with serde without `deny_unknown_fields`, so it
  keeps working; it will show headless children with the Claude actions
  (attach, logs) that don't apply — a follow-up for the desktop, not this
  build.
- Daemon routes: two new routes (T7, kept by T9); any test listing routes counts them.
- `make lint`'s fake-import rule changes (T3); the `"runner", …` rule
  gains `claude` in T7 and loses it again in T9.
- `runner.Status` JSON gains `child_pid`, `child_started_at` and
  `interrupted` (T9, `omitzero`, so `ws` runner status is unchanged);
  a headless `status.json`'s `pid` becomes the daemon's (T9).
- `ws machine wait`'s `outcome` and `blocked.reason` gain `interrupted`
  (T9).
- Minimum Claude Code for headless: 2.1.337 (the measured version); T8's
  spawn checks `claude --version` with the existing version helper and
  fails with `claude_too_old` below it.
