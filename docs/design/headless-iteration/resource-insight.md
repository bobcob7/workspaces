# claude-headless: resource insight, admission and hibernation

Status: proposal, 2026-12-21, against `main` at `0db5ab5e`. Builds on
[ADR 0093](../../adrs/0093-agent-sessions.md) and
[ADR 0096](../../adrs/0096-agent-comms.md) (ADR 0092 is the progress bar).

Each claim is marked **[M]** measured for this document (section 9 says how),
**[C]** read in the code at the cited line, **[D]** taken from an earlier
document, or **[A]** assumed.

## 1. Summary

The owner decided that one `claude` process per child is a feature: `ws` owns
the processes, so it can show what each agent costs and take idle ones out of
memory. That holds, with one correction to the premise and five defects to fix
first.

**The correction.** 206 MiB is RSS, and most of it is the `claude` binary's
file pages, which all children share. On 2.1.354, eight idle children had
1129 MiB of summed RSS but 238 MiB of summed PSS and 184 MiB private **[M]**.
On Linux an extra idle child costs about **25 to 50 MiB**, not 206. So:

- summed RSS must not drive a budget: it overstates idle children about 5 times;
- hibernating an idle `claude` frees tens of MiB. What exhausts a host is the
  **tool tree** (`go test`, `cargo`, `vitest`), as the handbook lesson says.
  Admission control must watch tool trees and host headroom, not count children.

**Hibernation already exists** as `idle_exit` (15 min) **[C]**. The work is to
make it safe, visible and driven by memory pressure, not to invent it.

**Defects found:**

| # | Defect | Evidence |
|---|---|---|
| F1 | `cost_usd` is over-reported. `total_cost_usd` is cumulative for the conversation, and the tracker adds it up on every turn | `claudehost/state.go:224` **[C]**; three turns reported 0.000755, 0.000821, 0.000888, so `ws` would show 0.002464 instead of 0.000888 **[M]** |
| F2 | Idle exit jams when a background shell runs. `claude` stays alive after stdin closes until the shell ends, and `ws` queues every message meanwhile, with no deadline | `session.go:1331-1341`, `deliver.go:59`, `session.go:962` (only a stop escalates) **[C]**; still alive 40 s after EOF **[M]** |
| F3 | A hibernated parent isn't told about a child's question, approval request or result: `notify` returns when no `claude` runs | `notice.go:43` **[C]** |
| F4 | A group SIGKILL orphans tools. Bash tools run in their own session and process group, so "the group holds `claude` and its tools" (agent-sessions design 5.2 step 6) is wrong | both pids of a background tool survived a group SIGKILL **[M]**; `daemon/identity.go` already notes the `setsid` **[C]** |
| F5 | `limited` and `signed_out` sessions never idle out, though they may wait for hours | `session.go:1336` requires `idle` **[C]** |

F1 to F5 come from code reading plus probes of `claude` itself. I did not
reproduce them through a live `ws` child; each fix starts with a failing test.

## 2. Current behaviour

- **Process.** The daemon starts `claude` in its own group
  (`internal/claude/headless.go`, `StartHeadless`) and records `child_pid` and
  `child_started_at` (`claudehost/session.go:747-752`). Nothing reads CPU,
  memory or disk. `internal/proc` reads only a start time.
- **Tokens and cost.** `Tracker.result` adds each result's usage
  (`state.go:218-224`). Usage is per turn, so adding is right for tokens and
  wrong for cost. `writeStatus` merges input, cache-write and cache-read into
  `prompt_tokens` (`session.go:925-929`), so cache efficiency is lost.
- **Exposure.** `claude_headless` in `ws list`, `children` and `wait`
  (`cli/list.go:141-164`, `cli/machine_wait.go:81`) comes from `status.json`
  through `lifetime.headlessInfo` (`lifetime/judge.go`). The desktop shows
  turns, tokens and cost (`features/agents/runner.ts`, `headlessLine`).
- **Admission.** None. `Manager.Start` (`claudehost/manager.go:46`) opens any
  number of sessions, and `setup` starts the first turn at once
  (`session.go:453-458`).
- **Idle exit.** `checkIdle` closes stdin after `idle_exit`, which is fixed at
  15 min per run (`cli/headless_start.go:26,264`). The session goroutine stays,
  `child_pid` becomes 0 and the state stays `idle`. `send1`
  (`session.go:1036-1046`) starts `claude --resume` for the next message.
- **Interrupted.** An in-flight marker plus a dead `claude` gives `interrupted`
  with reason `claude_exited` or `daemon_restart` (`session.go:538-551`,
  `1464-1481`). An OOM kill looks like any other exit.
- **Host stats.** The desktop's `host.rs` reads `/proc/meminfo` and no cgroup
  file. In this pod `/proc/meminfo` says 128 GiB while `memory.max` is
  32 GiB **[M]**, so the Stats section overstates what is available.

## 3. Facts the design relies on

`claude` 2.1.354 against `fake-anthropic`, the headless flags, Linux 6.18, all **[M]**:

| Fact | Value |
|---|---|
| Idle child, one running | RSS 146 MiB, PSS 39, private 28 |
| Idle child, eight running | RSS 142 MiB, PSS 30, private 23 each |
| After 60 tool turns (3.6 MiB conversation) | RSS 162 MiB, PSS 45, private 34 |
| A real interactive session on this host, with MCP servers | RSS 209 MiB, PSS 72, private 47 (`claude` only) |
| Resume, spawn to first result | 0.13 s small; 0.17 s for the 3.6 MiB conversation (instant API) |
| Private memory after resuming the 3.6 MiB conversation | 24 MiB, from 34 |
| Idle CPU | 5 ticks (50 ms) in 20 s |
| Idle `claude`, stdin closed, no background shell | exit 0 in 0.02 s |
| Idle `claude`, SIGTERM to the group | exit 143 in 0.02 s, conversation resumes |
| SIGTERM with a background shell running | exit 143, no tool left |
| Background shell of 12 s, stdin closed | exit 0 at 12.0 s, after `claude` ran one more turn by itself |
| Cost across SIGTERM and resume | continues from the old total |
| Cost across SIGKILL and resume | the killed process's own cost is missing from the new total |
| Reading `/proc/<pid>/smaps_rollup` | 1.4 ms per process |
| Reading every `/proc/<pid>/stat` | 2.7 ms for 70 processes |
| cgroup in the pod | v2, read-only: `memory.max`, `memory.current`, `memory.stat`, `memory.events` and `memory.pressure` are readable, `mkdir` fails |

Consequences:

- **Sample `/proc`; don't use a cgroup per child.** The pod can't create one.
- Background work is visible in the stream: `system/background_tasks_changed`
  carries the full `tasks` list. `ws` ignores it today.
- `claude` starts a turn by itself when a background task ends. No in-flight
  marker is written for it (`markTurnStart` runs only on an echo,
  `session.go:1132`) **[C]**, so a daemon restart then loses the `interrupted` record.

## 4. Metrics

### 4.1 Collection

A new package `internal/resource`. One sampler goroutine in the daemon scans
`/proc` once per tick for all sessions.

```go
package resource

// Proc is one process of a scan.
type Proc struct {
	PID, PPID, PGID, SID int
	Start                int64         // clock ticks since boot; with PID, the identity
	CPU                  time.Duration // utime+stime+cutime+cstime
	RSS                  int64
	Name                 string        // comm only: argv can hold secrets
}

// Table is one scan of the host's processes.
type Table struct{ /* by pid, children by ppid */ }

type Reader interface {
	Scan() (*Table, error)
	Memory(pid int) (Memory, error) // smaps_rollup; ErrUnsupported off Linux
	Host() (Host, error)
}

type Memory struct{ RSS, PSS, Private int64 }

// Host is the memory ws may use: the tighter of the machine and its cgroup.
type Host struct {
	Limit, Available int64
	Source           string  // "cgroup" | "machine"
	PressureFull10   float64 // PSI "full avg10"; -1 when unknown
	OOMKills         int64   // memory.events oom_kill; -1 when unknown
}

// Tracker follows one session's processes across scans.
type Tracker struct{ /* root identity, sids seen, last cpu, peaks */ }

func (t *Tracker) Observe(tab *Table, mem func(int) (Memory, error), now time.Time) Usage
```

- **Tree.** Descendants of `child_pid` by parent, plus processes whose session
  id was seen in the tree earlier. The second rule keeps a tool that was
  reparented to init. Identity is always `(pid, start)`.
- **CPU.** The sum over live processes of own plus reaped-child time, kept
  monotonic. A process that init reaps drops out, so the total is a lower bound.
- **Memory.** `tree.private` drives decisions; PSS and RSS are for display.
  When `smaps_rollup` can't be read, use RSS and set `memory_source: "rss"`.
- **Available.** On cgroup v2,
  `min(MemAvailable, memory.max - (memory.current - inactive_file))`. Leaving
  out `inactive_file` matters: here 4.2 of 5.5 GiB in use was reclaimable cache **[M]**.
- **Cadence.** 5 s while any session works, 30 s otherwise, nothing with no
  live child. At the measured rates, 20 children with 5 processes each cost
  about 140 ms of reads per sample, or 3% of one core at 5 s. Read
  `smaps_rollup` only for processes above 20 MiB RSS to cut that.
- **Disk.** `runner/` and the conversation file: `stat` on each sample. The
  workspace directory: a walk at hibernation and at the end of a run, at most
  every 10 min, one at a time, abandoned after 5 s (`null`).

**macOS.** Go is built with `CGO_ENABLED=0`, so `proc_pid_rusage` isn't directly
callable. First version: `ps -axo pid,ppid,pgid,rss,time,comm`, with
`memory_source: "rss"` and no PSS, PSI or OOM count. `internal/proc` promises
not to run other programs, so this stays in `internal/resource`. Untested
**[A]**. **Windows:** `ErrUnsupported`; every field is `null` and only a count limit works.

### 4.2 Tokens and cost

- **Cost.** Keep `last`, the previous `total_cost_usd`, in `status.json` as
  `claude_cost_total`. On each result add `total - last` when `total >= last`,
  else nothing; then set `last = total`. A SIGKILL can still lose that
  process's cost, and the documentation must say so.
- **Existing totals.** Old `status.json` files hold inflated values and no
  `claude_cost_total`. On the first result after the upgrade, set
  `cost_usd = total`.
- **Tokens.** Add `usage_detail` with `input`, `cache_write`, `cache_read` and
  `output`. `usage` stays as it is.

### 4.3 `status.json`

New fields on `runner.Status` (`internal/runner/state.go`), all `omitzero`, so the
`ws` runner's JSON doesn't change:

```json
{
  "resources": {
    "sampled_at": "2026-12-21T22:00:05Z",
    "memory_source": "pss",
    "claude": {"rss_bytes": 169869312, "pss_bytes": 47185920, "private_bytes": 35651584},
    "tree":   {"rss_bytes": 912261120, "pss_bytes": 780140544, "private_bytes": 765460480, "processes": 7},
    "peak":   {"tree_private_bytes": 1610612736, "at": "2026-12-21T21:52:10Z"},
    "cpu":    {"seconds": 412.6, "percent": 183.0},
    "disk":   {"runner_bytes": 5242880, "conversation_bytes": 3707764, "workspace_bytes": null},
    "top":    [{"pid": 4242, "name": "go", "rss_bytes": 536870912}]
  },
  "background_tasks": 1,
  "claude_cost_total": 0.4121,
  "usage_detail": {"input": 120, "cache_write": 61200, "cache_read": 912000, "output": 8100},
  "hibernation": {"since": null, "reason": null, "count": 2},
  "admission": null
}
```

The sampler hands each session its `Usage` through a mutex-guarded field, and
the session goroutine stays the only writer of the file. It writes on a state
change and otherwise at most every 15 s, because each write replaces the whole
file. `updated_at` keeps meaning "the state changed"; `sampled_at` is the
sample's own time. While hibernated, `claude` and `tree` are `null`, and `peak`,
`cpu.seconds` and `disk` stay.

### 4.4 Commands

- **`ws list`, `ws machine children`, `ws machine wait`:** `claude_headless` gains
  `resources`, `usage_detail`, `background_tasks`, `hibernation` and
  `admission`, with the same shapes. `resources` is `null` when `sampled_at` is
  over 60 s old and a `claude` runs, so a dead daemon never shows live numbers.
- **`ws machine wait`:** for a finished child the block holds the totals and
  the peak, which is what an orchestrator needs to size its next round.
- **`ws machine logs`:** new event kinds, never periodic samples:
  - `hibernate` `{reason, freed_bytes, background_tasks, resources}`, written after the existing
    `exit` event with reason `idle_exit`, which the desktop reads (`transcript.rs:907`)
  - `wake` `{reason, waited_ms}`
  - `admission` `{decision, need_bytes, available_bytes, position}`, on a change only
  - `oom` `{kills}`
- **Daemon:** `GET /v1/status` gains `resources`:
  `{limit_bytes, available_bytes, source, pressure_full_avg10, reserved_bytes,
  sessions: {active, hibernated, waiting}}`.

Children on another environment are sampled by their own daemon. Forwarding
the fields through `internal/envproto` is a follow-up; until then they are absent.

### 4.5 Desktop

| Place | Change |
|---|---|
| `src-tauri/src/model.rs` `ClaudeHeadless`, `src/api.ts` | the new optional fields |
| `EntryRow` | a `hibernated` or `waiting for memory` chip; no numbers |
| `EntryPane` | a line such as `780 MiB · 183% CPU · 7 processes · peak 1.5 GiB`; top processes under Details |
| `StatsPane` | an "Agents" card: sessions by memory, CPU and cost, with counts of active, hibernated and waiting |
| `host.rs`, `SystemCard` | use the cgroup limit when it is lower, and say which limit is shown |

Label the memory "memory (shared pages split)", so people don't compare it
with `top`'s RSS and report a bug.

## 5. Admission control

### 5.1 Rules

Admission applies whenever `ws` is about to **start a `claude`**: a first turn or
a wake. It never stops a running turn.

```toml
[daemon.resources]
sample_interval = "5s"
min_free        = "1GiB"     # headroom that must stay free
reserve         = "384MiB"   # assumed need of a starting session
memory_budget   = ""         # optional cap on the sum over sessions, e.g. "12GiB"
max_active      = 0          # optional cap on sessions with a claude; 0 = none
admission_wait  = "10m"      # how long a new spawn may wait
hibernate_after = "15m"
hibernate_on_pressure = true
```

`[runner.roles.<role>] claude_memory_reserve` overrides `reserve`, for example
`2GiB` for an implementer that runs Rust tests. The defaults are guesses until
section 8 calibrates them **[A]**.

With `pending` as the sum of `max(0, reserve - tree.private)` over sessions
started less than 60 s ago, admit when all of these hold:

1. `available - pending - reserve >= min_free`;
2. with a budget, `sum(tree.private) + pending + reserve <= memory_budget`;
3. with a cap, fewer than `max_active` sessions have a `claude`;
4. PSI `full avg10` is under 10, or unknown.

`pending` stops ten spawns in one second from all seeing the same free memory.

**Order:** a person's message or a cancel, then a wake for agent mail, then new
spawns; first come, first served within each.

**Progress floor.** A parent blocked in `ws machine wait` counts as working,
so its child could wait for memory the parent holds. When no session other than
the requester's ancestors is working, rules 2, 3 and 4 are waived, and rule 1
only needs `available >= reserve`.

When the host can't be read, rules 1 and 4 are skipped with a daemon warning.
Admission must not stop all work because a file is missing.

### 5.2 What a caller sees

A spawn doesn't block. `ws machine spawn` creates the workspace and returns
as today, with `"admission": {"state": "waiting", …}` added. The session opens
with no `claude`, keeps `wantPrompt`, and writes:

```json
{"state": "starting", "detail": "waiting for memory",
 "admission": {"state": "waiting", "since": "…", "need_bytes": 402653184,
               "available_bytes": 911212544, "reason": "min_free", "position": 2}}
```

Reusing `starting` is deliberate: `lifetime.headlessState` already maps it, and
`ws machine wait` doesn't treat it as finished (`machine_wait.go:370-373`)
**[C]**, so older readers stay correct.

- A **new spawn** that waits past `admission_wait` ends as `exit = "failed"`,
  `detail = "not enough memory: …"`. Nothing ran, so the parent may retry.
- A **wake** never fails. The message stays `queued` in the mailbox, with a
  receipt detail `waiting for memory`.
- After a daemon restart, a waiting spawn has no marker and no conversation, so
  the existing boot path starts its first turn again **[C]**.

```go
// Gate decides whether a session may start its claude. TryAcquire never
// blocks; the session asks again on its 250 ms tick and keeps its place.
type startGate interface {
	TryAcquire(r StartRequest) Admission
	Release(workspace string) // the claude has exited, or the request is withdrawn
}

type StartRequest struct {
	Workspace string
	Ancestors []string
	Priority  int   // person, mail, spawn
	Reserve   int64 // 0 = the default
}
```

`Release` runs in `childExited` and when the loop ends. The gate lives in
`claudehost`, next to `Manager`, and reads `resource.Host` and the sessions'
last `Usage`.

## 6. Hibernation

### 6.1 States and triggers

Hibernated means: the session is live in the daemon, no `claude` runs, and the
next message starts one. It is a field (`hibernation.since`), not a new `state`:
`idle`, `limited` and `signed_out` keep their meaning, and `wait` outcomes don't change.

| Trigger | When |
|---|---|
| `idle` | nothing to do for `hibernate_after` |
| `pressure` | the gate denied a start, or `available < min_free`: the longest-idle first, after at least 30 s idle |
| `limited`, `signed_out` | 60 s after entering the state |

A session is **eligible** when it has a `claude`, runs no turn, and has no
pending approval, no queued or unechoed message, and no background task.

Pressure hibernation skips the round when the eligible sessions' private memory
adds up to less than the shortfall. At 25 to 50 MiB each it rarely decides the
outcome, and it must not churn sessions for nothing. If memory is still short,
new starts wait. `ws` doesn't kill running tools.

### 6.2 Ending the process

1. Set `idleExit` and close stdin, as today.
2. After **5 s**, SIGTERM the group; after 5 s more, kill the tree (6.5).
3. Treat any exit during a hibernation as normal, including 143. Today only
   exit 0 is (`session.go:1432`).

**Background tasks.** Track `system/background_tasks_changed`. While its list
isn't empty, don't hibernate for up to four times `hibernate_after`; then
SIGTERM, with the task count in the `hibernate` event. This fixes F2: a
forgotten dev server can neither pin a session for good nor block its mail.

### 6.3 What must persist

| State | Where | Change |
|---|---|---|
| Conversation | `<config dir>/projects/*/<uuid>.jsonl`, by `claude` | none |
| Run, policy, tools, instructions | `run.toml` | none |
| Turns, tokens, cost | `status.json` | F1's `claude_cost_total` |
| Undelivered messages | the daemon's mailbox; `reconcile` covers written ones | none |
| `noticedSeq` (`claudehost/session.go:382`) | memory only | persist as `noticed_seq`, or a restart announces old mail again |
| Hibernation reason and count, peaks, CPU seconds | - | new `status.json` fields |
| Background shells, shell state, MCP connections | lost | documented; the `hibernate` event counts the tasks |

"Offload to disk" therefore needs no new snapshot format: `claude` already
keeps the conversation on disk. The working tree is untouched.

### 6.4 Waking and mail

- **Down mail** (person, parent, cancel): `deliver` already starts `claude`
  through `send1`. It gains the gate and stays `queued` when denied. A cancel to
  a hibernated child has no turn to interrupt; it is delivered as text, as today.
- **Up mail** (a child's question, approval request or result): fix F3. When
  `notify` finds new entries and no `claude` runs, it acquires the gate, resumes
  and writes the notice. The one-minute spacing stays.
- **Why F3 matters.** `ws machine result` sends result mail
  (`cli/machine_result.go:553`) **[C]**. A headless orchestrator can then spawn
  children, end its turn, hibernate, and be woken by their results. No
  background `ws machine wait` has to survive, which is what the lesson saw killed.
- **`interrupted` stays separate.** Hibernation needs an ended turn, so no
  marker exists and none is recorded. A session interrupted before it
  hibernates keeps its `interrupted` block until the next message.
- **Daemon restart.** Hibernated sessions reopen idle with no `claude`, as every
  session does today. `hibernation.since` is kept.

A wake costs about 0.2 s of local time **[M]**. Prompt-cache reuse after a
resume looked normal against the fake (6125 of 6168 prompt tokens read from
cache) **[M]**; against the real API it is unverified. An idle process does
not keep the server-side cache alive either, so hibernation shouldn't add cost **[A]**.

### 6.5 Killing a tree

Replace the last-resort group SIGKILL with a tree kill: scan, collect the
tree's `(pid, start)` pairs, SIGKILL `claude`'s group, then each remaining pair
whose start time still matches. Use it for stop, shutdown, `stopStale` and
hibernation. SIGTERM stays a group signal, because `claude` cleans up its own tools.

## 7. Memory pressure and OOM

The lesson: on an 8 GB pod, with about 600 MB available, Claude Code's
own low-memory guard stopped an orchestrator's background `ws machine wait` and
a child's test runs, and children ended idle with no verdict.

- **Avoid it.** `min_free` of 1 GiB keeps new starts above the level seen in the
  lesson. A running child's test suite can still cross it: admission limits
  *starts*, not growth. Only a per-role reserve or fewer children helps there.
- **Explain it.** When `oom_kill` rises, write an `oom` event. If `claude` died by
  a signal in the same interval, record `interrupted` with a new reason
  `out_of_memory`, and have `interruptedDetail` say so. The kernel doesn't say whose
  process it killed, so the text is "likely".
- **Signals.** `HeadlessProcess.Wait` returns `ExitCode()`, which is -1 for any
  signal. It must report the signal too.
- **Not covered.** I didn't observe what a headless `claude` emits when its own guard
  stops a background task; probably `task_notification` with another `status` **[A]**.
- **Protect the daemon.** If the daemon is killed, every session loses its turn.
  Raising the children's `oom_score_adj` makes them likelier victims. Raising
  needs no privilege (937 to 950 worked in this pod; lowering failed) **[M]**. The
  effect on the kernel's choice is untested **[A]**.

## 8. Tests and measurement

**Unit tests**

- `resource`: `/proc` and cgroup fixtures in `testdata`, read through an injected
  root; tree building with a reparented tool, pid reuse and a missing `smaps_rollup`.
- Gate: a table over the rules, order, floor, `pending` and unreadable host, with a
  fake clock and `Host`. Run it with `-race`.
- `claudehost`: extend `testdata/fakeclaude` with a cumulative cost, a
  `background_tasks_changed` line, and a mode that ignores EOF.
  `TestTracker_ResumeKeepsUsage` and `TestSession_usageSurvivesRestart` encode
  the summed cost and must change.

**End to end** (`e2e/claude`, real `claude`, `fake-anthropic`). Add a `BGRUN:<cmd>`
rule to `default.yaml`: Bash with `run_in_background: true`.

1. Three turns, hibernate, wake: `cost_usd` equals the last `total_cost_usd`.
2. `BGRUN` past the limit: hibernates; a message sent meanwhile is delivered once.
3. A hibernated parent gets its child's result notice.
4. Stop with a tool that ignores SIGTERM: no process of the tree is left.
5. `max_active = 1` and two spawns: the second waits, then runs.
6. A parent in `ws machine wait` with `max_active = 1`: the child runs (floor).

**Measurement plan.** A script, `scripts/measure-resources.sh`, in the style of
`measure-profile.sh`, writes one JSON line per run:

| Question | Method | Decides |
|---|---|---|
| Marginal memory per child | 1, 2, 4, 8, 16 idle children: PSS, private, cgroup `anon` delta | whether pressure hibernation is worth having |
| Growth over a real task | samples from the opt-in headless runs, by role | `reserve` per role |
| Tool-tree peaks | the same, for Go, Rust and vitest tasks | `min_free` |
| Cost of a wake on the real API | owner-run: cache reads 1, 10 and 70 min after hibernating | `hibernate_after` |
| Sampler overhead | daemon CPU at 1, 10 and 30 children | `sample_interval` |
| macOS RSS against footprint | owner-run, `ps` and `footprint` | whether macOS needs better than RSS |

**Success:** in a parallel round on the 8 GB pod, no child ends without a verdict
because of memory, and `ws` names the cause of any that does.

## 9. How this was measured

A Python driver ran `claude` 2.1.354 with the argv of `HeadlessArgs`, a private
`CLAUDE_CONFIG_DIR`, `ANTHROPIC_API_KEY=fake`, and `fake-anthropic` on loopback
with one extra rule for background Bash. It never reached Anthropic. Each number
is from one run on a shared, lightly loaded pod (48 cores, 32 GiB cgroup limit),
so read them as sizes, not benchmarks. PSS depends on how many other `claude`
processes share the pages, and several ran on the host. The 206 MiB figure is
from 2.1.337 **[D]**.

**Not verified:** macOS and Windows; the real API; private memory after a long real
task in headless mode; behaviour under real memory pressure.

## 10. Risks

- **Wrong defaults** either delay work on a big host or don't protect a small one.
  Ship admission in report-only mode first: log decisions, delay nothing.
- **Undocumented stream events.** `background_tasks_changed` may change. If it never
  arrives, the 5 s SIGTERM still prevents the jam.
- **Admission deadlock.** The floor covers the known case; e2e test 6 pins it.
- **Admission is local.** `--bg` children, `ws` runners and other programs aren't gated.
  They only show up as less available memory.
- **Process names** are shown to agents. Only `comm` is stored, never argv.

## 11. Tasks

Each is one PR-sized step for a Haiku implementer. Every task runs `make lint` and
the tests of the packages it touches with `-p 2`.

| # | Task | Files | Needs |
|---|---|---|---|
| T1 | Cost from the cumulative total (F1); `usage_detail`, `claude_cost_total` | `claudehost/state.go`, `session.go`, `runner/state.go`, their tests, `fakeclaude` | - |
| T2 | Track background tasks; escalate an idle exit; accept 143; marker for a self-started turn (F2) | `claude/stream.go`, `claudehost/session.go`, `fakeclaude` | - |
| T3 | Wake a parent for up mail; persist `noticed_seq` (F3) | `claudehost/notice.go`, `session.go`, `runner/state.go` | T2 |
| T4 | `internal/resource` for Linux: `Scan`, `Memory`, `Host`, `Tracker` | new package | - |
| T5 | Tree kill (F4); `Wait` reports the signal | `claude/headless.go`, `claudehost/session.go` | T4 |
| T6 | Sampler, and `resources` in `status.json` | `claudehost/manager.go`, `session.go`, `runner/state.go`, `cli/daemon.go` | T4 |
| T7 | `list`, `children`, `wait` and daemon status output; guides | `lifetime/`, `cli/list.go`, `machine_wait.go`, `daemon/server.go`, `cli/guides/` | T1, T6 |
| T8 | Hibernation fields and events; `limited` and `signed_out` (F5); `hibernate_after` | `claudehost/`, `config/runner.go`, `cli/headless_start.go` | T2, T6 |
| T9 | Gate, report-only: config, rules, `admission` events | new `claudehost/gate.go`, `config/runner.go` | T6 |
| T10 | Enforce the gate for first turns and wakes; pressure hibernation | `claudehost/session.go`, `deliver.go`, `notice.go`, `cli/headless_start.go` | T3, T8, T9 |
| T11 | OOM events and `out_of_memory` | `claudehost/`, `session/session.go`, `lifetime/judge.go` | T5, T6 |
| T12 | Desktop model, row chip and pane line | `model.rs`, `api.ts`, `features/agents/` | T7 |
| T13 | Desktop Agents card; cgroup limit in `host.rs` | `host.rs`, `features/stats/` | T12 |
| T14 | `BGRUN` rule, the e2e scenarios, the measurement script | `fakeanthropic/testdata`, `e2e/claude/`, `scripts/` | T10 |
| T15 | macOS reader through `ps` | `internal/resource` | T4 |

T1, T2 and T3 fix existing defects and are worth merging even if the rest is
rejected. T10 is the hardest and should get a stronger reviewer. An ADR should record
sections 5 and 6 once the owner has answered.

## 12. Questions for the owner

1. **Is the goal still right at 25 to 50 MiB per idle child?** I recommend yes for insight
   and admission, with pressure hibernation as a small extra.
2. **Wait or fail** when memory is short? Proposed: wait up to 10 min, then fail a new spawn.
3. **May `ws` ever stop a running tool or turn** to save the host? Proposed: no.
4. **Background tasks at hibernation:** is ending them after an hour (4 × 15 min) right, or
   should a recorded verdict end them at once?
5. **Should a parent hibernate while its children run**, and be woken by results? It
   replaces the background `ws machine wait`, and changes the orchestration procedure.
6. **Should inflated `cost_usd` values be corrected** on the next result, as proposed, or left alone?
7. **Should agents see process names** of their descendants, or only people?
