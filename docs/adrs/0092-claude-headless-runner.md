# 0092. Unattended Claude children can run as headless `claude -p` processes under the `ws` daemon, behind a provider-neutral session interface, opt-in until measured runs make it the default

- Status: Proposed
- Date: 2026-12-06
- Amends: [0071](0071-claude-code-default-runner-as-peer.md) (adds a
  runner value), [0063](0063-runner-children-are-supervised-sessions.md)
  (a second kind of supervised session),
  the session record of [0023](0023-shell-session-keeps-creation-lock.md) and [0027](0027-respawn-lock-and-record-versions.md) (version 3)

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
   resuming the same conversation.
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
[constraints.md](../design/claude-headless/constraints.md)[^measured].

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
  SIGTERM exits 143 with no orphans; SIGKILL leaves the running tool's
  processes behind. An idle process holds about 206 MiB.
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

We will add a runner, `claude-headless`, for unattended children, behind
a provider-neutral session interface in the `ws` daemon.

**D1. The session interface.** One Go interface in a new package names
sessions by `Ref{Provider, ID}` and offers `Start`, `Resume`, `Send`,
`Approve`, `Stop`, `Status` and `Events`, with one event schema and one
status vocabulary (`starting`, `working`, `idle`, `needs_approval`,
`signed_out`, `limited`, `stopped`, `failed`). `claude-headless` is its
first provider; the `ws` runner and the `--bg` path keep their code and
are wrapped later. Signatures are in the
[design](../design/claude-headless/design.md).

**D2. A host process per session.** The daemon's existing supervisor
starts `ws runner claude <id>` exactly as it starts `ws runner run <id>`.
That host is the only process that talks to `claude`: it starts
`claude -p --input-format stream-json --output-format stream-json
--verbose` with `--session-id <uuid>` the first time and `--resume <uuid>`
after, in the workspace directory, in its own process group; feeds it
user turns from a spool directory; reads its events; writes
`status.json`, the neutral `transcript.jsonl` that `ws machine logs`
already reads, and a raw `stream.jsonl` tee; answers approvals by policy;
and stops it by closing stdin, then SIGTERM to the group, then SIGKILL.
Because the host, not the daemon, holds the pipes, a daemon restart
doesn't touch running sessions. A host that dies is resumed by the
supervisor with its backoff and at daemon boot; `--resume` picks up the
conversation.

**D3. The session record is the source of ownership.** `state/<id>/session`
becomes version 3 and records `provider`, `provider_session` (the id the
provider uses), `conversation` (Claude's uuid), `config_dir` and
`runner` (`claude-bg`, `claude-headless` or `ws`) for every agent,
`--bg` ones included. `ws` dispatches every command by this record, never
by which listing a session appears in.

**D4. The minimal profile.** The host always passes
`--setting-sources ''`, `--strict-mcp-config`, `--disable-slash-commands`,
`--tools=<role's list>`, `--settings state/<id>/claude-headless/settings.json`
and `--append-system-prompt <ws instructions>`, plus `--model`, and the
permission flags of D6. The settings file (0600) holds
`autoMemoryEnabled: false`, the role's permission rules and any `ws`
hooks, and is where #169's resolved env will go. The user's hooks,
`CLAUDE.md`, MCP servers and skills don't load in this profile; that is
accepted. `--bare` and `--system-prompt` are never used. The profile is
recorded per session and its size measured from the first `result`'s
usage.

**D5. Token source.** The host builds `claude`'s environment itself. If
`ANTHROPIC_API_KEY` or `CLAUDE_CODE_OAUTH_TOKEN` is in its environment
(the daemon's, or `secrets.env` per ADR 0085) it passes through
unchanged. Otherwise it reads the file named by `WS_CLAUDE_TOKEN_FILE`,
else `CONFIG_DIR/state/.claude-oauth-token`, and sets
`CLAUDE_CODE_OAUTH_TOKEN` in the child's `cmd.Env` only. With neither,
the CLI's own login applies. `ws` never writes the token anywhere; it
records only where it came from (`env`, `file`, `cli-login`). The token
never appears in argv, logs, state, events, the UI or `ws llm` text.

**D6. Unattended approvals by policy.** Each role names a permission
policy. The default for unattended children is `--permission-mode auto`
with `--permission-prompts none` plus the role's allow and deny rules in
the settings file: nothing can block on a prompt; a denial is an event
the agent and `ws` both see. The policy `ask` passes
`--permission-prompt-tool stdio` and parks the session in
`needs_approval` until `Approve` answers or `approval_timeout` (default
10 min) denies.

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
`input`, `signed_out`, `limited`, `failed`) instead of `missing`: from
the host's status for headless children, and from `claude agents
--json`'s `state` and `waitingFor` for `--bg` children.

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
4. The host owns the pipes and the supervisor resumes it, so daemon
   restarts and reboots are covered by machinery that already exists.
   Weak: background shells the agent started die with the `claude`
   process (unmeasured how much that matters).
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

### The daemon holds `claude`'s pipes directly

**Pros**

- One process fewer per session.

**Cons**

- Every `ws` daemon restart or upgrade would close every session's stdin
  and end its turn; the supervisor's adopt-and-resume model assumes
  detached children.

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
- **Lost for opted-in children:** `claude agents`, `claude attach`,
  `claude logs` and the live TUI; the user's hooks, skills, MCP servers
  and `CLAUDE.md`. A conversation view and a hand-off to interactive
  `claude --resume` are follow-ups, not part of this decision.
- **Security (single-user, local).** The daemon socket stays 0600 in a
  0700 directory with a peer-uid check; the new routes (send, approve) are
  behind it and accept only the caller's descendants, as `ws machine`
  does. Spool, status, settings, transcript and stream files are 0600 in
  0700 directories. The token file must be a regular file not writable by
  group or others (the default one must be 0600); a looser default file is
  refused. The token lives only in the host's memory and the child's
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
  [0091](0091-session-in-workspace-directory.md); with this ADR at 0092 it
  must be renumbered to **0093** or later when it lands.
- **Conformance:** `internal/session` tests the interface's state
  mapping; the host's tests drive a fake `claude` and the Go fake API;
  an `e2e` scenario runs the real binary against the fake; `make lint`
  keeps `exec.Command("claude")` inside `internal/claude`.
- **Unverified:** a real subscription token with `-p` outside the daemon;
  `--permission-mode auto` with a real login (against the fake its safety
  check reports itself unavailable and denies risky commands); the
  subscription usage-limit event; resuming a `--bg` conversation in place;
  macOS and Windows.

## References

[^measured]: Measured 2026-12-06 in the ws-online pod, Linux 6.18.63-talos, Claude Code 2.1.337, against a local fake Anthropic Messages API (`ANTHROPIC_BASE_URL`, `ANTHROPIC_API_KEY=fake`), fresh `CLAUDE_CONFIG_DIR`s, one run per case. Owner-run token sizes from `measure-minimal.sh` (Haiku, real login). Full commands and outputs: [constraints.md](../design/claude-headless/constraints.md).
[^legal]: Anthropic, "Legal and compliance." <https://code.claude.com/docs/en/legal-and-compliance> (accessed 2026-12-06, as quoted in the off-daemon study). "Anthropic does not permit third-party developers to offer Claude.ai login into their own applications, or to route requests through Free, Pro, Max, or Ultra plan credentials on behalf of their users."
