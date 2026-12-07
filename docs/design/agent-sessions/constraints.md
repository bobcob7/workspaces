# agent-sessions: measured constraints

What the design rests on, measured on 2026-12-06 in the ws-online pod
(Linux 6.18.63-talos, 48 cores, 128 GiB), Claude Code **2.1.337**, `ws`
v0.9.2 installed, main at `0488f50b`. Every task in
[tasks.md](tasks.md) links this page; anything marked **UNVERIFIED** was
not run and must not be relied on without a check.

## Method

- **No real credential was read, printed or used.** Every authenticated
  run used a local fake Anthropic Messages server (about 150 lines of
  Python, kept only in the designer's job directory) on
  `127.0.0.1:18766`, reached through `ANTHROPIC_BASE_URL` with
  `ANTHROPIC_API_KEY=fake` or a fake `CLAUDE_CODE_OAUTH_TOKEN` string.
  The fake is scripted by the last user text: `TOOL:<cmd>` answers with a
  Bash `tool_use` and then `done: <tool result>`; `WRITE:<path>` with a
  Write `tool_use`; `AUTH401`, `LIMIT429`, `OVERLOAD529` with those HTTP
  errors; `SLOW` sleeps 30 s; anything else answers `ok`. It logs each
  request's shape (system length, tools, message count, whether an
  `x-api-key` or `Authorization` header was present, never its value)
  and, when asked, dumps request bodies.
- Every run used a clean environment and a **fresh `CLAUDE_CONFIG_DIR`**
  under the job's tmp dir, through this wrapper (`cl.sh`):

  ```sh
  exec env -i HOME="$HOME" PATH="$PATH" TERM=dumb LANG=C.UTF-8 \
    CLAUDE_CONFIG_DIR="$cfg" \
    ANTHROPIC_BASE_URL=http://127.0.0.1:18766 ANTHROPIC_API_KEY=fake \
    CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 DISABLE_AUTOUPDATER=1 \
    ${PROBE_X:+PROBE_X="$PROBE_X"} claude "$@"
  ```

- Stream-json runs went through a small Python driver standing in for
  ws: it writes `{"type":"user","message":{"role":"user","content":…}}`
  lines to stdin, records every stdout line with a timestamp, answers
  `control_request`s with allow or deny (or not at all), and can close
  stdin early or send SIGTERM/SIGKILL after N seconds.
- The working directory was `p1/` inside a scratch workspace,
  `headless-design-x-probe-1967dad4`, made with
  `ws machine spawn --claude-config-dir shared --name headless-design-x-probe -- "Reply with exactly the word ok, then stop. Do nothing else." --model haiku`
  (its own `--bg` session `fe9beab7` finished `done`/`idle`). It was
  removed afterwards with `ws machine rm`.
- User-scope probes lived in the fresh config dir: `settings.json` with a
  SessionStart hook writing `user-hook-ran`, `CLAUDE.md` holding
  `USER_CLAUDE_MD_MARK`, a skill `skills/markskill/SKILL.md` whose
  description holds `SKILL_MARK_XYZ`, and `.claude.json` `mcpServers`
  `USERMCP_MARK`. Project-scope probes in `p1/`: `CLAUDE.md` with
  `PROJ_CLAUDE_MD_MARK`, `.claude/settings.json` with a SessionStart hook
  writing `project-hook-ran`, and (for one run) `.mcp.json` with
  `PROJMCP_MARK`. The ws-written file `ws-settings.json` (0600) had
  `env.WS_SETTINGS_ENV`, a SessionStart hook writing
  `ws-settings-hook-ran env=$WS_SETTINGS_ENV x=$PROBE_X`, and a
  PreToolUse(Bash) hook.

Shorthand below: **MIN** is
`--setting-sources= --strict-mcp-config --disable-slash-commands --tools=Bash,Read,Edit,Write,Glob,Grep --settings <file>`;
**SJ** is `-p --model haiku --input-format stream-json --output-format stream-json --verbose`.

## (a) Hooks under `--setting-sources ''`

| # | Command (in `p1/`) | Result | Tag |
|---|---|---|---|
| A0 | `PROBE_X=a0 cl.sh cfg1 -p --model haiku --output-format json --settings ws-settings.json "say hi"` | hooks log: `user-hook-ran`, `project-hook-ran`, `ws-settings-hook-ran env=from-ws-settings x=a0`. First user message 1841 chars, holding both CLAUDE.md markers | VERIFIED |
| A1 | same plus `--setting-sources ''` | hooks log: **only** `ws-settings-hook-ran env=from-ws-settings x=a1`. The user and project hooks did **not** run; the `--settings` file's hook and `env` did, and the CLI's own env (`PROBE_X`) reached the hook | VERIFIED |

So ws can supply hooks and env through its own `--settings` file while
the user's and the repo's hooks stay off. The settings file is also
where ws can put permission rules: with MIN plus
`{"permissions":{"allow":["Bash(touch *)"],"deny":["Bash(rm *)"]}}` and
`--permission-prompts none`, `touch q.txt` ran and `rm -f q.txt` was
denied (`permission_denials` 1) (VERIFIED).

`--setting-sources=` (with `=`) and `--setting-sources ''` behave the
same. **Gotcha:** `--tools Bash,Read "say hi"` fails (`"say hi" was read
as a value of --tools, not as a prompt`, exit 1). Use `--tools=<list>`
and put the prompt on stdin or after `--` (VERIFIED).

## (b) What each flag removes from the prompt

Sizes are characters of the first request body the fake received for the
prompt `say hi` (one run each; the same flags gave byte-identical sizes
on repeat). `msgs` is the JSON of the `messages` array, which in 2.1.337
carries a `role: "system"` message with the environment, deferred tools,
agent types and skills list.

| Run | Flags beyond `-p --model haiku --output-format json --no-session-persistence` | system | msgs | tools (count, chars) | **total** |
|---|---|---|---|---|---|
| B0 | none | 9 795 | 11 588 | 12, 31 058 | **53 110** |
| B1 | `--setting-sources ''` | 9 795 | 10 240 | 12, 31 058 | 51 762 |
| C2 | B1 + `--strict-mcp-config` | 9 795 | 10 240 | 12, 31 058 | 51 762 |
| C6 | C2 + `--disable-slash-commands` | 9 630 | 3 856 | 11, 46 323 | 60 475 |
| C5 | C6 + `--tools=Bash,Read,Edit,Write,Glob,Grep` | 9 630 | 1 821 | 7, 11 594 | 23 711 |
| B5 | C5 + `--exclude-dynamic-system-prompt-sections` | 7 314 | 4 161 | 7, 11 594 | 23 711 |
| C3 | C5 + `--settings {"autoMemoryEnabled":false}` | 7 494 | 1 821 | 7, 11 594 | **21 552** |
| C4 | C5 + env `CLAUDE_CODE_DISABLE_AUTO_MEMORY=1` | 7 494 | 1 821 | 7, 11 594 | 21 552 |
| — | C3 + `--append-system-prompt "APPEND_MARK_123 ws instructions"` | 7 559 (marker in system) | | | 21 619 |

Which part each flag removes (VERIFIED by markers and by reading the
dumped bodies):

| Part of the prompt | Present by default | Removed by |
|---|---|---|
| User `CLAUDE.md` (`USER_CLAUDE_MD_MARK`) and project/ancestor `CLAUDE.md` (`PROJ_CLAUDE_MD_MARK`, and `/data/ws/workspaces/CLAUDE.md`) | yes, in the first user message | `--setting-sources ''` (both gone in B1) |
| User and project hooks | yes | `--setting-sources ''` (A1) |
| User MCP servers (`.claude.json` `mcpServers`) | yes (`USERMCP_MARK` in C7, default; and in C8, `--setting-sources user`) | `--setting-sources ''` (C1, with or without `--strict-mcp-config`) |
| Project `.mcp.json` | yes (D1) | `--setting-sources ''` (D2, D3) |
| Servers from `--mcp-config` | only when passed | `--strict-mcp-config` does **not** drop them (B7, C9: `MCP_MARK_SRV` present); it drops every other source |
| User skills (`markskill`) | yes (B0) | `--setting-sources ''` (B1) |
| Built-in skills list (dataviz, code-review, loop, …, about 6.4 K chars) and the `Skill` tool | yes, also under `--setting-sources ''` (B1) | `--disable-slash-commands` (C6) |
| Deferred-tools list, agent-type list, `Agent`/`ToolSearch`/`Workflow`/`ScheduleWakeup`/`ListAgents`/`ReportFindings` tools | yes | `--tools=<list>` (C5: 7 tools including `DeferredToolPlaceholder`) |
| Auto-memory section (`# Memory`, `MEMORY.md`, about 2.2 K chars) | yes, also under every flag above | `autoMemoryEnabled: false` in the `--settings` file, or `CLAUDE_CODE_DISABLE_AUTO_MEMORY=1` (C3, C4) |
| Per-machine sections (cwd, env, memory paths) in the system prompt | yes | `--exclude-dynamic-system-prompt-sections` **moves** them into the first user message; the total doesn't change (B5) |
| Built-in plugins | `cc-plugin-agents-md`, `cc-plugin-privacy`, `cc-plugin-plugin-authoring`, `cc-plugin-verbs` stay in `system/init` under every flag | not removed by any flag tried |

Odd but measured: `--disable-slash-commands` without `--tools` made the
tool definitions longer (31 058 → 46 323 chars, C6). With `--tools` the
total falls to 23 711. Always pass both.

**Token sizes on the real API** (owner-run with a real login,
`measure-minimal.sh`, Haiku, `--permission-mode bypassPermissions`,
prompt "Reply with exactly: ok"; input + cache-creation + cache-read
tokens of the one request):

| Variant | Flags | Tokens |
|---|---|---|
| A-default | none | 30 945 |
| B-minimal | `--setting-sources "" --strict-mcp-config --disable-slash-commands` | 21 539 |
| C-bash-only | B + `--tools Bash --exclude-dynamic-system-prompt-sections` | 5 316 |
| D-own-prompt | C + `--system-prompt "You are a terse assistant."` | 2 395 |

With the "Use the Bash tool to run: pwd" prompt (two requests): A 136 489,
B 43 230, C 10 784, D 4 942 tokens. The design's profile sits between B
and C (six tools, memory off): about 21.6 K chars on the fake, and
**UNVERIFIED** in tokens (expected 6-8 K; to be measured by the owner
with `make measure-profile REAL=1`, see design §10).

`--system-prompt` (variant D) replaces Claude Code's system prompt and is
**not** in the profile: the owner keeps the unmodified agent behaviour,
and ws adds to it only with `--append-system-prompt`.

## (c) Permissions for unattended roles

Prompt `TOOL:touch q.txt` (a file write in the cwd, which needs approval
in default mode). `echo …` needs no approval in default mode and is not a
useful probe. All with SJ + MIN (`--settings` = `{"autoMemoryEnabled":false}`).

| # | Flags | control_request? | Outcome | Tag |
|---|---|---|---|---|
| P2-P4 | (default mode, default `--permission-prompts host`, no prompt tool) | no | Denied at once: a `{"type":"system","subtype":"permission_denied","tool_name":"Bash","tool_use_id":…,"message":"touch in '<cwd>/p2.txt' needs approval. …"}` event, a `tool_result` with that message, then `result` `subtype: success`, `is_error: false`, `permission_denials: [{tool_name, tool_use_id, tool_input}]`. Exit 0 | VERIFIED |
| Q-allow | `--permission-prompt-tool stdio` | **yes** | `{"type":"control_request","request_id":"<uuid>","request":{"subtype":"can_use_tool","tool_name":"Bash","display_name":"Bash","input":{…},"description":"probe","permission_suggestions":[{"type":"addRules",…},{"type":"addDirectories",…},{"type":"setMode","mode":"acceptEdits",…}],"blocked_path":"<cwd>/q.txt","tool_use_id":"toolu_…"}}`. Answer `{"type":"control_response","response":{"subtype":"success","request_id":"<same>","response":{"behavior":"allow","updatedInput":{…}}}}` → the tool ran, the file exists, `permission_denials: []` | VERIFIED |
| Q-deny | same, answer `{"behavior":"deny","message":"denied by ws policy"}` | yes | `tool_result` `is_error: true` with ws's message; `permission_denials` 1 | VERIFIED |
| Q-none | same, no answer | yes | **Blocks indefinitely** (killed by `timeout 20`): an unanswered request is the "needs approval" state | VERIFIED |
| R1, R2 | `--permission-prompts none` (with or without `--permission-prompt-tool stdio`) | no | Denied: "Permission for this tool use was denied. It requires approval, and this session has no approval surface — nobody can answer a permission prompt here — so it was denied automatically." | VERIFIED |
| R3 | `--permission-mode acceptEdits --permission-prompts none` | no | `touch` in the cwd ran | VERIFIED |
| R10, R11 | acceptEdits + none, Write | no | Write inside the cwd ran; Write to `/tmp/…` (outside) denied | VERIFIED |
| R4, R5 | `--permission-mode dontAsk` (± stdio) | no | Denied: "Permission to use Bash has been denied because Claude Code is running in don't ask mode" | VERIFIED |
| R6 | `--allowedTools 'Bash(touch *)' --permission-prompts none` | no | ran | VERIFIED |
| R7 | `--permission-mode bypassPermissions` | no | ran | VERIFIED |
| R8, R9 | `--permission-mode auto` (± none, ± stdio), `touch` in cwd | no | ran, with no classifier request to the fake | VERIFIED |
| S1-S3 | `--permission-mode auto`, `rm -rf /tmp/<x>` and `curl … \| sh` | no | Denied: "Auto mode is unavailable: its safety check does not run for this session, so Bash was not run. Other actions that need the check will be denied too, and retrying won't help." | VERIFIED against the fake; **with a real token UNVERIFIED** (the check presumably needs Anthropic's API) |

Added 2026-12-07 (F1a/F1b, Claude Code 2.1.337, fake API; the full table is
[permissions-research.md](permissions-research.md)): `manual` is the name
of the old `default` mode in `--help` (`default` is still accepted).
`dontAsk` with `--permission-prompts none` denies everything an allow rule
does not name, every part of a chained or nested command must match one,
and reads outside the cwd need an allow rule. A `--settings` file that
fails validation (bad JSON, a wrong type, an unknown key such as
`permisions`, an empty file) is **silently ignored**, allow and deny
together; one invalid rule among valid ones is skipped; a missing file
makes claude exit before the turn. A deny rule works only as
`Tool(//<abs>/**)` (`/<abs>` and relative forms silently match nothing).
`auto` ignores allow rules for `Read`, `Glob` and `Grep`.

Conclusions: an unattended child never hangs on a prompt as long as ws
passes `--permission-prompts none` (or answers every `control_request`).
`--permission-prompt-tool stdio` is the only way ws sees and answers a
request; it is **undocumented** (the help names it only inside
`--permission-prompts`). Auto mode headless with a real login is
**UNVERIFIED**.

## (d) Stream-json event shapes

Recorded in full in the designer's run; the fields ws needs:

- **`system/init`** (one per turn, first line of each turn): `session_id`
  (equals `--session-id` when given), `cwd`, `tools`, `mcp_servers`,
  `model`, `permissionMode`, `slash_commands`, `apiKeySource`
  (`"ANTHROPIC_API_KEY"` with a key, **`"none"` with
  `CLAUDE_CODE_OAUTH_TOKEN` too**, so it can't tell signed-in from
  signed-out), `claude_code_version`, `agents`, `skills`, `plugins`,
  `capabilities`, `messaging_socket_path` (`/tmp/cc-socks/<pid>.sock`).
- **`assistant`**, **`user`** (tool results): `message.content` blocks,
  `parent_tool_use_id`. **One line per content block**: a request with a
  text block and a `tool_use` is two lines with the same `message.id` and
  `message.usage` (`input_tokens`, `cache_creation_input_tokens`,
  `cache_read_input_tokens`, `output_tokens`), measured on 2.1.337 against
  fake-anthropic with `CHAIN:3` (design §6.3). A subagent's lines carry a
  non-null `parent_tool_use_id`.
- **`result`** success: `{"type":"result","subtype":"success","is_error":false,"num_turns":2,"result":"done: hello-e1","stop_reason":"end_turn","terminal_reason":"completed","session_id":…,"duration_ms":134,"usage":{"input_tokens":20,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":10,…},"modelUsage":{"claude-haiku-5-5":{…,"costUSD":…}},"total_cost_usd":…,"permission_denials":[],"api_error_status":null,"subagent_stats":{…}}`. Its `usage` is summed over every request of the turn (three requests of 13 201, 13 289 and 13 378 tokens give 39 868).
- **`system/permission_denied`**: see (c).
- **`system/api_retry`**: `{"subtype":"api_retry","attempt":1,"max_retries":10,"retry_delay_ms":604,"error_status":401,"error":"authentication_failed"}`; 529 gives `"error":"overloaded"`.
- **401** (`authentication_error`): ten `api_retry` events with backoff
  (0.6 s, 1.2 s, 2.4 s, … about 35 s), then at **181.6 s** an `assistant`
  event (`error: "authentication_failed"`, text `Invalid API key · Fix
  external API key`) and `result` `{"subtype":"success","is_error":true,"api_error_status":401,"api_error_type":"authentication_error","terminal_reason":"api_error"}`;
  exit 1 after stdin closed. ws should treat the first `api_retry` with
  `error_status` 401 as **signed_out** rather than wait three minutes.
- **429 with `anthropic-ratelimit-unified-status: rejected`**: no retry.
  An `assistant` message with `model: "<synthetic>"`, `error:
  "rate_limit"` and text `API Error: Request rejected (429) · …`, then
  `result` `{"subtype":"success","is_error":true,"api_error_status":429,"api_error_type":"rate_limit_error","terminal_reason":"api_error","result":"API Error: Request rejected (429) · …"}`;
  exit **1** after stdin closed. The subscription "usage limit reached"
  shape (ADR 0047's `usage_limit_reached` with `rate_limit_info.resetsAt`)
  needs a real subscription response and is **UNVERIFIED**; ws classifies
  both as `limited`.
- **529**: retried ten times like 401 (`api_retry` events).
- **Not signed in** (no key, no token, fresh config):
  `system/init` `apiKeySource: "none"`, an `assistant` event with
  `error: "authentication_failed"` and text `Not logged in · Please run
  /login`, `result` `is_error: true`, `result: "Not logged in · Please
  run /login"`, exit 1.

## Token source

| # | Env given to claude | Header the fake saw | `apiKeySource` | Tag |
|---|---|---|---|---|
| K1 | `CLAUDE_CODE_OAUTH_TOKEN=<fake string>` | `Authorization` | `"none"` | VERIFIED |
| K2 | `CLAUDE_CODE_OAUTH_TOKEN` and `ANTHROPIC_API_KEY` | `x-api-key` (the key wins in `-p`) | `ANTHROPIC_API_KEY` | VERIFIED |
| K3 | `CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR=3`, token on fd 3 (a pipe) | `Authorization` | — | VERIFIED; **undocumented** (name found in the binary) |
| K4 | K1, the Bash tool runs `env \| grep -c "OAUTH_TOKEN="` | the count is **0**: Claude Code scrubs the token from the Bash tool's env | | VERIFIED |
| K5 | K1, a SessionStart hook in the `--settings` file runs the same grep | **0**: hooks don't see it either | | VERIFIED |

A real `claude setup-token` token with `-p` outside the daemon is
**UNVERIFIED** (owner-run check, design §10).

## (e) `--resume` after the process exits

| # | Command | Result | Tag |
|---|---|---|---|
| R1 | SJ + MIN `--session-id 22222222-…-666666666666 --allowedTools Bash --append-system-prompt APPEND_V1`, in `cfgA`, prompt `TOOL:echo first-run-$PROBE_X`, `PROBE_X=one` | `system/init.session_id` is the given uuid; `done: first-run-one`; transcript `cfgA/projects/-data-ws-workspaces-headless-design-x-probe-1967dad4-p1/<uuid>.jsonl` (28 lines) | VERIFIED |
| R2 | same cfg, `--resume <uuid>`, `PROBE_X=two`, `--append-system-prompt APPEND_V2` | same session id; `done: second-run-two` (new env reaches the tool); requests carried the old turns (8, then 11 messages). The system prompt still held **APPEND_V1, not V2**: the system-prompt snapshot (`--system-prompt-snapshot on`, the default) keeps the first start's appended text | VERIFIED |
| R3 | `cfgB` (another config dir), `--resume <uuid>` | `result` `subtype: error_during_execution`, `is_error: true`; stderr `No conversation found with session ID: <uuid>`; exit 1 | VERIFIED |
| R4 | `cfgA`, `--session-id <uuid>` again (not `--resume`) | stderr `Error: Session ID <uuid> is already in use.`; exit 1 | VERIFIED |
| R5 | `cfgA`, `--resume <uuid>` from a different cwd (`p2/`) | worked; `system/init.cwd` is the new cwd | VERIFIED |
| R6 | A **`--bg` session's** transcript (`fe9beab7-…`, 44 lines) **copied** into a fresh `cfgC/projects/<slug>/`, then SJ + MIN `--resume fe9beab7-…` from the same cwd | worked: same session id, the request carried the `--bg` turns | VERIFIED on a copy; resuming in place while the Claude daemon still owns it was **not** tried (design: drain, don't migrate) |

So ws must record **the uuid, the config dir and the cwd**; it may choose
the uuid itself (`--session-id` on the first start, `--resume` after),
and the first start fixes `--append-system-prompt` for the conversation.

## (f) stdin closing and kills mid-turn

| # | What | Result | Tag |
|---|---|---|---|
| F1 | Prompt `SLOW` (fake answers after 30 s), stdin closed right after writing it | The turn finished (`slow ok`, `result` success at 30.3 s), then exit 0. **Closing stdin is a graceful drain** | VERIFIED |
| F2 | `SLOW`, SIGTERM at 3 s | exit **143** at 3.03 s, no `result`. The user turn is in the transcript; `--resume` then answered normally | VERIFIED |
| F5 | Bash tool running `./hold.sh 41` (`exec sleep 41`), SIGKILL to claude at 4 s | claude died (-9); **the tool's `sleep 41` and its shell survived as orphans**. `--resume` worked afterwards | VERIFIED |
| F6 | same, SIGTERM at 4 s | exit 143 at 4.15 s; no orphan left | VERIFIED |
| F7 | `sleep 41; echo late` as a Bash command | refused by Claude Code itself ("Blocked: sleep 41 followed by …") | VERIFIED (only matters for probes) |
| F8 | idle stream-json process after one turn, stdin open | RSS **206 MiB** (211 396 KiB) at 6 s; exits on stdin EOF | VERIFIED |

So whoever holds claude's pipes (the `ws` daemon itself since the
2026-12-06 revision; a per-session host process in the first design)
must start claude in its own process group, stop it with "close stdin,
then SIGTERM to the group after a grace, then SIGKILL", and never
SIGKILL claude alone. F2 and F6 are also what a `ws` daemon shutdown
relies on: SIGTERM ends the turn at once, leaves no orphans, keeps the
user turn in the conversation, and `--resume` continues it. Whether a
turn's tools had already run when the SIGTERM came is not visible from
outside, which is why `ws` records such a turn as `interrupted` and
never resends it (design §8).

## (g) The Claude daemon already running on this host

| Check | Result | Tag |
|---|---|---|
| `jobs/` in every probe config dir (`cfg1`, `cfgA`, `cfgB`, `cfgC`) | none created; the dirs hold `.claude.json`, `backups`, `plugins`, `projects`, `session-env`, `sessions` (a `<pid>.json` with keys `peerToken`, `pidDomain`, `procStart`, plus a `.key`), `shell-snapshots` | VERIFIED |
| `env -i HOME=… PATH=… CLAUDE_CONFIG_DIR=cfgA claude daemon status` | `not running`, `control.sock: unreachable` | VERIFIED |
| `claude agents --json --all` (shared) | 4 entries before and after; **0** with any probe session id | VERIFIED |
| Claude daemon processes (`ps`) | one, `claude daemon run --origin transient`, started about 23 min before the probes (etime 1377 s at the end), unchanged | VERIFIED |
| Same probe in the **shared** config dir (no `CLAUDE_CONFIG_DIR`, `HOME` as usual): `env -i HOME=$HOME PATH=$PATH TERM=dumb ANTHROPIC_BASE_URL=… ANTHROPIC_API_KEY=fake CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 claude -p --model haiku --output-format json --no-session-persistence --setting-sources= --strict-mcp-config --disable-slash-commands --tools=Bash -- "say hi"` | `ok`. `claude agents --json --all` 4 → 4; `~/.claude/jobs` entries 5 → 5; the Claude daemon pid that had been running (95507) unchanged (a second, short-lived daemon pid seen before the run belonged to someone else and was gone after) | VERIFIED |
| Interaction | none seen: `-p` neither talks to nor starts the daemon. Each `-p` process opens its own messaging socket `/tmp/cc-socks/<pid>.sock` | VERIFIED |

## Not run (UNVERIFIED)

1. `-p` with a **real** `setup-token` token, and the subscription
   usage-limit event shape (owner-run, design §10).
2. `--permission-mode auto` with a real login (the classifier).
3. Resuming a `--bg` session in place (not a copy) while the Claude
   daemon still has it, and running a `-p` session and its `--bg` twin at
   once.
4. Interactive `claude --resume` of a `-p` session (the hand-off; out of
   scope).
5. Whether background shells (`run_in_background`) outlive a `-p`
   process's exit.
5a. What `claude -p` does when the process holding its pipes dies
   without signalling it (the `ws` daemon killed with SIGKILL): stdin
   EOF lets the turn finish (F1), but whether it then exits on the
   closed stdout, or keeps running, was not measured. The daemon's boot
   step stops a still-running `claude` by `child_pid` and start time
   either way.
6. macOS and Windows.

## Environment limits for implementers

- The pod has Go 1.27.3, `claude` 2.1.337 at `~/.local/bin/claude`,
  Python 3, jq, 128 GiB RAM, 48 cores. Run heavy checks one at a time:
  `go test -p 2 ./...`, never two Go suites at once.
- Children can't publish ports and can't reach containers; loopback
  servers inside the pod work (the fake ran on `127.0.0.1`).
- **Never** run a real `claude` against Anthropic in a test; only against
  the Go fake with `ANTHROPIC_API_KEY=fake`. Real-claude tests are behind
  the `e2e` build tag and skip unless `WS_E2E_CLAUDE=1` and `claude` is on
  `PATH`.
- Never stop, restart or `kill` the Claude daemon, and never run
  `ws restart`. Never `pgrep -f`/`pkill -f` loops.
- `make lint` enforces: `exec.Command(… "claude")` only in
  `internal/claude`; fakes imported only by themselves, `cmd/fake-*` and
  `e2e/`; `"runner", "run"` only in `internal/daemon` and `internal/cli`;
  no blank lines inside function bodies.

## Not changed: the `--bg` runner stays `auto`

The built-in roles `implementer`, `reviewer` and `verifier` (and the guides
`ws-machine-roles.md` and `ws-machine-roles-show.md`) carry `claude_args =
["--permission-mode", "auto"]`. That is the `--bg` runner (`--runner
claude`), which the strict default of ADR 0093 D6 does not touch. Only
`--runner claude-headless` defaults to `strict`.
