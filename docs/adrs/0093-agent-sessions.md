# 0093. Provider-neutral agent sessions in the ws daemon

- Status: Proposed
- Date: 2026-12-06
- Amends: [0071](0071-claude-code-default-runner-as-peer.md) (adds a
  runner value), [0063](0063-runner-children-are-supervised-sessions.md)
  (a second kind of supervised session),
  the session record of [0023](0023-shell-session-keeps-creation-lock.md) and [0027](0027-respawn-lock-and-record-versions.md) (version 3)
- Revised: 2026-12-06, after the owner's review of PR #171: the name is
  provider-neutral (this ADR and `docs/design/agent-sessions/`; the
  Claude adapter keeps the runner id `claude-headless`), the `ws` daemon
  holds `claude`'s pipes itself instead of a host process per session
  (D2, D10), and state stays in files behind a store interface (D11,
  [0094](0094-embedded-state-database.md))
- Revised: 2026-12-07, after the owner's run on macOS: the default policy
  is `strict`, not `auto` (D6, and its deviation note)
- Followed by: [0094](0094-embedded-state-database.md) (embedded state
  database, proposed) and 0095 (workspace environment variables, the
  number the env-vars study's ADR takes, formerly earmarked 0093)

## Context

### Problem

Every Claude agent `ws` starts is a `claude --bg` session hosted by Claude
Code's background daemon, one daemon per `CLAUDE_CONFIG_DIR`. Most of
`ws`'s open Claude problems are shaped by that daemon rather than by
Claude Code itself: env frozen per daemon (#169), overlay daemons and
their routing and sign-in (#166, ADR 0085), `ws restart` swapping
Claude's service (ADR 0018), send by typing into a PTY (ADR 0047), a
child blocked on a prompt or a sign-in reported as `missing`, and
reliance on undocumented `jobs/` state. The agent that does the work, the
`claude` binary, needs none of this.

Can `ws` run unattended Claude children as plain child processes of its
own daemon, without Claude Code's daemon, while keeping the unmodified
`claude` binary on the user's own login, and without locking `ws` further
into Claude?

### What a solution needs

1. **The agent stays the unmodified `claude` binary** the user installed,
   on the user's own login or own token. Nothing bundled, patched or
   proxied; no `--bare` (it ignores OAuth).
2. **No Claude daemon on the new path**: no `claude --bg`, `agents`,
   `respawn`, overlay daemon or `jobs/` symlink for these children.
3. **Status is observed, not inferred**: blocked on approval, signed out
   and usage-limited are states `ws` reports, never `missing`.
4. **Survives the `ws` daemon restarting and the machine rebooting**,
   resuming the same conversation. A turn cut off by the restart is
   reported to the parent, never silently replayed.
5. **Provider-neutral seam**: the session interface and its records name
   no Claude concept, so other providers can sit behind it later.
6. **Small, measurable prompt profile** built only from documented flags,
   with `ws`'s own instructions and hooks delivered explicitly.
7. **The token is read, never brokered**: only into the child's
   environment, never argv, logs, state, the UI or `ws llm` text.
8. **Opt-in and reversible** until measured runs show it is as good as
   `--bg` (ADR 0071 rule 4).

### Relevant facts

All measured on Claude Code 2.1.337 against a fake Messages API, details
and commands in
[constraints.md](../design/agent-sessions/constraints.md)[^measured].

- `claude -p --input-format stream-json --output-format stream-json`
  runs the whole agent loop in one process; several user turns go in on
  stdin; each turn ends with a `result` event. No Claude daemon starts,
  no `jobs/` entry appears, and `claude agents` never lists it, in a
  fresh or in the shared config dir.
- `--session-id <uuid>` fixes the conversation id on the first start;
  `--resume <uuid>` continues it after the process exits, with a new env,
  but only in the same `CLAUDE_CONFIG_DIR` ("No conversation found"
  elsewhere). The first start's `--append-system-prompt` is kept for the
  whole conversation (system-prompt snapshot).
- Under `--setting-sources ''`, the user's and the project's hooks,
  `CLAUDE.md` files, MCP servers and skills don't load; a hook, `env` and
  permission rules in a `--settings <file>` that `ws` writes do.
  `--disable-slash-commands` drops the built-in skills list,
  `--tools=<list>` the deferred tools and agent types, and
  `autoMemoryEnabled: false` the memory section. The request falls from
  53.1 K to 21.6 K characters; on the real API the owner measured
  30.9 K tokens by default against 21.5 K (no settings, MCP or skills)
  and 5.3 K (plus `--tools Bash`).
- Without an approval surface, a tool that needs approval is denied at
  once (`--permission-prompts none`: a `system/permission_denied` event
  and `permission_denials` in the result). With
  `--permission-prompt-tool stdio` (undocumented) it becomes a
  `control_request` `can_use_tool` that blocks until answered.
- 401 and 529 are retried ten times over about three minutes, each with
  an `api_retry` event carrying `error_status`; a rate-limited 429 ends
  the turn at once with `api_error_status: 429`; no credential gives
  `Not logged in · Please run /login`.
- `CLAUDE_CODE_OAUTH_TOKEN` in the child's env is used and is scrubbed
  from the Bash tool's and hooks' env; `ANTHROPIC_API_KEY` wins when both
  are set.
- Closing stdin lets the current turn finish, then the process exits 0;
  SIGTERM exits 143 with no orphans, the user turn is already in the
  conversation, and `--resume` then answers normally; SIGKILL leaves the
  running tool's processes behind. An idle process holds about 206 MiB.
- The legal page[^legal] allows "an end user … signing in to the
  unmodified Claude Code binary with their own Claude subscription" and
  prohibits third parties routing requests "through Free, Pro, Max, or
  Ultra plan credentials on behalf of their users" or collecting,
  storing or intermediating "Claude.ai credentials or session tokens".
- The `ws` daemon already supervises runner processes: detached starts,
  `status.json`, pid and start-time checks, resume with backoff (5 s,
  30 s, 2 min), resume at boot (ADRs 0063, 0068). Its socket is 0600 in a
  0700 directory, and every connection's peer uid is checked.

## Decision

We will run agent sessions behind a provider-neutral session interface
in the `ws` daemon. Its first adapter is the Claude runner
`claude-headless`, for unattended children. The names of this ADR, its
design (`docs/design/agent-sessions/`) and the interface
(`internal/session`) name no provider; `claude-headless` stays the
adapter's runner id and `internal/claudehost` holds the Claude-specific
code.

**D1. The session interface.** One Go interface in a new package names
sessions by `Ref{Provider, ID}` and offers `Start`, `Resume`, `Send`,
`Approve`, `Stop`, `Status` and `Events`, with one event schema and one
status vocabulary (`starting`, `working`, `idle`, `needs_approval`,
`signed_out`, `limited`, `stopped`, `failed`). `claude-headless` is its
first provider; the `ws` runner and the `--bg` path keep their code and
are wrapped later. Signatures are in the
[design](../design/agent-sessions/design.md). What only the owner can verify, with the exact commands, is the
[owner checklist](../design/agent-sessions/owner-checklist.md).

**D2. The `ws` daemon holds `claude`'s pipes.** There is no host
process. For a `claude-headless` run the daemon's supervisor starts
`claude -p --input-format stream-json --output-format stream-json
--verbose` itself, as its own child, with `--session-id <uuid>` the first
time and `--resume <uuid>` after, in the workspace directory, in its own
process group. One goroutine per session in the daemon writes user turns
to `claude`'s stdin (the send and approve routes call it directly, with
no spool), reads its events, writes `status.json`, the neutral
`transcript.jsonl` that `ws machine logs` already reads, and a raw
`stream.jsonl` tee, answers approvals by policy, and stops it (a person's
stop) by sending the stream-json `interrupt` control_request and closing
stdin, then SIGTERM to the group after 5 s, then SIGKILL to the group 5 s
later (10 s in all).
`status.json`'s `pid` is the daemon's (the session's owner, so the
existing pid and start-time liveness check keeps working) and
`child_pid` is `claude`'s, 0 while no `claude` runs. A `ws` daemon
restart or upgrade therefore ends the current turn of every session;
D10 says how `ws` resumes.

**D3. The session record is the source of ownership.** `state/<id>/session`
becomes version 3 and records `provider`, `provider_session` (the id the
provider uses), `conversation` (Claude's uuid), `config_dir` and
`runner` (`claude-bg`, `claude-headless` or `ws`) for every agent,
`--bg` ones included. A headless child's id is its `rn-` runner session
id, made at spawn and stable across daemon restarts; Claude's uuid is the
separate `conversation`. An empty `config_dir` means the base (shared) dir.
`ws` dispatches every command by this record, never
by which listing a session appears in.

**D4. The minimal profile.** The daemon always passes
`--setting-sources ''`, `--strict-mcp-config`, `--disable-slash-commands`,
`--tools=<role's list>`, `--settings state/<id>/runner/settings.json`
and `--append-system-prompt <ws instructions>`, plus `--model`, and the
permission flags of D6. The settings file (0600) holds
`autoMemoryEnabled: false`, the role's permission rules and any `ws`
hooks, and is where #169's resolved env will go. The user's hooks,
`CLAUDE.md`, MCP servers and skills don't load in this profile; that is
accepted. `--bare` and `--system-prompt` are never used. The profile is
recorded per session and its size measured from the first request's
usage (the first assistant message's).

**D5. Token source.** The daemon builds each `claude`'s environment
itself. If `ANTHROPIC_API_KEY` or `CLAUDE_CODE_OAUTH_TOKEN` is in the
runner environment (the daemon's, or `secrets.env` per ADR 0085) it passes through
unchanged. Otherwise it reads the file named by `WS_CLAUDE_TOKEN_FILE`,
else `CONFIG_DIR/state/.claude-oauth-token`, and sets
`CLAUDE_CODE_OAUTH_TOKEN` in the child's `cmd.Env` only. With neither,
the CLI's own login applies. `ws` never writes the token anywhere; it
records only where it came from (`env`, `file`, `cli-login`). The token
never appears in argv, logs, state, events, the UI or `ws llm` text.

**D6. Unattended approvals by policy.** Each role names a permission
policy. The default is `strict`: `--permission-mode dontAsk
--permission-prompts none` with a short allow list and a deny list in
the settings file. `dontAsk` is deny by default: anything the allow list
does not name is denied at once, never asked, never run, and a denial is
an event the agent and `ws` both see. The other policies are opt-in, by
`claude_policy` in the role, and each prints a warning when it starts:

| `claude_policy` | `--permission-mode` | What it is |
|---|---|---|
| `strict` (default) | `dontAsk`, prompts none | the allow list is enforced |
| `auto` | `auto`, prompts none | Claude Code's classifier decides; **not an enforcement boundary** |
| `accept-edits` | `acceptEdits`, prompts none | edits and file-system commands in the workspace run without the allow list |
| `bypass` | `bypassPermissions` | everything runs; only the deny rules hold |
| `ask` | `manual` with `--permission-prompt-tool stdio` | `ws` answers each request that no rule settles, or a person does |

An unknown policy name is not a looser mode: the run fails with
`policy_invalid` and nothing starts. `ws` checks the rules it is about to
write (balanced `Tool(spec)`, no `Bash(*)`, file allows in the `//<abs>`
form inside the workspace, file denies in the `//<abs>` form, at least one
`Read` deny for the config dir), writes the file, reads it back and
compares it, because Claude Code silently drops a settings file or a
rule it cannot validate, and a dropped deny list under `auto` or `bypass`
would open everything. A strict child whose first `system/init` reports a
mode other than `dontAsk` is stopped and the run fails.

*Allow list.* Bash is allowed only as exact forms: `git status`, `diff`,
`log`, `add`, `commit -m`, `commit --allow-empty -m`, `commit -am`,
`switch`, `checkout`, `fetch origin`, `push origin`, `ws machine`, `go
test`, `go vet`, `go build`, `make test`, `make lint`. File tools are
scoped to the workspace: `Read(//<workspace>/**)` and the same for
`Edit`, `Write`, `Glob` and `Grep`, never a bare tool name, never
`additionalDirectories`. Chained or nested commands (`;`, `&&`, `||`,
`|`, `&`, a newline, `$()`, backticks, `<()`, a redirect outside the
workspace) are allowed only when every part is allowed, which `dontAsk`
enforces (measured, `e2e/claude/strict_test.go`). Claude Code's own
read-only commands (`ls`, `cat`, `head`, `git status`, `git worktree
list`, `go env` ...) also pass inside the workspace.

*Removed or constrained* (permissions-research.md section 2.5): `git *`
(its `-c core.fsmonitor`, `-c alias.x=!cmd`, `-C`), `go *` (`go run`,
`go generate`, `go test -exec`), `make *` (`-f`, any target), `gh *` (`gh
api`), `jq *` (reads any file), and `env`, `xargs`, `find`, `sed`, `awk`,
`tar`, `timeout`, `curl`, `wget`, `sh`, `bash`, `python*`, which run
anything. Git is limited to named subcommands, `commit` to the `-m`
forms, `fetch` and `push` to `origin`; the deny list adds `--output`
(writes outside the workspace), `--upload-pack`, `--receive-pack` and
`--exec` (run a program), `commit -F/--file/--template/-t` (read a file
outside into a commit message), a push that forces, deletes or mirrors
(`--force`, `-f` and any clustered `-vf`, a `+ref` or `:ref` refspec,
`--delete`, `-d`, `--mirror`, `--prune`), `go -exec`, `-toolexec`,
`-overlay`, `-vettool` and `-o` in the single and double dash forms and
with `=`, `ws machine spawn` with a flag that widens permissions
(`--permission-mode`, `--dangerously*`, `--allow-dangerously*`,
`--permission-prompt-tool`, `--add-dir`), `pkill`, `ws restart`, `claude
daemon`. A
role's `claude_allow` is not refused when it names such a command; `ws
machine spawn` warns, naming the entries.

*The config dir.* The whole `ws` config dir (`config.toml`, `secrets.env`,
the token file, the state of every workspace, the cache, every other
workspace) is denied for `Read`, `Edit`, `Write`, `Glob` and `Grep` in
the `//<abs>/**` form (the only form Claude Code applies, measured), as
given and with symlinks resolved. The config dir is the daemon's own
resolution (`~/Library/Application Support/workspaces` on macOS; `WS_CONFIG_DIR` may be unset, so no
document or guide spells a fixed path). `ws` keeps workspaces inside it, and a deny
wins over an allow, so the dir cannot be one rule: its entries are
listed when the child starts and denied one by one, except the one on the
way to the child's workspace. `config.toml`, `secrets.env` and the token
file are denied by name even if absent. A file created later in a dir
that holds the workspace (the config dir itself, the `workspaces/` dir, a
workspace created after the child started) has no rule, since a wildcard
there would deny the workspace; `strict` denies it anyway (outside the
workspace), `bypass` does not.

*`ws machine spawn` from a strict child.* `Bash(ws machine *)` is allowed,
so a child could ask `spawn` for a looser one. `ws machine spawn` therefore
refuses `--permission-mode`, `--dangerously*`, `--allow-dangerously*`,
`--permission-prompt-tool`, `--add-dir`, `--settings`, `--setting-sources`,
`--allowedTools`, `--allowed-tools`, `--mcp-config`, `--plugin-dir` and `--agents` (usage error) when
its caller is a claude-headless child under `strict`, or one whose run has
no claude block (treated as strict); the deny rules above
are the second layer. Not closed: `spawn --role <name>` starts a child with
that role's own `claude_args` (the stored roles carry `--permission-mode
auto`) and `--runner claude-headless --role` with a role's `claude_policy`,
because a role is configuration a person wrote, not input from the child.

*Flags the deny rules also name.* `git push` with `--repo` (it swaps the
remote, so "push to origin only" would no longer hold), and for `go`: `-C`
(runs in another directory), `-modfile` and the output flags `-coverprofile`,
`-cpuprofile`, `-memprofile`, `-blockprofile`, `-mutexprofile` and `-trace`
(write outside the workspace), in `-x` and `--x` forms. What stays open: the
rules match command text, so a form they do not spell (a flag `go` adds later, or a
`GOFLAGS` set in a file the child writes) is not caught. `spawn --role implementer` still
gets `--permission-mode auto`.

*Honest limits.* **`strict` is a guard against accidents and against
commands a classifier would approve, not against a hostile model.** The
`Write` and `Edit` tools may create a `*_test.go` file or a `Makefile` in
the workspace, and the allowed `go test` and `make test` then run it as the
OS user: it can read `/etc/hosts` or any file the user can, call `curl`,
and reach the network. Writing then running is a full escape and is not
blocked on purpose (`e2e/claude/strict_test.go`, the "limit:" rows, assert
that the writes are allowed). No allow list is a sandbox. A Bash command can do what the
allowed commands can: `git commit` runs the hooks of the repo, `go test`
and `make test` run code from the workspace, and a test can read anything
the OS user can. A deny rule on Bash is text matching. `auto` is not an
enforcement boundary: it ignores the allow list for the file tools (it
read `/etc/hosts` and every file outside the workspace in the probe),
and what its classifier approves (the owner's `curl`) cannot be
measured without a real login. The sandbox (`settings.sandbox`, bubblewrap
or Seatbelt) is the boundary that would stop a process once it runs; it
could not be measured in the ws-online pod (no user namespaces, no
`socat`) and is unverified on macOS. The state and the credentials of
other ws agents are protected from the file tools, not from a process the
child starts.

**Deviation from the owner's decision (2026-12-07).** The design chose
`auto` as the default and made a real-login check the condition for
keeping it ("if it fails there, the default becomes `accept-edits` plus
the allow list"). The owner's run on macOS failed that check: with `auto`
a child ran `git status; curl -s https://example.com` and `cat
/etc/hosts | head -1`, and read `/etc/hosts` and `config.toml` with the
file tools; only `Glob` of `state/` was denied. The measured fallback is
not `accept-edits` (it also approves `touch`, `rm`, `mv`, `cp`, `sed` and
redirects in the workspace on its own, so it never honours an allow
list) but `dontAsk`, which is why the default is `strict`. The
measurements are in
[permissions-research.md](../design/agent-sessions/permissions-research.md)
(1 036 rows, Claude Code 2.1.337 against the fake) and the regression
rows in `e2e/claude/strict_test.go`.

*Not changed: the `--bg` runner stays `auto`.* The built-in roles
(`implementer`, `reviewer`, `verifier`) carry `claude_args = ["--permission-mode",
"auto"]` and their guides show it. That is the `--bg` (`--runner claude`)
runner, which this decision does not touch; only `--runner claude-headless`
defaults to `strict`. *Follow-up:* a role's `claude_allow` that names a
dangerous command only warns; refusing it unless the role is trusted is not
implemented.

**D7. Opt-in, then measured.** `--runner claude-headless` (flag, role
config or `[runner.roles.<role>] runner`) selects it; nothing else
changes. It becomes the default only after the measured runs in the
design's rollout section, recorded in a later ADR. Until then `--bg` stays
the default and every `--bg` path keeps working.

**D8. Drain, don't migrate.** Existing `--bg` sessions finish or are
removed on the Claude daemon as today; no `--bg` conversation is moved to
`claude -p`, though measurement shows a copied transcript would resume.

**D9. Status that names the cause, on both paths.** `ws machine wait`,
`children` and `logs` report `blocked` with a reason (`approval`,
`input`, `signed_out`, `limited`, `failed`, and for headless children
`interrupted`, D10) instead of `missing`, only while the child has recorded
no verdict (a verdict always wins, so an interrupted child that was resumed
and finished reports the verdict its resumed run recorded, and one stopped
on purpose with no verdict is `missing`): from the session's
`status.json` for headless children, and from `claude agents --json`'s
`state` and `waitingFor` for `--bg` children.

**D10. Finer resume: an interrupted turn is recorded, not replayed.**
Before the daemon writes a user message (the first prompt or a later
one) to `claude`'s stdin, it writes an in-flight marker,
`state/<id>/runner/inflight.json` (`{"step":n,"since":<time>}`, atomic,
0600; no message text), and it removes the marker when that turn's
`result` arrives. On daemon shutdown (restart, upgrade, `ws daemon
stop`) it SIGTERMs every `claude` group, waits 10 s, then SIGKILLs the
group. At daemon boot `Reconcile` takes every headless run whose `exit`
is unset: if a `claude` recorded in `child_pid` (with its start time) is
still alive, its group is stopped the same way first; then, if a marker
exists, the daemon appends an `interrupted` event to `transcript.jsonl`
(`step`, `since`, `reason`: `daemon_restart`, or `claude_exited` when
`claude` died on its own mid-turn), sets `status.json`'s
`interrupted` field (`{"step":n,"since":…,"reason":…}`) with
`state = "idle"`, and deletes the marker. It does **not** resend the
last user message: tools may already have run. The parent sees the
interruption as `blocked: {"reason":"interrupted","detail":…}` in
`ws machine wait`, `children` and `logs`, and `ws machine wait`'s
`outcome` is `interrupted` for such a child with no verdict. The session
then waits, idle and with no `claude` process, for the next message
(the provider's `Send`, the send route, or `ws continue` run by a
person); that message clears `interrupted` and starts
`claude --resume <uuid>`. Sessions that were idle at shutdown come back
the same way, without the event. The one case that resends is a first
turn whose conversation is not on disk (`claude` never recorded it, so
no tool can have run): it starts again with `--session-id` and the
prompt.

**D11. State stays in files, behind a store.** This build keeps
`state/<id>/session` as a TOML file. Every reader and writer goes
through a small store interface with a file-backed implementation, the
seam for moving `ws` state to an embedded database later
([0094](0094-embedded-state-database.md), proposed).

### Why this option

1. Unmodified binary, documented flags (`-p`, stream-json, `--resume`,
   `--session-id`, `--setting-sources`, `--settings`, `--tools`,
   `--append-system-prompt`, `--permission-prompts`); only the `ask`
   policy uses the undocumented `stdio` prompt tool, and it is not the
   default.
2. No Claude daemon on the path: measured.
3. Status comes from events (`result`, `permission_denied`,
   `control_request`, `api_retry`, `api_error_status`), not from
   listings.
4. One process per session (`claude`), no second `ws` process beside
   it. Restarts and reboots resume the conversation with `--resume`
   (measured), and the in-flight marker tells the parent exactly which
   turn was cut off. Weak: a daemon restart or upgrade ends the current
   turn of every session, and background shells the agent started die
   with the `claude` process (unmeasured how much that matters).
5. The interface and records are neutral; `claude` appears only in the
   provider. Weak: one provider for now.
6. 60 % smaller first request, measured per session. Weak: the user's
   own skills, hooks and `CLAUDE.md` no longer help these children.
7. Token handling is a read into one process's env, which Claude Code
   then hides from tools and hooks.
8. Nothing changes for anyone who doesn't opt in.

## Alternatives

### Keep `--bg` and fix its symptoms

**Pros**

- No new runner; the live TUI and `claude attach` keep working.

**Cons**

- Every daemon-shaped cost stays (env, overlays, routing, restart, PTY
  send, `jobs/` parsing); only item D9 can be had this way, and it is
  included.

### Interactive `claude` in a `ws`-owned PTY

**Pros**

- Keeps the TUI.

**Cons**

- Brings back trust-dialog hangs and screen scraping for status and
  approvals; the hardest parts land on the least tested layer (ConPTY).
  Kept only as a later hand-off for people.

### The Agent SDK (TypeScript or Python) as a sidecar

**Pros**

- Typed callbacks for approvals.

**Cons**

- A second runtime and a bundled binary, and the SDK's terms point
  third-party developers to API keys. It speaks the same stream-json `ws`
  can speak from Go.

### The Messages API from `ws`'s own runner

**Pros**

- Fully provider-neutral, no Claude Code at all.

**Cons**

- Needs an API key (subscription use outside Claude Code isn't
  permitted), and loses Claude Code's tuned loop; local models have not
  done well. It stays a later provider behind D1.

### A host process per session (considered, deferred)

The first version of this ADR: the supervisor starts a detached
`ws runner claude <id>` per session, which alone holds `claude`'s pipes,
takes user turns from a spool directory (`runner/inbox/`), and is
resumed with backoff when it dies. It was built (tasks T7 and T8) and is
removed by T9.

**Pros**

- A `ws` daemon restart or upgrade doesn't touch running sessions: the
  hosts keep `claude`'s pipes and the new daemon adopts them.

**Cons**

- A second process (about 10 MiB, plus a spool, a stop file and an
  adopt protocol) per session, for a benefit that rarely applies. The
  owner's review: restarts and upgrades usually mean the whole system is
  upgraded; in Docker the whole container restarts, so the hosts die
  with the daemon anyway. It helps mostly the local desktop app, and
  there the cost is better met by finer resume (D10) than by extra
  processes.
- An upgraded daemon would still talk to hosts of the old version.

Deferred, not rejected: if measured use shows restarts of a long-lived
desktop daemon losing too much work, a host can come back behind the
same interface.

### An embedded database for state now

**Pros**

- One place for the data `ws` spreads over many files.

**Cons**

- A bigger change than this decision needs, with a process-model
  question of its own (see [0094](0094-embedded-state-database.md)).
  D11's store interface keeps the option open.

### A separate `state/<id>/session.json`

**Pros**

- The owner's first sketch; JSON.

**Cons**

- Two records of one session that can disagree. Extending the existing
  record (ADRs 0023, 0027) keeps one.

### `--bare`, or `--system-prompt` instead of appending

**Cons**

- `--bare` never reads OAuth, so it can't run on the user's subscription;
  `--system-prompt` replaces Claude Code's own prompt, which is the
  unmodified behaviour the owner wants to keep.

## Consequences

- **Easier:** exact env per start and resume (#169's delivery becomes
  `cmd.Env` plus the settings file), send without a PTY, no overlay
  daemons for these children, status with causes, a hermetic test of the
  real `claude` loop against a fake API in CI.
- **Harder:** `ws` owns process supervision of `claude` (pipes, groups,
  stops), the event schema, and a policy for approvals.
- **Lost on a `ws` daemon restart or upgrade:** the turn each headless
  session was in. The parent is told (`interrupted`) and decides what to
  send next.
- **Lost for opted-in children:** `claude agents`, `claude attach`,
  `claude logs` and the live TUI; the user's hooks, skills, MCP servers
  and `CLAUDE.md`. A conversation view and a hand-off to interactive
  `claude --resume` are follow-ups, not part of this decision.
- **Security (single-user, local).** The daemon socket stays 0600 in a
  0700 directory with a peer-uid check; the new routes (send, approve) are
  behind it and accept only the caller's descendants, as `ws machine`
  does. Status, marker, settings, transcript and stream files are 0600 in
  0700 directories. The token file must be a regular file not writable by
  group or others (the default one must be 0600); a looser default file is
  refused. The token lives only in the daemon's memory and the child's
  environment (`/proc/<pid>/environ` is readable by the same user only).
  Transcripts and the stream tee hold tool output, like Claude's own
  transcripts, and are redacted for known secret names before writing.
  `-p` has no trust dialog, so `ws` runs `claude -p` only in directories
  it created under the workspaces root (ADR 0091). No authorization
  beyond "same user" is added: `ws` is single-user.
- **Terms.** `ws` runs the unmodified `claude` binary the user installed,
  on the user's own login or the user's own `setup-token` token, for that
  one user. It does not offer a login, does not proxy or alter requests,
  and does not store tokens: it reads one the user put in place. A
  multi-user deployment that runs other people's work on one person's
  subscription is outside this decision and not permitted by the terms;
  such a setup needs per-user API keys. Heavy parallel use may exceed
  "ordinary, individual usage" of a plan; that is the same risk as with
  `--bg` today.
- **Numbering:** the environment-variables study proposes its ADR as
  "0091", which is taken by
  [0091](0091-session-in-workspace-directory.md). 0093 is this ADR and
  0094 is the embedded state database
  ([0094](0094-embedded-state-database.md)), so the env-vars ADR takes
  **0095** when it lands (it was earmarked 0093 before, then 0094).
- **Conformance:** `internal/session` tests the interface's state
  mapping; the daemon's session tests drive a fake `claude` and the Go
  fake API, including a daemon stop mid-turn (marker, `interrupted`, no
  resend);
  an `e2e` scenario runs the real binary against the fake; `make lint`
  keeps `exec.Command("claude")` inside `internal/claude`.
- **Unverified:** a real subscription token with `-p` outside the daemon;
  `--permission-mode auto` with a real login (against the fake its safety
  check reports itself unavailable and denies risky commands); the
  subscription usage-limit event; resuming a `--bg` conversation in place;
  macOS and Windows.

## References

[^measured]: Measured 2026-12-06 in the ws-online pod, Linux 6.18.63-talos, Claude Code 2.1.337, against a local fake Anthropic Messages API (`ANTHROPIC_BASE_URL`, `ANTHROPIC_API_KEY=fake`), fresh `CLAUDE_CONFIG_DIR`s, one run per case. Owner-run token sizes from `measure-minimal.sh` (Haiku, real login). Full commands and outputs: [constraints.md](../design/agent-sessions/constraints.md).
[^legal]: Anthropic, "Legal and compliance." <https://code.claude.com/docs/en/legal-and-compliance> (accessed 2026-12-06, as quoted in the off-daemon study). "Anthropic does not permit third-party developers to offer Claude.ai login into their own applications, or to route requests through Free, Pro, Max, or Ultra plan credentials on behalf of their users."
