# claude-headless: design

The design behind [ADR 0092](../../adrs/0092-claude-headless-runner.md).
Facts it relies on, with commands and outputs, are in
[constraints.md](constraints.md) (cited as **C§a** … **C§g**). The task
split is in [tasks.md](tasks.md).

## 1. Scope

Five items, in two PRs stacked on the design PR:

| # | Item | PR |
|---|---|---|
| 1 | `ws machine wait`, `children` and `logs` report blocked or signed-out `--bg` children instead of `missing` | PR-1 |
| 2 | A `ws`-owned session record: `Ref{Provider, ID}`, conversation uuid, runner and config dir, for every agent | PR-1 |
| 3 | A fake Anthropic Messages server in Go (`fake-anthropic`), next to fake-ollama | PR-1 |
| 4 | A provider-neutral session interface in the `ws` daemon and an opt-in `claude-headless` runner for unattended children | PR-2 |
| 5 | The token source and the minimal profile, measurable | PR-2 |

**Not in scope:** a conversation or attach view for people, a hand-off to
interactive `claude --resume`, moving `--bg` sessions, making headless the
default, #169 itself (§9 says how it fits), the `ws` runner or `--bg`
behind the new interface beyond item 1's status, macOS/Windows testing.

```
 ws machine spawn --runner claude-headless           ws machine wait / children / logs
        │ writes run.toml (kind=claude-headless),          │ read state/<id>/session (v3),
        │ session (v3), settings.json                      │ runner/status.json, transcript.jsonl
        ▼                                                  ▲
 ws daemon ── Supervisor.Start(id) ──► ws runner claude <id>   (the host, detached, own session)
   POST /v1/runners/{id}/send|approve      │  writes status.json, transcript.jsonl, stream.jsonl
        └─► runner/inbox/*.json ──────────►│  reads inbox/, stop
                                           ▼  stdin: stream-json user turns, control_responses
                                     claude -p --input-format stream-json --output-format stream-json
                                       --verbose --session-id|--resume <uuid> <profile flags>
                                     (own process group, cwd = workspace dir, cmd.Env built by the host)
```

## 2. Item 1: blocked and signed-out `--bg` children

**Today:** `parseAgents` keeps `state` but ws ignores it (ADR 0024) and
never reads `waitingFor`; `lifetime.stateOf` calls a session with a
process and no busy status `idle`; `ws machine wait` ends such a child
after two quiet polls with no result as `outcome: "missing"`.

**Change.** Read two more fields, never act on `state` for liveness (ADR
0024 still holds), and only use them to explain a quiet child.

`internal/claude/agents.go`:

```go
// StateFailed is a session Claude Code marks failed (2.1.337 docs).
const StateFailed State = "failed"

type Session struct {
	// … existing fields …
	// WaitingFor is `claude agents --json`'s waitingFor: "permission prompt",
	// "input needed", "sandbox request", "worker request", "dialog open",
	// or "" when absent. Any other text is kept as it is.
	WaitingFor string
}
```

`agentEntry` gains `WaitingFor string \`json:"waitingFor"\``.

`internal/lifetime/lifetime.go`:

```go
// Blocked says why an agent can't go on by itself; nil when it can.
type Blocked struct {
	Reason string // one of the Blocked* constants
	Detail string // the provider's own words, for people; never a secret
}

const (
	BlockedApproval  = "approval"   // a permission prompt or sandbox request
	BlockedInput     = "input"      // input needed, dialog open, worker request
	BlockedSignedOut = "signed_out" // not logged in, invalid token
	BlockedLimited   = "limited"    // usage or rate limit
	BlockedFailed    = "failed"     // the provider ended the session as failed
)

type Session struct {
	// … existing fields …
	Blocked *Blocked // nil unless the agent is blocked
}
```

Mapping for a `--bg` session, in `lifetime/judge.go` `describe`
(`func blockedOf(s *claude.Session) *Blocked`):

| `claude agents --json` | `Blocked` |
|---|---|
| `waitingFor` contains `login` or `sign` (case-insensitive) | `signed_out`, Detail = waitingFor |
| `waitingFor` = `permission prompt` or `sandbox request` | `approval` |
| `waitingFor` = `input needed`, `dialog open`, `worker request`, or any other non-empty text | `input` |
| `state` = `failed` | `failed` |
| `state` = `blocked`, `waitingFor` empty | nil (ADR 0024: a fresh idle session also reads `blocked`) |
| otherwise | nil |

The usage-limit check that `ws continue` already does
(`claude.Pool.UsageLimit`) is not added here: it reads transcripts and
costs a file read per session. `limited` comes only from the headless
host in PR-2.

**Outputs.** `machineWaitItemJSON` and `ws machine children`'s item gain
`"blocked": {"reason": "signed_out", "detail": "login required"}` or
`null`. `waitOutcome`:

```go
// waitOutcome is pending until a child finishes; then its result's
// outcome, else blocked's reason when it is blocked, else missing.
func waitOutcome(s *childState) string
```

So `outcome` gains the values `approval`, `input`, `signed_out`,
`limited` and `failed` (documented in `docs/design/machine-orch` reference
and `ws llm machine wait`). Exit code and error code are unchanged:
`child_failed`, with the message `<id> is blocked (<reason>: <detail>)
and recorded no verdict`. `ws machine logs` adds the same `blocked` field
and, for a `--bg` child Claude Code no longer lists, says `session not
listed by Claude Code` instead of `session not found`.

`ws llm machine` text: "outcome `signed_out` means the child's Claude
Code isn't signed in; tell a person, don't respawn".

## 3. Item 2: the session record (version 3)

`state/<id>/session` stays TOML and one file (ADRs 0023, 0027); version
3 adds fields written for **every agent**:

```toml
version = 3
kind = "claude"                       # unchanged meaning: shell | claude | runner
started_at = 2026-12-06T23:00:00Z
claude_session_id = "fe9beab7"        # --bg short id; "" for headless and runner
runner_session_id = ""                # ws runner's rn- id
provider = "claude"                   # "claude" | "ws"; "" for a shell
provider_session = "fe9beab7"         # the id Ref.ID holds: --bg short id, headless uuid, rn- id
runner = "claude-bg"                  # "claude-bg" | "claude-headless" | "ws"
conversation = "fe9beab7-022a-4e0f-875a-b183ded4c257"  # Claude's uuid ("" when unknown)
config_dir = ""                       # CLAUDE_CONFIG_DIR the session runs with; "" = the base
```

A headless session has `kind = "runner"` (it is supervised like one, ADR
0063), `runner_session_id = "rn-…"`, `provider = "claude"`,
`runner = "claude-headless"`, and `provider_session = conversation =` the
uuid ws chose.

`internal/workspace/session.go`:

```go
const sessionVersion = 3

// Ref names a session by its provider and the provider's id for it.
type Ref struct {
	Provider string // "claude", "ws"
	ID       string
}

type Session struct {
	Version         int         `toml:"version"`
	Kind            SessionKind `toml:"kind"`
	ClaudeSessionID string      `toml:"claude_session_id"`
	RunnerSessionID string      `toml:"runner_session_id,omitempty"`
	StartedAt       time.Time   `toml:"started_at"`
	Provider        string      `toml:"provider,omitempty"`
	ProviderSession string      `toml:"provider_session,omitempty"`
	Runner          string      `toml:"runner,omitempty"`
	Conversation    string      `toml:"conversation,omitempty"`
	ConfigDir       string      `toml:"config_dir,omitempty"`
}

// AgentSession is what an agent's start records beyond its kind.
type AgentSession struct {
	Kind            SessionKind
	ClaudeSessionID string // --bg only
	RunnerSessionID string // runner kinds only
	Ref             Ref
	Runner          string
	Conversation    string
	ConfigDir       string
}

// RecordAgentSession writes workspace id's version-3 session record,
// started now, through a temp file and a rename.
func (s *Store) RecordAgentSession(id string, a AgentSession) error

// Ref is the session's provider reference, derived for records older than
// version 3: claude → {claude, claude_session_id}, runner → {ws, runner_session_id}.
func (sess *Session) Ref() Ref
```

`RecordSession` and `RecordRunnerSession` stay (shell, and old callers);
`check()` accepts version 3, and for `kind = "runner"` with
`runner = "claude-headless"` requires `provider_session` to be a uuid.
Reading versions 1 and 2 is unchanged; an older `ws` refuses a version-3
record with its existing "newer version" error (a downgrade keeps those
workspaces but can't judge them).

**Writers.**
- `App.startAgent` (`internal/cli/claude.go`): after `Start`, records
  `Runner: "claude-bg"`, `Ref{"claude", started.ID}`,
  `Conversation: started.SessionID`, `ConfigDir: configDir`.
  `claude.Started` gains `SessionID string`, filled from the listing
  `findStarted` already reads (`agents --json`'s `sessionId`); empty when
  that listing didn't have it.
- `App.launchRunner` (`internal/cli/runner_start.go`): `Runner: "ws"`,
  `Ref{"ws", session}`.
- The headless start (PR-2, §5.6).

**Readers.** `lifetime.judge` dispatches on `Runner` when set (falling
back to `Kind` for older records): `claude-bg` → the `claude` path;
`ws` and `claude-headless` → the runner path. When `ConfigDir` is
recorded, `lifetime` passes it to the `Pool` calls that take a session
(`Respawn`, `Stop`, `Logs`, `Send`) through a new
`claude.Pool.WithRecordedDir(id, dir string)` that sets the route from the
record before the call, so ownership no longer depends on listing order.

`docs/state.md`'s session-record section lists the new fields.

## 4. Item 3: fake-anthropic

A deterministic, fault-injectable imitation of the Anthropic Messages
API, for running the **real `claude` binary** in tests without a login.
Built like fake-ollama (ADR 0067): `internal/fakeanthropic` (server),
`internal/fakeanthropic/fakecmd` (cobra), `cmd/fake-anthropic/main.go`. Test
tool only: `make fakes` builds it; never in releases.

**Endpoints** (API port):
- `POST /v1/messages` (stream and non-stream, SSE events
  `message_start`, `content_block_start`, `content_block_delta`
  (`text_delta`, `input_json_delta`), `content_block_stop`,
  `message_delta`, `message_stop`).
- `POST /v1/messages/count_tokens` → `{"input_tokens": <len(body)/4>}`.
- `GET /v1/models` → one page listing the configured models.
- Anything else → 404 `not_found_error`.

**Reply rules** (YAML, like fake-ollama's): match a regexp on the last
`role: "user"` message's text (text blocks and `tool_result` contents;
Claude Code 2.1.337 also sends a trailing `role: "system"` message, which
must be skipped, C§d), then reply with `text`, or a `tool_use` (`name`,
`input` as a template), or a scripted sequence keyed by the number of
assistant turns so far. Default rules ship in `testdata/default.yaml`:

| Last user text | Reply |
|---|---|
| contains `TOOL:<cmd>` | `tool_use` Bash `{"command": <cmd>}` |
| a `tool_result` follows a fake tool_use | text `done: <result, first 200 chars>` |
| `WRITE:<path>` | `tool_use` Write `{"file_path": <path>, "content": "x\n"}` |
| `RESULT:<verdict>` | `tool_use` Bash `{"command": "ws machine result <verdict> --file -"}` (lets e2e children finish) |
| anything else | text `ok` |

**Faults** (control API `PUT /faults`, as in fake-ollama, scoped by model
and count): `status` with a body and headers (`401` →
`authentication_error`; `429` with `retry-after` and
`anthropic-ratelimit-unified-status: rejected`,
`anthropic-ratelimit-unified-reset: <unix>`; `529` → `overloaded_error`),
`hang`, `slow_first_token`, `drop_after_events`.

**Control API** (second port): `GET /requests` (path, model, stream,
message count, tool names, system length, whether `x-api-key` or
`Authorization` was sent, never values), `PUT|GET|DELETE /faults`,
`POST /reset`.

**Process:** `fake-anthropic --addr 127.0.0.1:0 --control 127.0.0.1:0
--config <yaml> --ready-file <path>` writes `{"api":"…","control":"…"}`
to the ready file once both listen.

**Use:** `ANTHROPIC_BASE_URL=http://<api>` and `ANTHROPIC_API_KEY=fake`
(or `CLAUDE_CODE_OAUTH_TOKEN=fake` to exercise the token path),
`CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`, a fresh `CLAUDE_CONFIG_DIR`.
The e2e package `e2e/claude` (build tag `e2e`) skips unless
`WS_E2E_CLAUDE=1` and `claude` is on `PATH`; `make e2e-claude` sets it.

## 5. Item 4: the session interface and the headless runner

### 5.1 The interface (`internal/session`)

```go
package session

// Ref names a session: the provider and the provider's id for it.
type Ref struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
}

// State is a provider-neutral session state.
type State string

const (
	StateStarting      State = "starting"
	StateWorking       State = "working"
	StateIdle          State = "idle"
	StateNeedsApproval State = "needs_approval"
	StateSignedOut     State = "signed_out"
	StateLimited       State = "limited"
	StateStopped       State = "stopped"
	StateFailed        State = "failed"
)

// Spec is what a session starts from.
type Spec struct {
	Workspace   string            // workspace id
	Dir         string            // working directory: the workspace dir (ADR 0091)
	Prompt      string            // the first user turn
	Model       string            // provider model name or alias; "" for the default
	Role        string            // role name, "" for none
	Policy      Policy            // what may run unattended
	Tools       []string          // built-in tools offered; nil = the provider's profile default
	Instructions string           // ws's own instructions, appended to the provider's system prompt
	Env         map[string]string // extra environment (#169 later); never secrets from ws's own stores
}

// Policy is a permission policy for unattended sessions.
type Policy struct {
	Mode    string   // "auto" (default), "accept-edits", "bypass", "ask"
	Allow   []string // permission rules, e.g. "Bash(go test *)"
	Deny    []string
	Timeout time.Duration // for "ask": deny after this long unanswered; 0 = 10 min
}

// Message is one user turn.
type Message struct {
	Text string `json:"text"`
}

// Decision answers an approval request.
type Decision struct {
	RequestID string `json:"request_id"`
	Allow     bool   `json:"allow"`
	Message   string `json:"message"` // shown to the agent on deny
}

// Status is a session's state now.
type Status struct {
	Ref          Ref        `json:"ref"`
	State        State      `json:"state"`
	Detail       string     `json:"detail"`        // the provider's words for State, never a secret
	PID          int        `json:"pid"`           // the host's pid, 0 without one
	Turns        int        `json:"turns"`         // results seen
	Pending      *Approval  `json:"pending"`       // the approval being waited on, if any
	Usage        Usage      `json:"usage"`
	ProfileTokens int       `json:"profile_tokens"` // first request's input+cache tokens; 0 until known
	TokenSource  string     `json:"token_source"`   // "env", "file", "cli-login"
	ResetsAt     *time.Time `json:"resets_at"`      // for limited, when known
	UpdatedAt    time.Time  `json:"updated_at"`
}

type Approval struct {
	RequestID string         `json:"request_id"`
	Tool      string         `json:"tool"`
	Input     map[string]any `json:"input"` // redacted
	Since     time.Time      `json:"since"`
}

type Usage struct {
	InputTokens, OutputTokens, CacheCreationTokens, CacheReadTokens int
	CostUSD float64
}

// Provider runs sessions of one kind.
type Provider interface {
	Name() string
	Start(ctx context.Context, spec Spec) (Ref, error)
	Resume(ctx context.Context, ref Ref) error
	Send(ctx context.Context, ref Ref, msg Message) error
	Approve(ctx context.Context, ref Ref, d Decision) error
	// Stop ends the session's process; the conversation is kept unless
	// opts.Discard.
	Stop(ctx context.Context, ref Ref, opts StopOptions) error
	Status(ctx context.Context, ref Ref) (Status, error)
	// Events reads the neutral event log from cursor (0 = start) and
	// returns the next cursor.
	Events(ctx context.Context, ref Ref, cursor int64, limit int) ([]Event, int64, error)
}

type StopOptions struct {
	Grace   time.Duration // close stdin, wait this long before SIGTERM; 0 = 30 s
	Discard bool
}

// Errors callers test with errors.Is.
var (
	ErrNoSession   = errors.New("no such session")
	ErrNotRunning  = errors.New("the session has no process")
	ErrNoApproval  = errors.New("no approval is pending with that id")
	ErrUnsupported = errors.New("the provider doesn't support this")
)
```

`Event` is `agent.Event` (time, step, kind, payload) so `ws machine logs`
reads both runners the same way; §5.4 lists the kinds.

The `claude-headless` provider (`internal/session/claudeheadless.go`)
implements it over the daemon client (`Start`/`Resume`/`Stop` →
`/v1/runners/{id}/start|stop`; `Send`/`Approve` → the new routes;
`Status`/`Events` → the files). It is the only provider in PR-2; wrapping
the `ws` runner and `--bg` is later work (Status for `--bg` is item 1).

### 5.2 The host: `ws runner claude <id>`

A hidden subcommand beside `ws runner run`, started only by the daemon's
supervisor (lint rule: `"runner", "claude"` only in `internal/daemon` and
`internal/cli`). Code in `internal/claudehost`; the process start is in
`internal/claude/headless.go` (lint: `exec.Command("claude")` only in
`internal/claude`).

Life of one host:

1. Read `run.toml` (`kind = "claude-headless"`, `[claude]` table, §5.3),
   the session record and `settings.json`. Resolve the token (§6.1).
2. Write `status.json` with its pid (the supervisor's start handshake).
3. Start `claude` with the profile (§6.2): `--resume <uuid>` when the
   conversation exists, which is when `status.json` has
   `conversation_started: true` (a turn finished) or claude's transcript
   `<config dir>/projects/*/<uuid>.jsonl` is on disk; otherwise
   `--session-id <uuid>`. cwd = the workspace dir; `cmd.Env` from §6.1;
   `SysProcAttr.Setpgid` (unix) / new process group (Windows). claude's
   `init` alone does not count: it comes before the first turn is on disk,
   and a host killed in that gap starts fresh.
4. First start only (no conversation yet): write the prompt from
   `run.toml` as the first user turn. On a resume after a crash, write
   nothing until the inbox has a message (the conversation is already
   there).
5. Loop until stop or exit:
   - read one stdout line (max 8 MiB, longer lines are logged as
     `stream_overflow` and skipped), append it to `stream.jsonl`
     (redacted, rotated at 32 MiB to `stream.1.jsonl`), parse it, write
     the neutral event(s) to `transcript.jsonl`, update the status;
   - every 250 ms: take inbox files in name order (§5.3), write each as a
     stdin line, then delete it; check the `stop` file;
   - for a `control_request` `can_use_tool`: apply the policy (§5.5).
6. Stop: close stdin (the current turn finishes, C§f F1); after the
   grace (30 s) SIGTERM the group; after 10 s SIGKILL the group (never
   SIGKILL `claude` alone: it orphans tool processes, C§f F5). Record
   `exit = "stopped"`.
7. `claude` exited by itself: exit 0 after stdin was closed is normal; any
   other exit records `exit_message` (last stderr lines, redacted) and the
   host exits 1 **without** setting `exit`, so the supervisor resumes it
   with its backoff (5 s, 30 s, 2 min) and then marks it `crashed` (ADR
   0068). Exit 1 on `No conversation found` is not retried: the host sets
   `exit = "failed"`, `detail = "conversation missing in <config dir>"`.

**Idle exit.** After a `result` with no inbox message and no pending
approval for `idle_exit` (default 15 min; `0` = never), the host closes
`claude`'s stdin, lets it exit, and stays as a ~10 MiB Go process with
state `idle` and no `claude` child; the next inbox message restarts
`claude` with `--resume`. This keeps a finished child that nobody has
removed from holding ~206 MiB (C§f F8). Background shells the agent
started die then; unattended children that are done don't need them.

### 5.3 Files

All under `state/<id>/runner/` (the runner's directory, ADR 0063),
directories 0700, files 0600, written atomically where noted:

| File | Writer | Content |
|---|---|---|
| `run.toml` | spawn | `kind = "claude-headless"` (new field; empty means the `ws` runner), `session = "rn-…"`, `role`, `parent`, `prompt`, `created_at`, `pass`/`fail` verdicts, and a `[claude]` table: `conversation` (uuid), `config_dir` (`""` = base), `model`, `tools` (list), `policy` (mode), `allow`, `deny`, `approval_timeout`, `idle_exit`, `instructions` (the text for `--append-system-prompt`) |
| `settings.json` | spawn, re-written by the host at each start | `--settings` file, §6.2 |
| `status.json` | host (atomic) | `runner.Status` (existing fields) plus `provider`, `conversation`, `conversation_started`, `state` extended with `needs_approval`, `signed_out`, `limited`, `failed`, `detail`, `pending`, `profile_tokens`, `token_source`, `resets_at`, `turns` |
| `transcript.jsonl` | host (append) | neutral events, §5.4 |
| `stream.jsonl` | host (append, rotated) | raw stream-json lines, redacted |
| `runner.log` | host stderr (the supervisor's `logPath`) | the host's own slog JSON |
| `inbox/<unix-nanos>-<seq>.json` | daemon routes (write temp, rename) | `{"type":"user","text":"…"}` or `{"type":"approve","request_id":"…","allow":true,"message":""}` |
| `stop` | `Supervisor.Stop` (existing) | presence requests a stop |

`runner.Status` grows the fields above with `omitzero`; the `ws` runner
leaves them empty, so its JSON is unchanged.

### 5.4 Events (`transcript.jsonl`)

Same line shape as the `ws` runner's (`time`, `step`, `kind`, payload
fields); `step` counts results. Every string is passed through the
redactor (ADR 0066) before writing.

| `kind` | From stream-json | Fields |
|---|---|---|
| `start` | `system/init` (first per process) | `provider: "claude"`, `model`, `conversation`, `resume` (bool), `tools` (names), `mcp_servers` (names), `permission_mode`, `claude_version` |
| `user` | a line the host wrote | `text` (first 2 KiB) |
| `response` | `assistant` | `content` (text blocks joined, first 8 KiB), `tool_calls` [{`id`,`name`,`arguments` (first 2 KiB)}] |
| `tool_result` | `user` with `tool_result` blocks | `id`, `ok` (`!is_error`), `bytes`, `text` (first 2 KiB) |
| `permission_denied` | `system/permission_denied` | `tool`, `id`, `message` |
| `approval_request` | `control_request` `can_use_tool` | `request_id`, `tool`, `input` (first 2 KiB), `blocked_path` |
| `approval` | the host's `control_response` | `request_id`, `allow`, `by` (`policy`, `person`, `timeout`) |
| `retry` | `system/api_retry` | `attempt`, `max`, `status`, `error`, `wait_ms` |
| `result` | `result` | `subtype`, `is_error`, `num_turns`, `stop_reason`, `terminal_reason`, `api_error_status`, `api_error_type`, `usage`, `cost_usd`, `denials` (count), `text` (first 2 KiB) |
| `blocked` | derived (§7) | `state`, `detail` |
| `restart` | the host after a supervisor resume | `restarts`, `reason` |
| `exit` | the host | `reason` (`stopped`, `failed`, `crashed`, `idle_exit`), `code`, `message` |

Unknown stream-json types are kept in `stream.jsonl` only.

### 5.5 Approvals by policy

| Policy (`[claude] policy`) | Flags | On a request |
|---|---|---|
| `auto` (default for unattended roles) | `--permission-mode auto --permission-prompts none` | none arrives; risky actions are denied by Claude Code (`permission_denied` event) |
| `accept-edits` | `--permission-mode acceptEdits --permission-prompts none` | edits in the workspace run; other approvals denied |
| `bypass` | `--permission-mode bypassPermissions` | everything runs (only for roles the owner marks; refused for roles that push) |
| `ask` | `--permission-mode default --permission-prompt-tool stdio` | the host answers `allow` if the tool+input matches an `allow` rule, `deny` if it matches `deny`, else parks the session `needs_approval` until `Approve` or `approval_timeout` (then deny, `by: timeout`) |

`allow`/`deny` rules are always also written to `settings.json`
`permissions`, which Claude Code applies itself under every policy (C§a).
Default allow list for unattended roles (owner to confirm):
`Bash(git *)`, `Bash(go *)`, `Bash(make *)`, `Bash(ws machine *)`,
`Bash(gh *)`, `Bash(jq *)`, `Read`, `Edit`, `Write`, `Glob`, `Grep`;
default deny: `Bash(ws restart*)`, `Bash(claude daemon*)`,
`Bash(pkill -f*)`, `Bash(git push --force*)`.

Auto mode with a real login is unverified (C§c S1-S3: against the fake
its safety check reports itself unavailable and denies risky commands).
The first measured runs (§11) check it; if it fails there, the default
becomes `accept-edits` plus the allow list.

### 5.6 Spawn and the daemon

- `ws machine spawn --runner claude-headless …` (also `ws claude
  --runner claude-headless` for people, and `[runner.roles.<role>]
  runner = "claude-headless"`). `config.RunnerClaudeHeadless =
  "claude-headless"`; `spawnRunner` accepts it. After `--`, the prompt
  and only `--model <m>` (like `--runner ws`).
- `startHeadlessAgent` (`internal/cli/headless_start.go`): create the
  workspace (no overlay, no trust write: `-p` doesn't gate on trust and
  ADR 0091 already limits ws to dirs under the root), pick a uuid
  (`crypto/rand`, v4), write `run.toml` and `settings.json`, record the
  session (v3), call `StartRunner`, wait for `status.json`. JSON output:
  `machineSpawnJSON` with `runner: "claude-headless"`,
  `session: "<uuid>"`.
- Daemon: `runnerArgs` reads `run.toml`'s `kind` and starts
  `ws runner claude [--resume] <id>` for `claude-headless`. New routes:
  `POST /v1/runners/{id}/send` (`{"text":"…"}`, 64 KiB max) and
  `POST /v1/runners/{id}/approve` (`Decision`), both writing an inbox
  file; `workspace_not_found` for an id without a headless run;
  `session_not_running` when the host is gone (the caller resumes first).
  `daemon.Client.SendRunner` and `ApproveRunner`.
- `lifetime`: `judge` for `runner = "claude-headless"` reads the runner
  state as for `ws` runners, then maps `status.json`'s extended state to
  `Blocked` (§7). `Session.Runner = "claude-headless"`.
- `ws machine logs` for such a child prints `transcript.jsonl` events
  (unchanged code path) and `runner: "claude-headless"`.
- `ws continue` (usage limits): for a `claude-headless` child in
  `limited`, it sends `ContinueMessage` through `SendRunner` once
  `resets_at` has passed, instead of typing into a PTY.

## 6. Item 5: token source and the minimal profile

### 6.1 Token source and the child's environment

`internal/claudehost/token.go`:

```go
// Source says where a credential came from; never the value.
type Source string

const (
	SourceEnv      Source = "env"       // ANTHROPIC_API_KEY or CLAUDE_CODE_OAUTH_TOKEN in the host's env
	SourceFile     Source = "file"      // WS_CLAUDE_TOKEN_FILE or the default file
	SourceCLILogin Source = "cli-login" // none: the CLI's own login
)

// DefaultTokenFile is CONFIG_DIR/state/.claude-oauth-token (a dot name
// can never be a workspace id).
func DefaultTokenFile(configDir string) string

// Resolved is the credential for one claude start. Name and Value are ""
// when the env already holds one, or there is none.
type Resolved struct {
	Source  Source
	Name    string // "CLAUDE_CODE_OAUTH_TOKEN" when read from a file
	Value   string
	Warning string // e.g. a group-readable WS_CLAUDE_TOKEN_FILE; never the value
}

// ResolveToken picks the credential for one claude start. env is the
// host's environment.
func ResolveToken(env map[string]string, configDir string, files fileReader) (Resolved, error)
```

Order: (1) `ANTHROPIC_API_KEY` or `CLAUDE_CODE_OAUTH_TOKEN` already in the
host's env (the daemon's env, or `secrets.env` through `RunnerEnv`, ADR
0085) → `SourceEnv`, nothing to add. (2) `WS_CLAUDE_TOKEN_FILE` set → that
file; missing or unreadable is an error (`token_file_unreadable`, the
start fails: a person pointed at it on purpose). (3) the default file if it
exists. (4) `SourceCLILogin`.

File rules: a regular file (symlinks followed once, as k8s secret mounts
use them), at most 4 KiB, first line trimmed, not empty; refused when
writable by group or others; the **default** file is also refused when
readable by group or others (it must be 0600), while a `WS_CLAUDE_TOKEN_FILE`
that is group/other-readable is used with a warning in `runner.log`
(k8s mounts default to 0644 unless `defaultMode: 0400`). Errors name the
path and the rule, never content.

The child's env (`func ChildEnv(host map[string]string, r Resolved, configDir, workspace string) []string`):
the host's env minus every name in `WS_RUNNER_SECRET_NAMES` except
`ANTHROPIC_API_KEY` and `CLAUDE_CODE_OAUTH_TOKEN`, minus
`WS_RUNNER_SECRET_NAMES` and `WS_CLAUDE_TOKEN_FILE`; plus
`WS_RUNNER=claude-headless`, `WS_WORKSPACE=<id>`,
`CLAUDE_CONFIG_DIR=<dir>` when not the base, the token name if resolved
from a file, and `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC` only if the
operator set it. Claude Code hides `CLAUDE_CODE_OAUTH_TOKEN` from the Bash
tool and hooks (C "Token source" K4, K5). The value is never logged: `runner.log` and
`status.json` carry `token_source` only, and a unit test greps every
written file for a canary token.

`CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR` works (C "Token source" K3) and would keep the
token out of `/proc/<pid>/environ`, but it is undocumented; not used now,
listed as a follow-up.

### 6.2 The profile

`internal/claude/headless.go`:

```go
// HeadlessSpec is one headless claude start.
type HeadlessSpec struct {
	Dir          string
	Conversation string // uuid
	Resume       bool   // --resume instead of --session-id
	Model        string
	Tools        []string // --tools=<a,b,…>; nil = DefaultHeadlessTools
	SettingsFile string
	Instructions string // --append-system-prompt; "" = none
	PermissionMode string // "auto", "acceptEdits", "bypassPermissions", "default"
	PromptsNone  bool     // --permission-prompts none
	PromptTool   bool     // --permission-prompt-tool stdio
	Env          []string
}

// DefaultHeadlessTools is the built-in tool set of the minimal profile.
var DefaultHeadlessTools = []string{"Bash", "Read", "Edit", "Write", "Glob", "Grep"}

// HeadlessArgs is claude's argv after the binary for spec.
func HeadlessArgs(spec *HeadlessSpec) []string

// HeadlessProcess is a running headless claude.
type HeadlessProcess struct {
	PID    int
	Stdin  io.WriteCloser
	Stdout io.ReadCloser
	Stderr io.ReadCloser
	wait   func() error
}

// StartHeadless starts claude per spec in its own process group.
func (c *Client) StartHeadless(ctx context.Context, spec *HeadlessSpec) (*HeadlessProcess, error)

// Wait waits for the process and returns its exit code.
func (p *HeadlessProcess) Wait() (int, error)
```

`HeadlessArgs` always emits, in this order:

```
-p --input-format stream-json --output-format stream-json --verbose
--setting-sources= --strict-mcp-config --disable-slash-commands
--tools=Bash,Read,Edit,Write,Glob,Grep
--settings <state/<id>/runner/settings.json>
[--model <m>]
[--append-system-prompt <instructions>]       (first start only; later starts reuse the snapshot, C§e R2)
--permission-mode <mode> [--permission-prompts none | --permission-prompt-tool stdio]
(--session-id <uuid> | --resume <uuid>)
```

Never `--bare`, `--system-prompt`, `--dangerously-skip-permissions`,
`--no-session-persistence` or a prompt argument (the prompt goes on stdin;
`--tools` is variadic and would swallow it, C§a). `--tools=` is joined
with commas.

`settings.json` (written by `internal/claudehost/settings.go`
`WriteSettings(path string, s Settings) error`, atomic, 0600):

```json
{
  "autoMemoryEnabled": false,
  "permissions": {"allow": ["Bash(git *)", "…"], "deny": ["Bash(ws restart*)", "…"]},
  "hooks": {},
  "env": {}
}
```

`hooks` is where ws adds its own hooks later; `env` is #169's (§9).

The `ws` instructions for `--append-system-prompt` are the role's prompt
preamble that `--bg` children get today through the first message, plus
three lines: you are unattended; nothing can answer a permission prompt;
finish with `ws machine result`. The task prompt itself is the first user
turn, as today.

### 6.3 Measuring the profile

- Every session records `profile_tokens` in `status.json` from its first
  `result`'s `usage` (`input_tokens + cache_creation_input_tokens +
  cache_read_input_tokens`) and the `start` event's tool and MCP names.
  `ws machine wait` shows it under `claude_headless.profile_tokens`.
- `make measure-profile` runs `scripts/measure-profile.sh`: against
  `fake-anthropic` by default (characters of the first request body, per
  flag set, like C§b's table); with `REAL=1` against the user's own login
  (Haiku, eight short requests, as the owner's `measure-minimal.sh` did),
  printing tokens. The script never prints a credential and refuses to
  run with `REAL=1` unless `claude -p` works.

Measured so far (C§b): 53 110 → 21 552 request characters on the fake;
30 945 → 21 539 (B) and 5 316 (C) tokens on the real API. The profile's
real-token figure is the owner's first `REAL=1` run.

## 7. Status → ws outcomes

The host derives `status.json`'s `state` from events; `lifetime` maps it
to its `State` and `Blocked`, and `ws machine wait` to `outcome`:

| Host state | Set when | Cleared when | `lifetime.State` | `Blocked.Reason` | `wait` outcome when quiet and no verdict |
|---|---|---|---|---|---|
| `starting` | host started, before `system/init` | `system/init` | starting | | (not quiet) |
| `working` | a user turn written, `system/init`, `assistant`, `user` | `result` | working | | (not quiet) |
| `idle` | `result` with `is_error: false` | next user turn | idle | | `missing` (as today) |
| `needs_approval` | `control_request` not answered by policy | answer, timeout | idle | `approval` | `approval` |
| `signed_out` | `api_retry` with `error_status` 401 or 403; `result` text `Not logged in` or `Invalid API key`; `assistant.error = "authentication_failed"` | next successful `result` | idle | `signed_out` | `signed_out` |
| `limited` | `result` with `api_error_status` 429, or a usage-limit `result` (`usage_limit_reached`, `resetsAt` → `resets_at`) | next successful `result` | idle | `limited` | `limited` |
| `failed` | `exit = failed` (conversation missing, token file unreadable), or `crashed` from the supervisor | resume by a person | stopped | `failed` | `failed` |
| `stopped` | `exit = stopped` | resume | stopped | | `missing` |

A child with a verdict reports its verdict whatever its state.
`signed_out` is set on the **first** 401 retry, not after Claude Code's
ten retries (three minutes, C§d), and the host then closes stdin so the
retries stop. `ws machine wait`'s outcome for a blocked child ends the
wait like `missing` does today, with `child_failed` and the reason.

## 8. Restart and resume

| Event | What happens |
|---|---|
| `ws` daemon restarts or upgrades | Hosts are detached (own session, ADR 0068's starter), keep running and keep `claude`'s pipes; the new daemon's `Reconcile` adopts them by `status.json` pid and start time |
| Host crashes | `claude` gets EOF on stdin, finishes its turn and exits (C§f F1); the supervisor sees the host dead and resumes it (`ws runner claude --resume`), which starts `claude --resume <uuid>`; 3 tries with backoff, then `crashed` |
| `claude` crashes | the host exits 1 without `exit`; same as above |
| Reboot | the daemon starts (autostart, ADR 0068) and `Reconcile` resumes every headless run whose `exit` is unset (`ResumeOnStart`), with `--resume <uuid>`; nothing is sent until the inbox has a message, except a resume of a run that never got its `result` for the first turn: then the host writes `ContinueMessage`-like text "You were interrupted by a restart; carry on with your task." |
| Person stops it (`ws stop`, `ws machine rm`) | `Supervisor.Stop` writes `stop`; the host drains (stdin close, 30 s, SIGTERM, 10 s, SIGKILL group) |
| Config dir moved or wiped | `No conversation found` → `failed`, not retried |

Resuming always re-passes every profile flag (Claude Code doesn't keep
them, docs) except `--append-system-prompt`, whose first text is kept by
the snapshot anyway.

## 9. How #169 (env vars) fits

#169 phase 1 builds a resolver and writes `state/<id>/claude-settings.json`
for `--bg`. For headless children:

- **Env** goes into `cmd.Env` directly: the host merges the resolved
  variables into `ChildEnv` at every start and resume, and a tombstone
  is a deletion. That is exact for `claude`, its hooks, MCP servers and
  the Bash tool (C§e R2 shows a resumed process's tool seeing the new
  env), so #169's task 1.11 (the `CLAUDE_ENV_FILE` unset hook) is never
  needed on this path.
- **The settings file** stays the one `--settings` file per session: for
  headless it is `runner/settings.json` above, and #169's `Materialize`
  writes its `env` block there too (`--setting-sources ''` doesn't drop
  it, C§a A1). Either channel works; the design uses `cmd.Env` for values
  and keeps `env` in the file empty, so secrets never land in a file
  beyond the vars store itself.
- **Reserved names** in #169's list must add `WS_CLAUDE_TOKEN_FILE`.
- **ADR number:** the env study's ADR must be renumbered from 0091 to
  0093 or later (0091 and 0092 are taken).

The `Spec.Env` field is the hook for this; PR-2 passes nothing through it.

## 10. Test strategy

| Level | What | Where |
|---|---|---|
| Unit | `blockedOf` mapping; `waitOutcome`; record v3 round trip and `Ref()` for v1/v2; stream-json parser over fixtures copied from C§c/d/e (init, assistant, user, result success/429/401, permission_denied, control_request, api_retry); `HeadlessArgs` golden argv for each policy; `ResolveToken` order and file rules; `ChildEnv`; settings JSON; state machine of §7; inbox ordering; stop sequence with a fake process | each package's `_test.go`, moq mocks from `interfaces.go` |
| Host with a fake `claude` | a Go test binary (`internal/claudehost/testdata/fakeclaude`, built in `TestMain`) that speaks stream-json from a script: emits init, echoes turns, emits a control_request, exits on EOF, ignores SIGTERM for N ms | `internal/claudehost/host_test.go` |
| Fake server | fake-anthropic's own tests (rules, faults, SSE framing, control API) | `internal/fakeanthropic` |
| Real binary, hermetic | `e2e/claude` (tag `e2e`, `WS_E2E_CLAUDE=1`): real `claude` against `fake-anthropic`: (1) minimal profile request size below 25 000 chars and no `CLAUDE.md`/skills/MCP markers; (2) a `TOOL:` turn round trip; (3) `ws machine spawn --runner claude-headless` with a built `ws` and its own daemon in a temp `CONFIG_DIR`, child finishes with `RESULT:PASS`, `ws machine wait` gives `pass`; (4) a 401 fault gives `outcome: signed_out` within 15 s; (5) kill the host, it resumes and the conversation continues; (6) a canary token from a `WS_CLAUDE_TOKEN_FILE` appears in no file under `CONFIG_DIR` and no `ws` output | `make e2e-claude` |
| Owner-run | `make measure-profile REAL=1`; one `ws machine spawn --runner claude-headless` on the owner's own login; resuming with the real token after a daemon restart | §11 |

Nothing in CI calls Anthropic. CI runs unit tests and, when `claude` is
installed on the runner, `make e2e-claude`; otherwise the e2e package
skips with a message.

## 11. Rollout and the gate to default

1. **PR-1** (items 1-3) merges first; it changes only status, records and
   test tools. Nothing starts differently.
2. **PR-2** (items 4-5) merges with `claude-headless` opt-in only.
3. **Owner checks** (each a short note in the PR):
   a real `setup-token` token in `WS_CLAUDE_TOKEN_FILE` runs one child;
   the CLI login (no token) runs one child; `make measure-profile REAL=1`;
   `--permission-mode auto` with the real login denies a `curl | sh` and
   allows `go test` (else switch the default policy, §5.5).
4. **Measured runs** (ADR 0071 rule 4): the same orchestrated build
   (one design, about 6 implementer and reviewer tasks) twice, once with
   every child on `--bg`, once on `claude-headless`, same models. Record
   per child: verdict, wall time, tokens, cost, denials, blocked states,
   restarts; per run: merged PR or not, reviewer rounds.
   **Gate:** headless success rate (verdicts `PASS`/`APPROVED` on the
   first try) no worse than `--bg`, no child lost to a status `ws`
   couldn't explain, median tokens per child no worse, and zero token
   leaks in a canary sweep. Then a new ADR makes it the default for
   unattended children, `--bg` stays available, and the D2/D3 phases
   (people's view, removing overlay daemons) can start.
5. **Drain:** after the default flips, existing `--bg` children run out
   on the Claude daemon; nothing converts them. `ws llm` keeps describing
   `claude logs`/`attach` for `--bg` children until none are left.

## 12. Risks

- stream-json and `--permission-prompt-tool stdio` change between Claude
  Code versions: the parser keeps unknown events, the minimum version
  check (`internal/claude/version.go`) gains a headless minimum
  (2.1.337), and the e2e package pins the shapes it relies on.
- Auto mode headless on a real login is unverified (§5.5 fallback).
- Losing the user's skills, hooks and `CLAUDE.md` may change agent
  quality; the measured runs are the check.
- A process per live session at ~206 MiB; idle exit bounds it.
