# Notifications, phase 1: constraints

What a task may rely on. Everything in sections 1 and 2 was **run** on
2026-12-24 at `e90fa37b`, in the Linux pod where the tasks will run (x86_64,
125 GB RAM, load 10 to 13), unless it says "not run".

## 1. Verify commands

Run from the repo root. Start Node commands with the `PATH` line of section 2:
each shell command starts without it.

| Name | Command | Result at `e90fa37b` |
|---|---|---|
| V-claude | `go test ./internal/claude/` | ok, 2.4 s |
| V-workspace | `go test ./internal/workspace/` | ok, 0.8 s |
| V-lifetime | `go test ./internal/lifetime/` | ok |
| V-mail | `go test ./internal/mail/ ./internal/mailsvc/ ./internal/mailapi/` | ok; `mail` takes 40 s |
| V-daemon | `go test ./internal/daemon/` | ok, 11 s |
| V-cli | `go test ./internal/cli/` | ok, 85 s |
| V-lint | `make lint` | exit 0, 6 s with a warm cache |
| V-all-go | `go build ./... && go test -p 4 ./... && make lint` | exit 0; the tests take 46 s with a warm cache |
| V-ts | `cd desktop && npx tsc --noEmit && npx vitest run <the task's folders> --maxWorkers=2 --testTimeout=60000` | `tsc` exit 0, 12 s; `mail agents web transport`: 755 tests passed, 55 s |
| V-all-ui | `cd desktop && npm ci && npm run typecheck && npx vitest run --maxWorkers=2 --testTimeout=60000`, then V-mockups | Whole Vitest suite: not run. CI runs it |
| V-rust | `cd desktop/src-tauri && cargo test -j 4 --lib -- feed mail tray --test-threads=2` | `mail tray`: 115 passed |
| V-rust-online | `cd desktop/src-tauri && cargo test -j 4 --no-default-features --features online --lib -- feed mail tray online --test-threads=2` | `mail tray online`: 277 passed, 47 s |
| V-clippy | In `desktop/src-tauri`: `cargo fmt --check`, `cargo clippy -j 4 --all-targets -- -D warnings`, and the same with `--no-default-features --features online` | all exit 0; about 11 s each after a build |
| V-all-rust | V-clippy, and `cargo test -j 4` for both feature sets | Whole Rust suite: not run |
| V-mockups | `node docs/ui/mockups/shoot.mjs --check && node docs/ui/contrast.mjs --check` | ok: 160 screens in 15 pages, 74 screenshots; 576 pairs |
| V-shoot | `PW_DIR=$T/pw node docs/ui/mockups/shoot.mjs <page>.html` | exit 0 for `agents.html`, in a copy |
| V-app-shots | `PW_DIR=$T/pw node docs/ui/screenshots/shoot-app.mjs --only inbox` | Not run |

CI doesn't run the Rust tests or clippy, so a Rust task that skips V-clippy and
its tests leaves nobody to notice.

Also run, and ok: `go test -race ./internal/mailsvc/ ./internal/claude/`;
`GOOS=windows go vet ./internal/claude/`; `go test ./cmd/ws/`; and the `runner`,
`agent`, `mcp`, `review` and `machine` packages.

## 2. Tools

| Tool | Version |
|---|---|
| Go | 1.27.3 |
| Rust | cargo 1.99.1 |
| Node in the pod | v20.19.2: **too old for `desktop/`**, and not what CI uses. Install 22 |
| Claude Code | 2.1.358 |
| Docker | `docker version` reaches a server. Building the image and `deploy/docker/smoke-test.sh`: not run. Remove only containers and images you made |

**Node 22.** From nodejs.org, checked against its SHA256 list. Run once per
workspace; it gave `node-v22.24.0-linux-x64.tar.xz: OK`, node v22.24.0 and npm
10.9.9.

```bash
T=$CLAUDE_JOB_DIR/tmp
mkdir -p $T/node-dl $T/node22 && cd $T/node-dl
curl -fsSLO https://nodejs.org/dist/latest-v22.x/SHASUMS256.txt
V=$(grep -o 'node-v22[0-9.]*-linux-x64.tar.xz' SHASUMS256.txt | head -1)
curl -fsSLO https://nodejs.org/dist/latest-v22.x/$V
grep " $V\$" SHASUMS256.txt | sha256sum -c - || exit 1
tar -xJf $V -C $T/node22 --strip-components=1
```

Then in every command: `export PATH=$CLAUDE_JOB_DIR/tmp/node22/bin:$PATH`, and
once `cd desktop && npm ci --no-audit --no-fund` (4 s).

**Playwright**, only for V-shoot and V-app-shots:

```bash
mkdir -p $T/pw && cd $T/pw && npm init -y && npm i --no-audit --no-fund playwright
PLAYWRIGHT_BROWSERS_PATH=$T/pwb npx playwright install chromium-headless-shell
# then: PLAYWRIGHT_BROWSERS_PATH=$T/pwb PW_DIR=$T/pw node …/shoot.mjs
```

**The terminal emulator.** `github.com/charmbracelet/x/vt` v0.1.2 was tried in a
module of its own: `NewEmulator(cols, rows)`, `Write`, `String()` and
`CursorPosition()` render a cleared and redrawn screen correctly. It answers
queries through `Read`, so something must read it. It isn't in `go.mod` yet;
`charmbracelet/x/ansi` already is.

## 3. Claude Code

**Known**, from the evidence for the spec (2.1.358, few trials, one model):

| Fact | Runs |
|---|---|
| An untrusted folder: `claude --bg` and `respawn` without a terminal exit 1, "Workspace not trusted" | – |
| Text and Enter typed into the trust dialog decline it, and Claude exits | 6 of 6 |
| While that dialog is open, `claude agents --json --all` says `stopped`, with no `waitingFor` | – |
| `claude attach` from a folder other than the session's shows no trust dialog and exits 1 | – |
| At a permission prompt `waitingFor` is `permission prompt`; text and Enter left it open | 1 of 1 |
| A single blocked action has no `waitingFor` | – |
| The PermissionDenied hook runs from `--settings`, and gets the command and the reason | – |
| The approval text cleared a block | 3 of 3 |

Also seen today: a session's `state.json` keeps `--settings`,
`--disallowedTools`, `--permission-mode` and `--model` in `respawnFlags`. The
PermissionDenied input is documented with `tool_name`, `tool_input`,
`tool_use_id` and `reason`
([hooks](https://code.claude.com/docs/en/hooks)).

**Open.** T1 answers these and writes the results here:

| # | Question | Who needs it |
|---|---|---|
| a | Is the workspace's own trust entry enough while the folder above is untrusted? | T4 |
| b | Does attaching from the config folder avoid the trust dialog? | T2 |
| c | Do `--add-dir=` and `--append-system-prompt=` work with `--bg`, and survive a respawn? | T6, T29 |
| d | What does `--add-dir <repo>` load? The [docs](https://code.claude.com/docs/en/permissions) list skills, commands and subagents, and two settings keys | T6, T8 |
| e | Is a one-line bracketed paste recorded word for word? | T2 |
| f | What does a paste without Enter do to a permission prompt? | T2 |
| g | What do the real screens look like? | T2 |

Two other agents were testing a, d, dialog detection, long waits and the
permission check while this was written. Their results had not arrived.

## 4. Traps in this repo

| Trap | Where |
|---|---|
| A single repo whose path isn't `"."` means "old workspace, session inside the repo" | `Workspace.LegacySubdir` |
| `Mail.Wait` returns at once for a closed question, so a loop on `timed_out` spins | `mailsvc/wait.go` |
| `NoOptDefVal` on `--wait` makes pflag read `--wait 5m` as a flag and an argument | `machine_mail.go` |
| `--disallowedTools` and `--add-dir` take several values and would swallow the prompt: one token each | `claude/start.go` |
| The mailbox is written only by the daemon; the CLI is a client | ADR 0096 |
| A receipt has no `seq`, so "after seq N" misses state changes | `mail/store.go` |
| The Conversation tab reads mail only for headless and `ws` runner agents | `ConversationView.tsx`, `mailWorkspaceId` |
| Every person caller shares one long-poll key, with a limit of 4 | `mailsvc/polls.go` |
| `ws` on the `PATH` is the released one. Test with a binary you built, and a scratch `WS_CONFIG_DIR` | – |
| New guides and commands are checked against each other | `llm_test.go`, `mail_docs_test.go` |
| `generate_handler!` and `COMMANDS` must be in the same order | `lib.rs`, `online/dispatch.rs` |
