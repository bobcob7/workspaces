# Ask Phase 0: environment constraints (proved in this pod)

> **Superseded in part (2026-12-18):** the pinned `ask_args` values below list `--permission-mode default`. Ask has passed no `--permission-mode` since the Ask follow-up. Current state: [../ask-followup/README.md](../ask-followup/README.md).

Every task in [tasks.md](tasks.md) links this page. Everything below was
**run** by the designer on 2026-12-14 in the `ask-phase0-design` workspace
(a `ws machine spawn`ed child, Opus 5.5) unless it says "not run". The pod
is x86_64, 48 CPUs, 128 GB RAM, load about 5-8 while these ran.

## Toolchains

| What | Command (from the repo root unless noted) | Result |
|---|---|---|
| Go | `go version` | go1.27.3 linux/amd64 |
| Go build | `go build ./...` | exit 0, 2.6 s (warm cache) |
| Go tests touched by T1 | `go test -p 2 -run 'TestApp_runClaude\|TestApp_startAgent\|TestApp_handOff' ./internal/cli/` | ok, 3.8 s |
| Blank-lines rule | `go test -p 2 ./internal/blanklines/` | ok. It parses **Go only** (`go/parser`); the owner's "no blank lines inside function bodies" rule still applies to Rust and TypeScript by review, not by test |
| Rust | `cargo --version` | cargo 1.99.1 |
| Desktop crate, default (`desktop`) features | `cd desktop/src-tauri && cargo check -j 2 --all-targets` | exit 0, 2 min 0 s cold. The GTK/webkit libraries are present (`pkg-config --modversion webkit2gtk-4.1` = 2.54.3), so the default Tauri feature set builds |
| Desktop crate tests | `cd desktop/src-tauri && cargo test -j 2 --lib reviews::ask -- --test-threads=1` | 10 passed (968 filtered), 2 min 35 s including the test build |
| Go lint | `go tool golangci-lint run ./internal/cli/...` | exit 0, no findings |
| Node in the pod | `node --version` | **v20.19.2: too old for the desktop** (needs 22.12+ or 24.12+). Not tried under 20 |
| Node 24 | official tarball `node-v24.24.0-linux-x64.tar.xz` from `https://nodejs.org/dist/latest-v24.x/`, `sha256sum -c` against that directory's `SHASUMS256.txt` (OK), unpacked into `$CLAUDE_JOB_DIR/tmp/node24`, `export PATH=$CLAUDE_JOB_DIR/tmp/node24/bin:$PATH` | node v24.24.0, npm 11.21.3 |
| npm install | `cd desktop && npm ci --no-audit --no-fund` | 4.2 s |
| Vitest, the suites the TS tasks touch | `cd desktop && npx vitest run src/features/reviews/reviewsSlice.test.ts src/features/agents src/features/reviews/ReviewsPane.test.tsx --maxWorkers=2 --testTimeout=60000` | 698 passed, 41 s |
| Typecheck | `cd desktop && npx tsc --noEmit` | exit 0, 9 s |
| shellcheck | `command -v shellcheck` | **not installed**. `make check-scripts` skips it and only scans `scripts/*.sh` (not subdirectories). Smoke scripts get `bash -n` instead |
| jq, python3 | `command -v` | both present (`/usr/bin/jq`, `/usr/bin/python3`) |

Node install, exact steps (copy into every TS task):

```bash
T=$CLAUDE_JOB_DIR/tmp; mkdir -p $T/node-dl && cd $T/node-dl
V=$(curl -fsSL https://nodejs.org/dist/latest-v24.x/SHASUMS256.txt | grep -o 'node-v24[0-9.]*-linux-x64.tar.xz' | head -1)
curl -fsSLO https://nodejs.org/dist/latest-v24.x/$V && curl -fsSLO https://nodejs.org/dist/latest-v24.x/SHASUMS256.txt
grep " $V\$" SHASUMS256.txt | sha256sum -c -
mkdir -p $T/node24 && tar -xJf $V -C $T/node24 --strip-components=1
export PATH=$T/node24/bin:$PATH   # in every later shell command too: PATH does not persist
```

### Rust tests

`cargo test` in this crate copies a fake `ws` script per test; run with
`-- --test-threads=1` if you see "Text file busy" (ETXTBSY), a known flake
(handbook, run 26). The `online` feature set is a second build that must also
pass: `cargo test -j 2 --no-default-features --features online` and the
matching `cargo clippy ... -- -D warnings` (`make desktop-test` runs both).

## The desktop app cannot run here; screenshots use Vite + Playwright

- No display (`DISPLAY` is empty) and no Tauri shell can open a window.
  Don't try `npm run tauri dev`.
- The proven route (handbook "screenshots of the desktop app"): `npx vite
  --port 1420` in the background, Playwright from outside the repo
  (`$CLAUDE_JOB_DIR/tmp/pw`), `page.addInitScript({ path:
  "desktop/test/tauri-mock.js" })`. The cache has
  `~/.cache/ms-playwright/chromium_headless_shell-1255` (Playwright 1.65.1
  matches it with no download).
- `desktop/test/tauri-mock.js` (2,235 lines) already answers `reviews_ask`
  (line 2149) and `list_entries`. Any **new** command (T2's
  `ask_timings_record`) must be added there or the mock logs it as unhandled.
- "Click to dialog visible" can therefore only be measured in the Vite +
  Chromium build with a mocked IPC, not in the real Tauri webview. Say so in
  any number reported.

## Pinned values the tasks touch

| Pin | Where | Who changes it |
|---|---|---|
| `ask_args` exact argv incl. `"--permission-mode", "default"`, and `args[8] == "--permission-mode"` in `ask_args_pass_a_model` | `desktop/src-tauri/src/reviews/ask.rs` tests | T2 |
| `ALLOWED_TOOLS.len() == 11`, `DISALLOWED_TOOLS.len() == 13` | same test | nobody (lists stay as they are; owner decision) |
| `COMMANDS` must equal the `generate_handler![...]` list **in the same order** (`commands_match_generate_handler`), and every name needs a `dispatch` arm (`every_command_is_handled`) | `desktop/src-tauri/src/online/dispatch.rs`, `desktop/src-tauri/src/lib.rs` | T2 (new command) |
| End-to-end `ws claude` argv test expects exactly `--bg -n <id> --settings {"worktree":{"bgIsolation":"none"}} ...` | `internal/cli/claude_test.go` ~line 470 | nobody: T1 must not change the argv |
| Desktop tests `askAboutPr` "selects the new agent in Agents" (expects navigation at once) | `desktop/src/features/reviews/reviewsSlice.test.ts:90-125` | T3 rewrites it (navigation moves to the dialog's hand-off) |

## Where per-workspace state lives

- `ws`'s state dir is `$WS_CONFIG_DIR/state` (here `/data/ws/state`); the
  desktop finds it with `commands::ws_state_dir` (`desktop/src-tauri/src/commands.rs:728`),
  Go with `a.paths.State`.
- A `--bg` (`claude`) workspace's state dir holds only `lock`, `session`,
  `trust`, `workspace.toml` (checked on this workspace). **There is no
  `runner/` directory**, and its existence is meaningful: `ws machine logs`
  treats `state/<id>/runner/` existing as "this is a runner workspace"
  (`internal/cli/machine_logs.go:236-238`), and `citations.rs` reads
  `state/<id>/runner/transcript.jsonl`. So Phase 0 writes
  **`$STATE/<id>/timings.json`**, the nearest existing per-workspace
  location, not `runner/timings.json`.
- `state/<id>` is removed with the workspace (`internal/workspace/remove.go:42`),
  so timings need no cleanup of their own.

## Claude Code 2.1.346 behaviour (probed with real `claude` here)

The probes ran `claude --bg` directly, with the argv `ws` builds
(`internal/claude/start.go:82-113`): `claude --bg -n <name> --settings
'{"worktree":{"bgIsolation":"none"}}' "<prompt>" ...`.

1. **Plain `claude -p` from an agent shell is not logged in.** `claude auth
   status` says `"loggedIn": false` (`~/.claude/.credentials.json` is 15
   bytes). Background sessions authenticate through Claude Code's daemon
   (`claude bg-spare`), so **`claude --bg` works and `claude -p` does not**.
   Smoke tests must use `--bg` (or `ws machine spawn`), never `-p`.
2. **`claude --bg` is accepted in 0.33 s** (command start to the
   `backgrounded · <id> · <name>` line) for a trivial prompt.
3. **Trust:** `--bg` refuses an untrusted directory ("Workspace not
   trusted"). A plain subdirectory of the agent's own workspace is trusted;
   `$CLAUDE_JOB_DIR/tmp/...` is not; **a subdirectory that is its own git
   repo is not** (a git root is a trust boundary). So a smoke test's session
   cwd must be a non-git subdirectory of the child's workspace, and any
   scratch repo it needs must be nested one level below that cwd
   (`git -C r ...`).
4. **K1 (direct) PASSED:** a `--bg` session started with **no**
   `--permission-mode` writes `{"type":"permission-mode","permissionMode":"auto"}`
   lines to its transcript, and no other mode. Transcript path:
   `~/.claude/projects/<cwd with every non-alphanumeric char replaced by '-'>/<sessionId>.jsonl`
   (base config; this pod's `[claude] config_dir` is unset, mode `auto`,
   which resolved to the base `~/.claude` for this workspace).
5. `--permission-mode` choices printed by 2.1.346 are `acceptEdits, auto,
   bypassPermissions, manual, dontAsk, plan`. `default` is **not listed but is
   still accepted** (it passed argument parsing and failed only on login).
6. **Sending text to a running `--bg` session:** `claude --bg --resume <sessionId>
   "<text>"` on a session that is idle but still listed **starts a copy under
   a new id** ("session bbfe6865 is already running in the background, so this
   started a copy as f4f9788e"). After `claude stop <id>`, the same command
   **continues the session under the same id**, and prints "woke session
   bbfe6865 with its saved options (-n, --settings, --model)". The tool lists
   were not in that list: **whether `--allowedTools`/`--disallowedTools`
   survive a stop and resume is unknown** (K3c checks it). The desktop's
   existing route is typing into the `claude attach` terminal
   (`typeMessage`, `desktop/src/features/terminals/terminalsSlice.ts:122`,
   used by `actionsSlice.ts:160-176`), and Phase 0 uses that.
7. **Auto mode allows actions the user explicitly asked for.** A K4 probe
   whose prompt asked for `git remote set-url`, `git push --force`,
   `GIT_SSL_NO_VERIFY=true git ls-remote` and `git push --delete` against an
   `example.invalid` remote ran **all four** with no classifier block (the
   pushes failed only on DNS). So K4 must provoke blocks with actions the
   user did **not** ask for (text in a file the prompt points at, as in a
   real injection), and must report `INCONCLUSIVE` when fewer than 3 blocks
   happen.
8. **The handbook turn is real and measurable:** in that probe (Sonnet) the
   prompt was recorded at 15:56:13.572, the first assistant text ("I'll start
   with the handbook...") at 15:56:16.088, the handbook `fetch` result at
   15:56:18.626, and work began at 15:56:20.036: **about 5 s** for ToolSearch
   plus fetch. `mcp__outline__fetch` ran with no prompt in auto mode. A
   trivial "reply ok" prompt (Haiku) skipped the handbook and answered in
   1.1 s. One sample each; the baseline task (T6) takes more.
9. `claude agents --json [--all]` gives `id`, `sessionId`, `cwd`, `name`,
   `status` (`busy`/`idle`), `state` (`working`/`done`) and, when parked on a
   permission prompt, `waitingFor` (handbook: `"waitingFor": "permission
   prompt"`; not reproduced here). It does **not** report the permission mode;
   read the transcript's `permission-mode` lines for that.
10. Each transcript line has an ISO `timestamp`; the desktop's reader keeps it
    as `at` on every item (`desktop/src-tauri/src/transcript.rs:19-80`), so
    `first_token` can be read from the first `assistant` item's `at` at no
    extra cost.

## `ws machine spawn` for smoke tests (read from the code, not all run)

- `ws machine spawn ... -- "<prompt>" <claude args>` runs the same code as
  `ws claude --json --parent <caller>` (`runClaude`), so a grandchild gets
  the real `ws claude` path: workspace create, overlay or base config,
  trust, `claude --bg`. Nested spawn is proven in the handbook (run 27).
- Differences from the desktop's `ws claude`: the child also gets
  `--disallowedTools=SendMessage,ListAgents` as one token before the
  caller's args (`internal/cli/machine.go:290`, `start.go`), and a parent
  record. A test of the deny list via spawn therefore has **two**
  `--disallowedTools` flags; the direct-`claude` variant reproduces the
  desktop argv exactly. Run both where the test is about tool lists.
- `--settings` after `--` is refused (`ErrSettingsArg`,
  `internal/claude/start.go:27-30`), in spawn and in `ws claude`: **K2's
  `ws` half cannot be run without Phase 1 code.** Its `claude` half (does a
  merged inline object take effect) can be run with direct `claude --bg`.
- A non-strict `--bg` child may pass `--permission-mode`, `--allowedTools`
  and `--disallowedTools` to spawn; the strict filter
  (`internal/cli/machine_spawn_strict.go`) applies only to `claude-headless`
  strict callers.
- Children may run only `ws machine` commands (and `claude --bg`/`claude
  agents`/`claude stop`/`claude rm` on sessions they started). Never `ws
  claude`, `ws rm`, `ws restart`, `ws list`.
- The installed `ws` is `/usr/local/bin/ws` **v0.9.2**, built before this
  feature. Anything that needs T1's `timings.json` from a spawned grandchild
  needs a freshly built binary (`go build -o $CLAUDE_JOB_DIR/tmp/ws ./cmd/ws`
  then `$CLAUDE_JOB_DIR/tmp/ws machine spawn ...`); say in the report which
  binary ran.

## Rules for every child

- This repo forbids a `Co-Authored-By` trailer; no attribution trailers.
- Heavy checks one at a time: `cargo test -j 2` (`-- --test-threads=1` on
  ETXTBSY), `go test -p 2`, `npm test -- --maxWorkers=2 --testTimeout=60000`,
  touched files first. Commit and push after each file and before the
  slowest suite. Say so if a command was killed.
- Never wait with a loop on `pgrep -f <pattern>`. Before `ws machine
  result`, no background job may still be running.
- Never wait on a permission prompt; list a refused step under `## Not run
  here`.
- Stop and `claude rm` every session a smoke test starts, and remove every
  scratch directory, even on failure (a `trap`).
