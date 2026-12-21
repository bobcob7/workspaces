# run-and-fork: `ws machine run` and `--fork`

Status: design, 2026-12-21, on `main` at `0db5ab5e`. Builds on
[ADR 0093](../../adrs/0093-agent-sessions.md),
[ADR 0096](../../adrs/0096-agent-comms.md),
[agent-sessions](../agent-sessions/design.md) and
[agent-comms](../agent-comms/design.md).

Evidence labels: **[probe]** = run for this document (section 2.3),
**[code]** = read in this checkout, not run, **[assumed]** = neither.

## 1. Problem

Delegating to a headless child takes four commands (`spawn`, `wait`, read the
report, `rm`), and the child starts knowing only its prompt. A Claude Code
subagent takes one call, returns its answer in the tool result, cleans up, and
can inherit the caller's conversation.

The owner decided on a synchronous call that spawns, blocks, prints the verdict
and final text, and removes the child, plus `--fork` to seed the child from the
caller's conversation.

**Recommendation in brief**

1. `ws machine run` composes the existing spawn, wait and rm. It reuses the
   `wait` outcomes and adds one, `answered`.
2. A clean run is removed. A run that is waiting, timed out, cancelled or holds
   unsaved git work is kept, and `run --attach <id>` picks it up again.
3. `--fork` runs `claude --resume <parent> --fork-session --session-id <child>`.
   This works today, from another directory and in the middle of a tool call.
4. The child gets its own checkout, by default at the caller's `HEAD`. Sharing
   the caller's directory is deferred: today it would record the *parent's*
   verdict (section 3.5).
5. Cancel needs a daemon-side lease. The CLI gets about a second after SIGTERM,
   and a stop can take ten.

## 2. Current behaviour

### 2.1 Spawn, wait, rm

| Fact | Where |
|---|---|
| Headless spawn creates the workspace, picks the uuid, writes `run.toml`, records the session, asks the daemon to start it | `internal/cli/headless_start.go:118`, `:201` |
| Its appended system prompt says to finish with `ws machine result` | `headless_start.go:33` |
| `wait` polls every 5 s through `lifetime.List`; default timeout 60 min | `internal/cli/machine_wait.go:27`, `:30`, `:234` |
| A child is finished when quiet and it has a verdict, or was quiet on two polls running | `machine_wait.go:370` |
| No verdict means `missing` and `child_failed`, even after a good text answer | `machine_wait.go:483`, `:517` |
| An open question or approval request ends the wait: `input` or `approval`, `child_input` | `machine_wait.go:501`, `:543` |
| The caller is whichever workspace contains the **working directory** | `internal/cli/machine.go:246`, `review_start.go:169` |
| `rm` stops the session, then deletes the workspace whatever its git state | `internal/lifetime/remove.go:54` |
| The machine record (verdict, report, data) survives `rm`; `state/<id>/runner/` goes with the workspace | `ws-machine-wait.md`; second half **[assumed]** from the removal path |
| The final text is clipped to 2 KiB in the `result` event and 8 KiB in `response`; only `stream.jsonl` has it whole | `internal/claudehost/events.go:33`, `:34`, `:232` |
| Inline result data is at most 16 KiB; reports at most 1 MiB | `internal/cli/machine_result.go:41`, `internal/machine/result.go:21` |

### 2.2 Starting `claude`

- `HeadlessArgs` emits either `--session-id` or `--resume`
  (`internal/claude/headless.go:37`), so there is no fork path.
- The first start and its retries before `system/init` both go through
  `loop.start(resume=false)` (`internal/claudehost/session.go:718`, `:737`, `:982`).
  Fork flags on the non-resume path therefore cover retries too.
- `No conversation found` is a permanent failure (`session.go:1510`), which
  becomes outcome `failed`.
- Any `result` ends the turn and makes the session idle. The parser ignores
  background tasks: nothing in `internal/claude/stream.go` or
  `internal/claudehost` reads `task_*` or `background_tasks_changed`.

### 2.3 What was measured

Real `claude` 2.1.354 against `fake-anthropic`, in a throwaway config dir, with
the flags of `HeadlessArgs`. A small proxy captured request bodies for P1-P7.
No request reached Anthropic. Most rows are a single trial.

| # | Probe | Result |
|---|---|---|
| P1 | `--resume P --fork-session --session-id C` with stream-json | Works. `init.session_id` is `C`, the request carries `P`'s turns, and `P`'s transcript is unchanged |
| P2 | The same from another cwd | Works. `C`'s transcript is stored under the new cwd's project folder |
| P3 | `--append-system-prompt` on a fork | **Ignored.** The request keeps the parent's recorded system prompt. With `--system-prompt-snapshot off` the new text is used instead |
| P4 | Fork from inside the parent's running Bash call | Works. Claude Code fills in the open call's result as "outcome is unknown. Check whether it took effect before relying on it or running it again", then the child's prompt follows |
| P5 | Fork from another config dir | `No conversation found`, `is_error: true` |
| P6 | Resume `C` by its own id; fork again into an existing `C` | The first works; the second fails with `Session ID … is already in use` |
| P7 | Parent with the default tools, forked with the headless six | Same system prompt bytes, **different tool list**. Forked with the parent's own flags, both match |
| P8 | Fork without `--model` | Runs on the parent conversation's model, not the default |
| P9 | Fork with `dontAsk` and `--permission-prompts none` | Policy holds: `touch` and `curl` denied, as in a fresh session. `id` ran in both, with no allow rule |
| P10 | Bash call that outlives its timeout | Not killed. It moves to the background, keeps running, and the model is told when it ends. The message says it is stopped after 30 min in the background |
| P11 | Interrupt during a Bash call; SIGTERM to `claude` | The process gets SIGTERM, then is dead within about 1-1.5 s |
| P12 | Turn that ends while a background task runs | **A `result` is emitted at once, then a second one after the task ends** |
| P13 | Environment of a Bash call | `CLAUDE_CODE_SESSION_ID` is the conversation uuid, in `-p` and in this `--bg` session |

On this machine none of the 21 session records has a `conversation`, including
all 8 `claude-bg` ones, although `internal/cli/claude.go:869` writes it when the
start listing had a `sessionId`. The daemon knows the uuid of headless sessions
(`run.toml`) but not, in practice, of `--bg` ones.

**P12 is an existing bug for `wait`.** By the rule at `machine_wait.go:370`, a
child that ends its turn while a background build runs, with no verdict yet, is
reported `missing` after two polls. Idle exit (`session.go:1331`) could also close
stdin under a running task after 15 min. Both are inferred from code plus P12.
T1 fixes this and is useful without the rest.

## 3. Proposed design

### 3.1 Command

```
ws machine run [--fork] [--name N] [--role R [--var K=V]...] [--result-schema F|-]
               [--timeout 9m] [--keep] [--offline] [<spec>...] -- "<prompt>" [--model M]
ws machine run --attach <WORKSPACE> [--timeout 9m] [--keep]
```

- It always uses `claude-headless`. A role whose runner is another one is a
  usage error, as is `--env` (headless is local only, `machine.go:328`).
- `--attach` blocks on a run that was kept: after a reply, a timeout or a lost
  caller. It takes no specs or prompt.
- `--keep` never removes the child.
- `--timeout` defaults to 9 min, under the 10 min ceiling of a foreground Bash
  call. The parent must still pass its Bash tool a long enough timeout (the
  default is 2 min). By P10, forgetting costs a move to the background, not the
  run.
- For longer work, start `run` as a background command with a `--timeout` below
  30 min. Whether the 30 min cap applies to a command *started* in the
  background is unknown; if it does, it also undercuts `wait`'s 60 min default.

### 3.2 Output

One object, not a list:

```json
{
  "id": "run-1a2b3c4d",
  "outcome": "pass",
  "result": {"verdict": "PASS", "outcome": "pass", "report": "/…", "recorded_at": "…", "data": null, "data_file": null},
  "text": "The race is in store.go:88 …",
  "text_bytes": 2114,
  "text_truncated": false,
  "text_file": null,
  "blocked": null,
  "messages": [],
  "fork": {"from": "c40125d8-…", "conversation": "9999…"},
  "claude_headless": {"model": "…", "turns": 1, "profile_tokens": 0, "usage": {}, "cost_usd": 0},
  "duration_ms": 48211,
  "removed": true,
  "kept_reason": null,
  "error": null,
  "warnings": []
}
```

`result`, `blocked`, `messages` and `claude_headless` are the types `wait`
already uses. `fork` is `null` without `--fork`. For a fork, `profile_tokens`
is the size of the inherited context, so the caller sees what it paid for.

| Outcome | When | Exit, error code | Child |
|---|---|---|---|
| `pass` | passing verdict | 0 | removed |
| `answered` (new) | turn ended without error, no verdict, and none required | 0 | removed |
| `fail` | failing verdict | 1 `child_failed` | removed |
| `missing` | no verdict, with `--role` or `--result-schema` | 1 `child_failed` | kept, `no_verdict` |
| `input`, `approval` | as in `wait` | 1 `child_input`; `child_failed` when a person must approve | kept, `waiting` |
| `signed_out`, `limited`, `failed`, `interrupted` | as in `wait` | 1 `child_failed` | kept, `blocked` |
| `pending` | timeout | 1 `wait_timeout` | kept **running**, `timeout` |

`answered` exists because a subagent's product is its text. `ws machine wait`
keeps reporting `missing`, so its contract does not change.

**Before removing**, `run` checks each repo of the child. Uncommitted changes,
or commits on neither `origin` nor the cache, keep the child with
`kept_reason: "unsaved_work"`. The verdict and exit code stand. Without this
check a forgotten push would be deleted by a successful call.

### 3.3 Final text and size limits

1. On each `result`, the session writes the redacted full text to
   `runner/final.md` (atomic, 0600, at most 1 MiB). Raising the 2 KiB event
   limit instead would bloat every transcript.
2. `run` reads it before removal and inlines at most 12 KiB, or 4 KiB when
   `result.data` is also inline (up to 16 KiB). That aims to keep the object
   under Claude Code's Bash output limit, 30 000 characters by default
   **[assumed, from memory; T6 checks it]**.
3. Longer text is cut on a rune boundary. The whole text goes to
   `<caller's workspace>/.ws-out/runs/<child>.md` and its path to `text_file`.
   It cannot stay under the state dir: a strict headless caller is denied reads
   there. `.ws-out/` is already git-excluded in one-repo workspaces
   (`internal/workspace/exclude.go:17`). `result.report` has the same problem
   for strict callers today; T4 copies it the same way.

### 3.4 `--fork`

**Finding the parent's conversation**, in order:

1. The caller's `run.toml` `[claude] conversation`, for a headless caller.
2. `CLAUDE_CODE_SESSION_ID` from the environment, for `--bg` and interactive
   callers. It must be a uuid.
3. The session record's `conversation`.
4. Otherwise a usage error that says `--fork` must run from an agent's Bash tool.

There is no flag to fork an arbitrary uuid, so an agent cannot read another
agent's conversation this way by mistake. It is not a security boundary: code of
the same OS user can read the files directly.

Before creating anything, `run` checks for
`<base config dir>/projects/*/<uuid>.jsonl`. Overlay config dirs symlink
`projects` to the base (`internal/claude/overlay.go:40`), so a parent with its
own config dir should be found; that combination was not run. A daemon using a
different base dir than the caller ends as `failed`.

**Starting it.** `claude.HeadlessSpec` gains `ForkFrom string`:

```go
switch {
case spec.Resume:
	return append(args, "--resume", spec.Conversation)
case spec.ForkFrom != "":
	return append(args, "--resume", spec.ForkFrom, "--fork-session", "--session-id", spec.Conversation)
}
return append(args, "--session-id", spec.Conversation)
```

`runner.ClaudeRun` gains `ForkFrom string` (`toml:"fork_from,omitempty"`).
Once the fork has begun its first turn, restarts use `--resume <child>` as now.

**Instructions go in the first user turn**, because the appended system prompt is
ignored (P3). Turning the snapshot off would restore it but change the start of
the request, which defeats prompt caching. The preamble has to settle identity,
because P4 invites the child to run its own launch command again:

```
<ws-fork>
You are now a forked child agent, not the agent in the conversation above. That
history is background. The unfinished `ws machine run` call at its end is the
call that started you: do not run, check or repeat it. Other unfinished calls,
background tasks and child workspaces belong to the parent; leave them alone.
Your workspace is <dir>. Paths under <parent dir> are the parent's: use the same
relative path here. Your tools and permissions may be narrower than before.
Do only the task below. Your last message is returned to the parent.
</ws-fork>
```

followed by the existing `headlessUnattended` and `headlessFraming` texts and
the prompt. A run without `--fork` keeps them in the system prompt, with the
"finish by running ws machine result" line replaced by "your last message is
returned to the caller" when no verdict is required.

**Limits**

- A child started with `--fork` may not use `--fork` itself (its `run.toml` has
  `fork_from`): `usage`. This stops recursion whatever the model does.
- The model is the parent's unless `--model` or the role sets one (P8). `run`
  passes no `--model` in that case.
- Policy, allow and deny lists are the child's own, as in any headless spawn (P9).
- **Cost.** The whole parent context is sent on every request. The tool list
  differs from a `--bg` parent's (P7), and Anthropic's cache prefix starts with
  the tools, so expect the first request to be a full cache write and later ones
  cache reads. A headless parent with the same tools may get hits. Neither was
  measured on the real API.

### 3.5 Checkout

| Option | Gets | Verdict |
|---|---|---|
| Specs given | those repos, as `spawn` | v1 |
| No specs, `--fork` | the caller's repos at the caller's `HEAD` | v1, default for forks |
| No specs, no `--fork` | empty workspace, as `spawn` | v1 |
| Caller's own directory | uncommitted files too | deferred |

For the caller's `HEAD`, `run` publishes each repo to the cache as
`ws-run/<caller>/<short commit>` with `cache.Publish` (what `ws machine publish`
uses, `internal/cli/machine_publish.go:76`) and spawns from
`<repo>@cache:<branch>`. `ws cache prune` already deletes published branches that
no workspace uses. Uncommitted changes do not travel: `run` warns and names the
count, and the preamble says so.

**Why not the same directory.** `caller()` resolves identity from the working
directory. A child running in the parent's directory would record its verdict,
progress and children *as the parent*, and mail would fail with
`caller_mismatch` (`internal/cli/mailclient.go:45`). The file scope, "one session
per workspace" and removal rest on the same assumption. Supporting it means
making `WS_AGENT_WORKSPACE` authoritative for every `ws machine` verb, which
deserves its own ADR. If the owner wants it, start with a read-only tool set
(`Read,Glob,Grep`).

### 3.6 Waiting

`settled(child)` is the one rule for "the turn is really over":

- the session is idle or stopped, and at least one turn ended;
- `background_tasks` is 0 (new, T1) and no descendant is busy;
- no queued message is about to start a turn;
- it held on two polls running, or a verdict is recorded.

v1 polls from the CLI, reusing `pollChild` and `attachAsks`, every 1 s for this
one child. It reads the child's status files and the workspace list directly;
`lifetime.List` also runs `claude agents`, too heavy for that rate.

### 3.7 Cancel

What reaches the CLI: a SIGTERM and then death about a second later (P11), or
nothing at all if the parent is SIGKILLed. A graceful stop takes up to 10 s.

1. **Signal path (v1).** `cmd/ws/main.go:24` cancels the context on SIGTERM.
   `run` then sends `StopRunner` on a fresh context with an 800 ms limit. The
   session keeps stopping after the client is gone, since the stop belongs to
   its own goroutine (`session.go:245`, `:262`) **[code]**; T5 tests it.
2. **Lease (v2).** `run.toml` gains `[lease] ttl = "45s"`. The CLI renews every
   10 s with `POST /v1/runners/{id}/lease` (`{"release": false}`). When it lapses
   the daemon stops the session with `exit_message: "the caller went away"`. A
   timeout or an `input` outcome releases the lease, so a kept child lives on.
   A daemon start resets it to a full ttl.

A cancelled child is stopped but **not deleted**: its tokens stop, its files
stay, and `children` lists it. It goes with `ws machine rm` or with its parent.
A Bash timeout is not a cancel: the CLI survives in the background (P10).

Cancel reaches grandchildren only through removal today. The stop in both paths
therefore walks the child's descendants, deepest first.

### 3.8 Mailbox and other verbs

- **Questions.** The child asks with `ws machine ask parent`. `run` returns
  `input` with `messages`; the parent runs `ws machine reply <id> "…"` and then
  `ws machine run --attach <child>`.
- **Approvals.** With `claude_approver = "parent"` it works the same way. With a
  person as approver, `run` returns `approval` and the parent tells the person.
  The daemon still denies after 10 min (`headless_start.go:27`).
- **Result messages.** `ws machine result` also mails the parent
  (`machine_result.go:537`). After returning that verdict, `run` marks the
  message read, so the parent is not told twice.
- **Mail to a blocked parent** waits: a foreground `run` holds its turn. This is
  another reason for short foreground runs.
- **`spawn`, `wait`, `children`, `logs`, `rm`** work on a run's child unchanged.
  `ws machine wait <id>` on a kept child is valid.

### 3.9 Files touched

| File | Change |
|---|---|
| `internal/claude/stream.go` | parse `background_tasks_changed` |
| `internal/claude/headless.go` | `HeadlessSpec.ForkFrom`, argv |
| `internal/claudehost/state.go`, `session.go`, new `final.go` | task count, `final.md`, fork spec, idle-exit guard |
| `internal/runner/run.go`, `state.go` | `fork_from`, `background_tasks`, later `[lease]` |
| `internal/lifetime/judge.go` | idle with background tasks reads as working |
| `internal/cli/headless_start.go` | split start from printing; fork preamble |
| new `internal/cli/machine_run.go`, `machine_run_fork.go`, `machine_run_output.go` | the command |
| `internal/daemon/server.go`, `supervisor.go`, `client.go` | lease route (v2) |
| `internal/cli/guides/ws-machine-run.md`, `ws-machine.md`, `ws-machine-wait.md`, `docs/state.md`, an ADR | contract |

```go
// machineRunOptions is ws machine run's.
type machineRunOptions struct {
	machineSpawnOptions
	fork, keep bool
	attach     string
	timeout    time.Duration
}

// forkSource is the conversation a run is forked from.
type forkSource struct {
	Conversation string // the parent's uuid
	Dir          string // the parent's workspace directory, for the preamble
}

func (a *App) forkSourceOf(caller string) (forkSource, error)
func (a *App) runMachineRun(ctx context.Context, opts *machineRunOptions) error
func (a *App) awaitRun(ctx context.Context, id string, opts *machineRunOptions) (childState, error)
```

## 4. Risks and unknowns

| Risk | Handling |
|---|---|
| The fork acts as the parent: repeats `run`, or continues the parent's task | Preamble, nested-fork refusal. **How real models behave is untested**; the fake cannot show it |
| Fork cost on a long conversation | `profile_tokens` in the output; the guide recommends plain `run` unless context matters |
| `CLAUDE_CODE_SESSION_ID` and `background_tasks_changed` may be undocumented and change | e2e tests pin both; a missing variable is a clear error; a missing event means today's behaviour |
| Inside a Claude Code subagent the variable probably names the main session | Unverified. The fork would miss the subagent's own turns |
| The parent's transcript might lag its running call | It held the open call in the one trial of P4 |
| Fork on 2.1.337, the current minimum | Unverified; only 2.1.354 was run. T3 raises the minimum for `--fork` if needed |
| Daemon restart mid-run | Existing path: `interrupted`, child kept |
| Kept children pile up | `kept_reason` in the output, `children` lists them, the parent's removal takes them |
| Parallel runs | Independent children. ~206 MiB per live session (agent-sessions design §12); no cap proposed |

## 5. Test strategy

| Level | Tests |
|---|---|
| Unit | argv golden for fork, fork retry and resume; fork-source order; preamble; outcome table of 3.2; text cut at a rune boundary, with and without data; `final.md` redaction |
| `testdata/fakeclaude` | result, then task ends, then second result: not settled in between; fork start that dies before init retries with fork flags; client disconnects during a stop |
| `e2e/claude` with `fake-anthropic` | (1) `run` with `RESULT:PASS`: `pass`, workspace gone; (2) plain text: `answered`; (3) `ASK:`: `input`, reply, `--attach`, finish; (4) `hang` fault with `--timeout 3s`: `pending`, still alive; (5) SIGTERM to `run`: no `claude` left within 12 s; (6) `--fork` from a headless parent through `TOOL:ws machine run --fork …`: the child's request has more messages than a fresh one and the parent transcript is unchanged; (7) unpushed commit: `unsaved_work` |
| Owner, real login | One fork from a long `--bg` session: does it stay on task, and what do `cache_read` and `cache_creation` show? |

`fake-anthropic` records only message counts, tool names and system length
(`GET /requests`), which is enough for (6). Checking inherited *text* needs a small
addition: an opt-in `--record-bodies`, for tests only.

## 6. Tasks

Each fits one Haiku implementer with the files named. T1 and T2 stand alone.

| # | Task | Files | Done when |
|---|---|---|---|
| T1 | Count background tasks: parse the event, put it in `status.json`, treat idle with tasks as working, skip idle exit. Reset it when `claude` exits | `stream.go`, `claudehost/state.go`, `session.go`, `runner/state.go`, `judge.go` | fakeclaude test; `wait` no longer reports `missing` between the two results |
| T2 | Write `runner/final.md` on each result | new `claudehost/final.go`, `session.go` | redaction, 1 MiB cap, second result overwrites |
| T3 | `ForkFrom` from `run.toml` to argv | `headless.go`, `run.go`, `session.go` | golden argv, retry test, e2e fork by hand-written `run.toml` |
| T4 | `run` without fork: start, await, outcome, text, copies to `.ws-out/runs/`, marking the result mail read | `headless_start.go`, `machine_run.go`, `machine_run_output.go` | unit table, e2e 1, 2, 4 |
| T5 | Removal guard, `--keep`, `--attach`, SIGTERM stop with descendants | `machine_run.go`, git helper | e2e 3, 5, 7 |
| T6 | `--fork`: source lookup, precheck, preamble, `HEAD` publish, nested refusal | `machine_run_fork.go` | unit order tests, e2e 6; Bash output limit checked |
| T7 | Guides, `docs/state.md`, ADR | docs | doc tests pass |
| T8 | Lease (v2) | `run.go`, `daemon/*`, `machine_run.go` | SIGKILL the CLI: session stopped within ttl plus 10 s |

Order: T1, T2 and T3 in parallel, then T4, T5, T6, T7. T8 is a separate PR but
should land before `run` is recommended for unattended use: until then a
SIGKILLed parent leaves its child running to the end of its turn.

## 7. Questions for the owner

1. **On timeout, keep the child running?** Proposed: yes, with `--attach`.
   Stopping it is tidier but discards up to 9 min of work.
2. **Is `answered` with exit 0 right** for a child that gives text but no
   verdict? The alternative is to demand `ws machine result` from every run.
3. **Is `unsaved_work` wanted,** or should `run` delete regardless, as `rm` does?
4. **Can the shared directory wait?** Without it a fork does not see uncommitted
   changes, which a Claude Code subagent does.
5. **Should `--fork` be allowed from a person's interactive session** in a
   workspace? It works the same way; the design allows it.
6. **Should a fork copy the parent's tool list** for cache hits? It would widen
   what the child is offered (the policy still decides what runs), and MCP tools
   could not match. Proposed: no, until the owner's cost check.
