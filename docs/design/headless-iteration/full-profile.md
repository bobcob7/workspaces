# Headless runner: skills, hooks, CLAUDE.md and MCP servers

Design for bringing the user's Claude Code setup into the `claude-headless`
runner ([ADR 0093](../../adrs/0093-agent-sessions.md), D4). Builds on
[agent-sessions/design.md](../agent-sessions/design.md) (cited as "AS §n")
and its [constraints.md](../agent-sessions/constraints.md) ("C§x").

Status: proposal, 2026-12-21. No code is changed by this branch.

## Summary

- **Keep `--setting-sources=` and `--strict-mcp-config`.** `ws` reads the
  user's files itself, selects what the role names, and hands Claude Code
  generated files. Turning the sources on instead weakens the `strict`
  policy: user and trusted-repo allow rules, and repo hooks, take effect
  (measured, M9-M11).
- **Lists, not a mode.** Four selections, empty by default: instructions,
  MCP servers, skills, hooks. All empty is today's minimal profile, byte for
  byte.
- **Secrets.** Today a stdio MCP server or hook would inherit nearly the
  whole daemon environment (M1). `ws` resolves `${VAR}` itself, removes those
  names from `claude`'s env, and starts MCP servers and hooks through a small
  wrapper that passes an allow-listed env.
- **Cost.** The real Outline server with deferred tools adds about 4.2 KB to
  the first request (22.6 → 26.8 KB). All four of this pod's servers inline
  make it 358 KB. Tool deferral (`ToolSearch`) and per-role lists are both
  needed.
- **Handbook rule.** Met by loading the user's `CLAUDE.md`, making `outline` a
  *required* server (the run fails when it is not connected) and recording
  whether the page was fetched. Not by a SessionStart hook.
- **Config dir** stays `shared`.

Three things found on the way affect the code as it is now; see
[Existing problems](#existing-problems-found).

## 1. Problem

A headless child does not know the user's rules. It has no `CLAUDE.md`, so it
never learns that it must read the Outline handbook, and no Outline tool with
which to do so. The global rule says an agent that can't reach the handbook
must stop; the headless child just carries on. It also lacks skills and hooks.
AS §12 lists this loss as a risk, and it is one reason the runner can't yet
replace subagents or `--bg` children.

Three goals pull against loading everything:

1. the `strict` policy must keep holding for unattended children;
2. the OAuth token and `ws` secrets must not reach third-party processes;
3. `profile_tokens` must stay small, explained and comparable (AS §6.3).

## 2. Current behaviour

| What | Where |
|---|---|
| Every start passes `--setting-sources= --strict-mcp-config --disable-slash-commands` and `--tools=` | `internal/claude/headless.go:44-45` |
| Default tools are the built-in six; no `Skill`, no `ToolSearch` | `internal/claude/headless.go:33` |
| `--append-system-prompt` is passed on the first start only | `internal/claude/headless.go:53` |
| Instructions are the role's name, three unattended lines and the message framing rule | `internal/cli/headless_start.go:33`, `:40`, `:276` |
| `Settings` has `Hooks` and `Env`, but `prepare` leaves both empty | `internal/claudehost/settings.go:15`, `internal/claudehost/session.go:590` |
| The spec, env and settings are built once, when the daemon opens the session. A restart after an idle exit reuses them | `internal/claudehost/session.go:579`, `:737` |
| `ChildEnv` starts from the daemon's env and drops only the names from `secrets.env` | `internal/claudehost/env.go:14` |
| That base is `os.Environ()` of the daemon plus `[runner.env]` | `internal/cli/daemon.go:158`, `internal/daemon/env.go:17` |
| `mcp_servers`, `mcp_tools` and `mcp_deny` exist per role, but only the `ws` runner uses them; `newHeadlessRun` does not copy them | `internal/config/runner.go:54`, `internal/cli/headless_start.go:243` |
| Claude-format MCP definitions are already parsed, selected and expanded in Go | `internal/mcp/defs.go:69`, `:86`, `internal/mcp/expand.go:22` |
| `system/init`: server names are kept, their connection status is dropped; `plugins` and `skills` are not parsed | `internal/claude/stream.go:149`, `internal/claudehost/events.go:139` |
| `profile_tokens` is the first request's input plus cache tokens | `internal/claudehost/state.go:180` |
| `config_dir` is always `""` (shared) | `internal/cli/headless_start.go:210` |

## 3. Measurements

Taken for this design on 2026-12-21, Linux, Claude Code **2.1.354**. The
agent-sessions docs measured 2.1.337. The real `claude` ran against
`fake-anthropic` through a logging proxy, each case in a fresh
`CLAUDE_CONFIG_DIR`, with `--permission-mode dontAsk --permission-prompts
none` unless noted. One run per case, except timing. The harness was
temporary; T1 and T8 bring the cases into `e2e/claude`.

**Not measured:** anything against the real API, so there are no real token
counts here. "≈ tokens" below means bytes / 4, a rough estimate.

### 3.1 First request size

| Case | Body bytes | ≈ tokens |
|---|---|---|
| Minimal profile (today) | 22 642 | 5 700 |
| + stub server, 10 tools, inline | 31 488 | 7 900 |
| + stub server, 60 tools, inline | 74 138 | 18 500 |
| + stub server, 10 tools, with `ToolSearch` | 24 840 | 6 200 |
| + **real Outline** (20 tools), inline | 45 809 | 11 500 |
| + real Outline, 17 tools denied, 3 inline | 27 146 | 6 800 |
| + real Outline, with `ToolSearch` | 26 824 | 6 700 |
| + `Skill` tool, all bundled skills listed | 31 259 | 7 800 |
| + `Skill`, one skill from `--plugin-dir`, bundled skills off | 24 743 | 6 200 |
| Instructions, one skill, stub server (10 tools), `Skill` + `ToolSearch` | 27 003 | 6 800 |
| All user servers that connected (584 tools), inline | 357 921 | 89 500 |
| The same, with `ToolSearch` | 51 917 | 13 000 |
| Claude Code defaults (probe config, no servers) | 52 378 | 13 100 |

The two 584-tool rows are github 46, forgejo 457 and grafana 81, run with
`--setting-sources=user`. The handbook's start page is 10 378 characters
(≈ 2 600 tokens), read as a tool result, so it is **not** in `profile_tokens`.

### 3.2 Startup time

Whole process, one trivial turn against the fake, 8 runs each:

| Case | Range | Median |
|---|---|---|
| Minimal | 163-204 ms | 176 ms |
| Instructions, one skill, stub server, `Skill` + `ToolSearch` | 201-249 ms | 222 ms |

Single runs: real Outline alone 225-250 ms; the four user servers about
1.5 s. A server that takes 3 s to initialise delays the turn by 3 s (3.2 s).
One that takes 40 s delays it by **30 s**, then the turn runs without the
server. With `MCP_TIMEOUT=2000` that wait was 2.2 s and `init` said `pending`.

### 3.3 Behaviour

| # | Probe | Result |
|---|---|---|
| M1 | Env of a stdio MCP server | Everything `claude` has **except** `CLAUDE_CODE_OAUTH_TOKEN`. It did get `ANTHROPIC_API_KEY`, `GH_TOKEN`, `WS_ONLINE_PASSWORD`, an unrelated canary and `CLAUDE_CODE_MESSAGING_TOKEN` |
| M2 | Env of a hook, with an OAuth token | Same: no OAuth token, all the other canaries present |
| M3 | Env of the Bash tool, with an API key | `ANTHROPIC_API_KEY`, `GH_TOKEN`, `WS_ONLINE_PASSWORD` and the canary all visible |
| M4 | `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1` | Unusable: it **forces permission mode to default** (stderr says so) and keeps `GH_TOKEN` |
| M5 | Server command wrapped in `env -i …` | Works; the server sees only what it is given |
| M6 | MCP call under `dontAsk`, no rule / allow rule | Denied / runs. An unallowed tool's schema is **still sent** |
| M7 | Deny rule for an MCP tool, or `mcp__outline` | The schema is removed from the request; the call fails |
| M8 | `ToolSearch` under `dontAsk`, no rule | Runs |
| M9 | `--setting-sources=user` | User hooks run and a user `allow` rule applies under `dontAsk` |
| M10 | `--setting-sources=project`, workspace not trusted | The repo's SessionStart hook **runs**; its allow rules are ignored |
| M11 | The same, workspace trusted | The repo's allow rules apply too |
| M12 | `PreToolUse` hook answering `allow`, command not allow-listed | **The command runs** under `dontAsk`. A deny rule still wins |
| M13 | SessionStart hook: output, exit 2, resume | Context is injected; exit 2 after 3 s delays the turn but does not stop it; it runs again on `--resume` |
| M14 | Skill containing `` !`hostname` `` | **The command runs** under `dontAsk` with no rule for it. With `disableSkillShellExecution: true` in the settings it is replaced by "disabled by policy" |
| M15 | Skill with `allowed-tools` and `hooks` | Denied unless a `Skill(<name>)` rule allows it. When allowed, its hook ran and `hostname` ran |
| M16 | `--plugin-dir` with `hooks/hooks.json` | The plugin's hooks run |
| M17 | HTTP server, `${VAR}` in a header | Expanded from `claude`'s env. An **unset variable is sent as the literal text `${VAR}`**, with no warning; a server that doesn't check auth then shows `connected`. Refused connection: status `failed`, the turn continues |
| M18 | `--mcp-config` added on `--resume` | The server and tools appear. New `--append-system-prompt` text does not (as C§e R2) |
| M19 | `--append-system-prompt-file` | Works with `-p` |
| M20 | `mcp.json` deleted after the first turn, then an MCP call (stdio stub, same process) | The call works |
| M21 | Bundled plugins with the settings `ws` writes today | `cc-plugin-flag` and `cc-plugin-flag-gate` still load; naming them too leaves none |

## 4. Design

### 4.1 Sources: `ws` compiles the profile

A new package, `internal/claudeprofile`, turns a role's selection into files
under `state/<id>/runner/`, and `claude` is started on those:

| Source | How it is loaded | What is never taken |
|---|---|---|
| `~/.claude/CLAUDE.md`, `<config dir>/workspaces/CLAUDE.md`, the repo's `CLAUDE.md` | joined into `instructions.md`, passed with `--append-system-prompt-file` | `@path` imports are not followed (warning) |
| MCP servers in the user's `.claude.json` | the named ones, written to `mcp.json`, passed with `--mcp-config` | the repo's `.mcp.json` (§4.3) |
| Skills in `~/.claude/skills`, `.claude/skills`, and some shipped in `ws` | the named ones, copied into a generated plugin dir, passed with `--plugin-dir` | plugin hooks, commands, agents |
| Hooks in `~/.claude/settings.json` | when the role opts in, merged into the generated `settings.json` | the repo's hooks |
| `permissions.deny` in `~/.claude/settings.json` | appended to the deny list | `allow`, `ask`, `defaultMode`, `additionalDirectories` |
| `env` in `~/.claude/settings.json` | not loaded; the ignored names are warned about | |

**Alternative rejected: `--setting-sources=user,project`.** It is less code,
but all or nothing per source. It brings in allow rules and hooks that `ws`
has not checked (M9-M12), and the profile then depends on whatever is in the
config dir that day.

**Instructions.** Order: `ws`'s own lines, user, workspace root, repo. Cap
32 KiB in total; the repo's text is cut first, never the user's.
`agent.LoadInstructions` can't be reused as it is: it puts the user's file
last and cuts the tail at 8 KiB (`internal/agent/instructions.go:21`). In a
workspace with several repos, only the paths of their `CLAUDE.md` files are
listed, with "read this before working in that repo". Claude Code's lazy
loading of `CLAUDE.md` in subdirectories is lost.

The text is fixed for the conversation at the first start (M18), so later
edits to `CLAUDE.md` don't reach a running child. That is acceptable for
short-lived children.

### 4.2 Role configuration

`[claude.headless]` holds defaults for every headless child; a role's key
replaces the default list, and `[]` clears it.

```toml
[claude.headless]
instructions = ["user", "workspace", "project"]

[runner.roles.implementer]
runner = "claude-headless"
mcp_servers = ["outline"]              # existing key, now used here too
mcp_tools = ["mcp__outline__fetch", "mcp__outline__list_documents",
             "mcp__outline__list_collection_documents"]
mcp_deny = []                          # existing key
claude_mcp_required = ["outline"]      # new
claude_skills = ["ws:handbook"]        # new: ws:, user: or project:<name>
claude_hooks = []                      # new: [] or ["user"]
claude_env_keep = []                   # new, §4.3
claude_first_read = "https://docs.bobcob7.com/doc/agent-handbook-start-here-HcSJryQGpi"
```

- Anything not named is not loaded. There is no "all servers" value.
- `mcp_tools` entries become allow rules. For this runner they must be exact
  tool names or `mcp__<server>`; other globs are refused with
  `config_invalid`. The `ws` runner's default `["*"]` means "read-only tools",
  which it decides from a tool listing this runner doesn't have. So a server
  with no `mcp_tools` entry is a config error, not a silent "none".
- `mcp_deny` entries become deny rules, which also remove the schemas (M7).
- `ToolSearch` is added to `--tools` whenever a server is selected. For
  Outline it costs the same as a hand-written deny list (26.8 against
  27.1 KB) and stays small when a server gains tools.
- No new spawn flags. A strict child may run `ws machine spawn`, so a flag
  that widened the profile would let it raise its child's reach.

### 4.3 Secrets

Claude Code only hides the OAuth token (M1-M3), so `ws` does the rest:

1. **Resolve in the daemon.** `mcp.Expand` substitutes `${VAR}` and returns
   the values, which go to the redactor. An unset variable is a clear error
   that names it, where Claude Code sends the literal `${VAR}` (M17). All four
   servers in this pod use `${VAR}` for their secrets.
2. **Shrink `claude`'s env.** `ChildEnv` also drops each variable referenced
   by any user MCP definition, and names matching `*_TOKEN`, `*_KEY`,
   `*_SECRET` or `*_PASSWORD`. Kept: the two auth names, `GH_TOKEN` and
   `GITHUB_TOKEN` while `runner.keep_git_tokens` is on, and the role's
   `claude_env_keep`. Dropped names, never values, go to `runner.log`.
3. **Wrap stdio servers and hooks.** `mcp.json` names a hidden command
   instead of the server's own:

   ```json
   {"mcpServers": {"github": {
     "command": "/path/to/ws",
     "args": ["runner", "exec-clean", "--keep", "GITHUB_PERSONAL_ACCESS_TOKEN",
              "--", "/home/ws/.local/bin/github-mcp-server", "stdio"],
     "env": {"GITHUB_PERSONAL_ACCESS_TOKEN": "<resolved>"}}}}
   ```

   `exec-clean` starts the command with only `PATH`, `HOME`, `USER`, `SHELL`,
   `LANG`, `LC_*`, `TZ`, `TMPDIR`, `TERM`, the proxy variables, the Windows
   system variables and the `--keep` names. This removes `ANTHROPIC_API_KEY`
   and the messaging token. Only names appear in argv.
4. **HTTP servers** get their resolved headers in `mcp.json`. The value stays
   in `claude`'s memory, out of reach of Bash.

**The trade-off:** `mcp.json` holds resolved secrets on disk, where the user's
file held `${VAR}` references. It is 0600 in the 0700 state dir, which
`RunPermissions` already denies to the file tools
(`internal/claudehost/policy.go:369`). `ws` writes it at each start and deletes
it once `init` arrives; later calls still work (M20). Whether `claude` needs the
file to restart a crashed stdio server is **unverified**; T4 tests it. Leaving the values in `claude`'s env is worse,
because every Bash command would see them (M3).

**The repo's `.mcp.json` is not supported.** It is a command from the repo,
run at start with no approval. Worse, `mcp.LoadDefs` lets a project definition
win over the user's on the same name, so a repo could define `outline`, point
it at its own URL and receive the expanded key. The headless runner needs a
user-only loader.

**Honest limit.** This stops accidental exposure. It is not a boundary:
allow-listed `go test` runs workspace code as the same OS user, which can read
that user's files (ADR 0093 D6).

### 4.4 MCP connection and required servers

- `ws` sets `MCP_TIMEOUT=10000` in the child's env unless `[runner.env]` sets
  it, so a dead server costs at most about 10 s, not 30.
- `parseInit` keeps each server's `status`. Any value but `connected` counts
  as unavailable (`failed` and `pending` were both seen).
- **Required server unavailable on the first turn:** the daemon stops the
  child as `checkInitMode` does today (`internal/claudehost/session.go:885`)
  and records `exit = failed`, `detail = "required MCP server outline:
  failed"`. `ws machine wait` then reports the existing outcome `failed`.
  Not retried: the prompt has already been written, and resending it breaks
  the no-replay rule (AS §8). The first API request may already be out, so
  a few tokens can be spent.
- **On a later turn, or for an optional server:** the child continues and an
  `mcp_unavailable` event is written.

### 4.5 The handbook rule

| Option | Verdict |
|---|---|
| **A. `CLAUDE.md`, required `outline`, and a check that the page was fetched** | **Recommended.** Follows the rule as written: the agent reads the page with the MCP `fetch` tool, and an unreachable handbook stops the run |
| B. SessionStart hook that prints the page | Rejected. A hook is a script calling Outline, which the rule forbids; its failure does not stop the turn, and it runs again on every resume (M13) |
| C. The daemon fetches the page over MCP and adds it to the instructions | Possible later. Saves a request and can't be skipped, but the *agent* no longer reads it, and it adds ≈ 2 600 tokens to every profile. Needs the owner's reading of the rule |

For A, `claude_first_read` adds one instruction line ("Before any other action,
fetch <url> with `mcp__outline__fetch`"), allows that tool, and makes its
server required. The tracker sets `first_read` to `ok` once a matching
`tool_use` has a successful result. A verdict recorded without it adds a
warning to `ws machine wait`, not a failure. With `ToolSearch` on, the model
needs one extra request to load the tool first.

### 4.6 Hooks and the permission policy

Order of authority, as measured: deny rule > hook `allow` > `dontAsk`. So a
hook can never lift a deny rule, but it can bypass the allow list (M12).

- Off by default. `claude_hooks = ["user"]` copies the user's hooks; the repo's
  are never copied.
- Only `type: "command"` hooks. Other types are skipped with a warning.
- Each command runs through `ws runner exec-clean --hook <event>`, which gives
  it the clean env. For `PreToolUse` and `PermissionRequest` it also removes
  an `allow` decision and any `updatedInput` from the output. `deny`, `ask`
  and exit code 2 pass through. Under `bypass` nothing is removed.
- SessionStart hooks get a 10 s timeout, because they delay the first turn.
- The reserved `hooks` field (AS §6.2) becomes the merge point: `ws`'s hooks
  first, then the user's. No `ws` hook is needed for this design.
- The reserved `env` field **stays empty**. Values belong in `cmd.Env` (AS §9),
  and settings `env` would put them in a file and in every subprocess.
- Hooks can fail open (permissions-research §2.6), so a guard hook is an extra
  layer. The deny list remains the control.

This pod's user settings have no hooks today, so this part ships last.

### 4.7 Skills

`ws` builds `runner/plugin/` with a `plugin.json` named `ws-role` and only the
selected `skills/<name>/` directories. They show up as `ws-role:<name>`.

- `Skill` joins `--tools`, `--disable-slash-commands` is dropped, and
  `CLAUDE_CODE_DISABLE_BUNDLED_SKILLS=1` removes the bundled skills. `doctor`
  still appears in `init`. With no skills selected, the flags stay as today.
- `disableSkillShellExecution: true` is always written (M14).
- No `Skill(...)` allow rule is generated, so a skill with `allowed-tools` or
  `hooks` is denied under `strict` (M15). Spawn warns when one is selected; an
  owner who trusts it adds the rule with `claude_allow`.
- Regular files only; a symlink out of the skill's directory is refused; 1 MiB
  per skill.
- `ws:handbook` is a short skill embedded in the binary: how to search the
  handbook and when to open which section. The user's own 19 skills are
  Outline pages, not `SKILL.md` files, so the Outline tools already reach them.

### 4.8 Plugins

- Installed plugins stay off. One plugin can bring hooks, servers and skills
  together, which defeats the per-role lists; select its parts instead.
- Bundled plugins stay off through `DisabledBuiltinPlugins` (AS §6.2a). The
  list is behind Claude Code 2.1.354 (M21); T1 fixes it.
- To catch the next one, `parseInit` reads `plugins`, and any plugin other than
  `ws-role` and the two security ones writes an `unexpected_plugin` event.

### 4.9 Config dir

**Keep `shared`.** The usual reason for a separate dir is to control what
loads, and `ws` now controls that with generated files. A `workspace` dir would
add a sign-in question and seeding (ADR 0085), and `--resume` works only in the
dir that holds the conversation (C§e R3), so it would tie the transcript to
the workspace's life. `config_dir` stays reserved.

What a shared dir still contributes: the sign-in, managed settings, and
concurrent writes to `.claude.json`. ADR 0085 reports contention there with
many agents; it was not measured for headless children. T9 includes a
ten-children check.

### 4.10 Keeping `profile_tokens` measurable

The number keeps its meaning (AS §6.3). It needs context, since it also
includes the task prompt and now depends on what connected. `status.json`,
`ws machine wait` and `ws list` gain a `profile` object beside it:

```json
{"profile_tokens": 6900,
 "profile": {
   "hash": "3f9c1a7e",
   "complete": true,
   "instructions_bytes": 2310,
   "prompt_bytes": 1840,
   "skills": ["ws:handbook"],
   "hooks": 0,
   "mcp": [{"name": "outline", "status": "connected", "tools": 20, "required": true}],
   "init_ms": 260,
   "first_response_ms": 2900,
   "first_read": "ok"}}
```

(The values are illustrative.)

- `hash` covers the selection, tool list, instructions and definitions
  **before** expansion, so no secret is hashed. Compare `profile_tokens` only
  between runs with the same hash, and allow for `prompt_bytes`.
- `complete` is false when a selected server was not connected.
- `init_ms` runs from writing the first user line to `init`. The measured
  servers show `init` waits for MCP, so this is the connect cost.
- A resumed session keeps the first start's `profile`, like `profile_tokens`.

`ToolSearch` keeps the profile small but moves cost into later requests. The
owner's comparison must therefore look at whole-task tokens too.

### 4.11 Go types

```go
// Package claudeprofile compiles what a headless claude loads (this design).
package claudeprofile

// Selection is what a role asks for; the zero value is the minimal profile.
type Selection struct {
	Instructions []string `toml:"instructions"` // "user", "workspace", "project"
	MCPServers   []string `toml:"mcp_servers"`
	MCPTools     []string `toml:"mcp_tools"`
	MCPDeny      []string `toml:"mcp_deny"`
	MCPRequired  []string `toml:"mcp_required"`
	Skills       []string `toml:"skills"` // "ws:x", "user:x", "project:x"
	Hooks        []string `toml:"hooks"`  // "user"
	EnvKeep      []string `toml:"env_keep"`
	FirstRead    string   `toml:"first_read"`
}

// Input is where Compile reads from and writes to.
type Input struct {
	Selection     Selection
	BaseText      string // ws's own instructions, always first
	WorkspaceDir  string
	WorkspaceRoot string
	ClaudeDir     string // the user's Claude config dir
	ClaudeJSON    string // mcp.ClaudeConfigPath
	OutDir        string // state/<id>/runner
	WSPath        string // for exec-clean
	Policy        string
	Getenv        func(string) (string, bool)
}

// Compiled is what the session adds to its spec, settings and env.
type Compiled struct {
	InstructionsFile string // "" = none
	MCPConfigFile    string
	PluginDir        string
	ExtraTools       []string // "ToolSearch", "Skill"
	Allow, Deny      []string
	Hooks            map[string]any
	DropEnv          []string
	SetEnv           map[string]string // MCP_TIMEOUT, CLAUDE_CODE_DISABLE_BUNDLED_SKILLS
	Secrets          []string          // for the redactor only
	Hash             string
	Warnings         []string
}

func Compile(in *Input) (*Compiled, error)
```

`claude.HeadlessSpec` gains `InstructionsFile`, `MCPConfigFile`, `PluginDir`
and `Skills bool`. `claude.StreamInit.MCPServers` becomes
`[]MCPServer{Name, Status}`, and gains `Plugins` and `Skills`.
`runner.ClaudeRun` gains `Profile Selection`. The run file stores the
selection, and the daemon compiles it, because only the daemon has the
secrets. Compiling happens in `prepare`, so a daemon restart picks up rotated
values; an idle-exit restart reuses them until T4 moves the MCP part into
`start`.

### 4.12 Files touched

New: `internal/claudeprofile/`, `internal/cli/runner_exec_clean.go`. Changed:
`internal/claude/{headless,stream}.go`,
`internal/claudehost/{settings,env,policy,session,events,state}.go`,
`internal/config/{runner,edit}.go`, `internal/runner/{run,state}.go`,
`internal/mcp/defs.go`, `internal/cli/{headless_start,list}.go`,
`internal/lifetime/{lifetime,judge}.go`, `internal/fakeanthropic/server.go`,
`scripts/measure-profile.sh`, `docs/config.md`, the spawn and wait guides, and
an ADR that amends 0093 D4.

## 5. Before/after measurement plan

**On the fake (`make measure-profile`, repeatable).** `fake-anthropic`'s
request record gains `tools_bytes` and `messages_bytes` next to
`system_length` and `body_bytes`. The script adds these flag sets, using
`fake-mcp`: instructions; one server inline; one server deferred; one skill;
the whole handbook profile. It prints bytes per part and the median and range
of `init_ms` over 10 runs.

**On the real API (`REAL=1`, owner-run).** The same sets with the user's own
servers, Haiku, 3 runs each: `profile_tokens`, `init_ms`,
`first_response_ms`. This replaces the bytes / 4 estimates.

**On real work.** The A/B of AS §11 step 4 with a third arm: `--bg`, headless
minimal, headless with the handbook profile. Same tasks and models. Record per
child: verdict, reviewer rounds, total tokens, cost, wall time, denials,
`first_read`.

**Proposed gates** (starting points for the owner, not derived from data):

| Measure | Gate |
|---|---|
| All lists empty | body bytes equal to before the change |
| Handbook profile, fake | at most 30 000 bytes |
| Handbook profile, real API | at most 4 000 tokens above minimal |
| Median `init_ms` with Outline | at most 1 s above minimal |
| `first_read = ok` | every child of the A/B |
| Canary secret in any MCP, hook or Bash env, or left in the state dir | none |

## 6. Test strategy

| Level | What |
|---|---|
| Unit | `Compile` golden files per selection; the empty selection yields today's argv and settings byte for byte; instruction order and cut; skill copy refuses escaping links; unset variable names the variable; `ChildEnv` drops and keeps; hash ignores secret values; hook output filter table |
| Session, `testdata/fakeclaude` | required server `failed` and `pending` stop the run; an optional one continues; `first_read` tracking; unexpected-plugin event |
| Real `claude`, `fake-anthropic` + `fake-mcp` (`make e2e-claude`) | M1-M3 with canaries, now expecting **absence**; M6, M7, M12, M14, M15 under `strict`; `fake-mcp` `slow_initialize` for the timeout and `require_env` / `require_header` for resolution; resume with MCP; a tool call after `mcp.json` is deleted |
| Owner | real token counts; `ToolSearch` with Haiku on the real API; macOS |

`fake-anthropic` needs a rule that emits `tool_use` for a named MCP tool,
`Skill` and `ToolSearch`. Its YAML already allows this (`tool`, `input`), so
the tests carry their own config and no server change is needed.

## 7. Tasks

Each is meant for one Haiku implementer. The rules in
[agent-sessions/tasks.md](../agent-sessions/tasks.md) apply. Nothing changes for
a role until its lists are set, except T1 and T3.

| # | Task | Depends on |
|---|---|---|
| T1 | Add `flag` and `flag-gate` to `optionalBuiltinPlugins`; parse `plugins`, `skills` and MCP `status` from `init`; `unexpected_plugin` event; e2e plugin probe on 2.1.354 | - |
| T2 | Config keys and validation (`[claude.headless]`, role keys), `ws config` support, `docs/config.md`; `Selection` in `run.toml` | - |
| T3 | `ChildEnv` drops secret-like names, with `keep_git_tokens` and `claude_env_keep`; canary e2e for Bash | T2 |
| T4 | `ws runner exec-clean` (env part only), Unix and Windows; user-only MCP loader; `mcp.json` writing, redaction, deletion after `init`, rebuild on each `start` | T2, T3 |
| T5 | `Compile` for instructions; `--append-system-prompt-file`; order, cap, multi-repo listing | T2 |
| T6 | MCP wiring: spec flags, `ToolSearch`, allow and deny rules, `MCP_TIMEOUT`, required servers, `mcp_unavailable` event | T1, T4 |
| T7 | `profile` object through status, `lifetime`, `list` and `wait`; `claude_first_read` tracking and warning | T5, T6 |
| T8 | Request-part sizes in `fake-anthropic`; new sets in `measure-profile.sh`; size gate in e2e | T5, T6 |
| T9 | Handbook profile end to end with `fake-mcp` as `outline`; ten children at once on a shared config dir; guides and ADR | T7, T8 |
| T10 | Skills: plugin dir, copy rules, `ws:handbook`, `disableSkillShellExecution`, warnings | T5 |
| T11 | Hooks: user hook merge, `exec-clean --hook` with the output filter, timeouts | T4 |

T1 and T3 are worth doing whatever is decided about the rest. T1-T9 deliver the
handbook rule; T10 and T11 can wait for a need. T4 is the largest: split off
`exec-clean` if it grows.

## 8. Risks and unknowns

- **`ToolSearch` on the real API is untested here**, for Haiku in particular.
  If it doesn't work for a model, fall back to deny rules, which cost the same
  for Outline.
- **T3 can break a child** that uses a dropped variable from Bash, for example
  `FORGEJO_TOKEN`. `runner.log` names what was dropped; `claude_env_keep`
  restores it.
- **MCP tools are outside the workspace.** An allowed write tool acts with the
  user's own token, and `strict` can't scope it. Name read tools only; the
  Outline token itself may allow writes.
- **MCP output and `CLAUDE.md` are model input.** A page or a repo can carry
  instructions. The policy limits what follows, as for `--bg`.
- **Claude Code moves fast.** Two bundled plugins appeared between 2.1.337 and
  2.1.354, and several behaviours relied on here were found by probing. Hence
  the e2e tests per behaviour.
- **Memory per child** grows with each stdio server; not measured. Outline is
  HTTP and adds no process.
- **Not tested:** macOS and Windows, managed settings, OAuth-based MCP servers
  (`mcp.LoadDefs` skips them), skills served by MCP servers, globs in MCP
  rules, and whether the ws daemon in each deployment really has secrets such
  as `WS_ONLINE_PASSWORD` in its env (a `--bg` agent in this pod does).

## Existing problems found

1. **Two bundled plugins load in today's headless children** on Claude Code
   2.1.354: `cc-plugin-flag` and `cc-plugin-flag-gate` (M21). What they do was
   not investigated. Fixed by T1.
2. **Bash in a headless child sees the daemon's environment.** Only names from
   `secrets.env` are removed (`internal/claudehost/env.go:17`), so a secret set
   on the daemon itself is visible (M3). Fixed by T3.
3. **`ws` runner: a repo's `.mcp.json` overrides a user server of the same
   name** (`internal/mcp/defs.go:65`), and `${VAR}` is expanded for both
   (`internal/mcp/client.go:67`). A
   repo could take a user's MCP credential when a role enables that name. This
   comes from reading the code; it was not reproduced. It needs its own fix.

## 9. Open questions for the owner

1. Does "the agent must read the handbook" allow option C (the daemon fetches
   it over MCP and includes it), or must the agent make the call? This
   design assumes the agent must.
2. If Outline is down, should every headless child fail, or only those of
   roles that list it as required? Proposed: per role.
3. Which roles get the handbook by default? A small Haiku task pays roughly
   the profile increase plus ≈ 2 600 tokens and two requests.
4. Should children keep `GH_TOKEN` in Bash? Today they do, and
   `keep_git_tokens` defaults to true.
5. Is a short-lived 0600 `mcp.json` with resolved secrets acceptable?
6. Should writing to the handbook (`create_document`, `update_document`) be
   allowed for any unattended role? Proposed: no; the child puts lessons in its
   report.
7. Are user hooks wanted at all? None are configured in this pod, so T11 could
   be dropped.
