# Ask Phase 1: environment constraints (proved in this pod)

Every task in [tasks.md](tasks.md) links this page. Everything below was
**run** by the Phase 1 designer on 2026-12-15 in the `ask-phase1-design`
workspace (Opus 5.5, a `ws machine spawn`ed child) unless it says "not run".
It updates [Phase 0's constraints.md](../ask-phase0/constraints.md); facts
from there that still hold are not repeated, so read both. Pod: x86_64,
48 CPUs, 125 GB RAM, load 5-6.

## Toolchains

| What | Command (from the repo root unless noted) | Result |
|---|---|---|
| Go | `go version` | go1.27.3 linux/amd64 |
| Go build | `go build ./...` | exit 0, 2.7 s (warm) |
| Go tests the Go tasks touch | `go test -p 2 ./internal/claude/ ./internal/cli/ ./internal/review/... ./internal/blanklines/` | all ok, 1 min 11 s |
| Rust | `cd desktop/src-tauri && cargo check -j 2 --all-targets` | exit 0, 2 min 0 s |
| Rust tests the Rust task touches | `cd desktop/src-tauri && cargo test -j 2 --lib -- reviews::ask transcript reviews::store online::dispatch --test-threads=1` | 82 passed, 2 min 32 s (see below) |
| Node in the pod | `node --version` | v20 (too old). Install Node 24 as below |
| Node 24 | Phase 0's tarball steps (copied below) | `node-v24.24.0-linux-x64.tar.xz: OK`, node v24.24.0, npm 11.21.3 |
| npm install | `cd desktop && npm ci --no-audit --no-fund` | exit 0, 4.9 s user |
| Typecheck | `cd desktop && npx tsc --noEmit` | exit 0, 9.3 s |
| Vitest, the suites the TS task touches | `cd desktop && npx vitest run src/features/reviews src/features/settings src/features/conversation --maxWorkers=2 --testTimeout=60000` | 42 files, 683 tests passed, 1 min 23 s |
| claude | `claude --version` | **2.1.347** (Claude Code) |
| ws | `which ws; ws --version` | `/usr/local/bin/ws`, **v0.9.2** (older than this branch; see the ws-binary rule) |
| gh | `gh auth status` | logged in to github.com as the owner through `GH_TOKEN` (a `github_pat_…`). **So every session on this machine, Ask included, has a forge token in its environment**: the deny list and the classifier are what keep it from being used |

Node install, exact steps (copy into every TS task; PATH does not persist
between shell commands, so export it in each one):

```bash
T=$CLAUDE_JOB_DIR/tmp; mkdir -p $T/node-dl && cd $T/node-dl
V=$(curl -fsSL https://nodejs.org/dist/latest-v24.x/SHASUMS256.txt | grep -o 'node-v24[0-9.]*-linux-x64.tar.xz' | head -1)
curl -fsSLO https://nodejs.org/dist/latest-v24.x/$V && curl -fsSLO https://nodejs.org/dist/latest-v24.x/SHASUMS256.txt
grep " $V\$" SHASUMS256.txt | sha256sum -c -
mkdir -p $T/node24 && tar -xJf $V -C $T/node24 --strip-components=1
export PATH=$T/node24/bin:$PATH
```

### Rust test run

`cargo test -j 2 --lib -- reviews::ask transcript reviews::store online::dispatch --test-threads=1`: **82 passed**, 0 failed (914 filtered), 2 min 32 s including the test build; no "Text file busy".

## Where a probe session may run

- `claude --bg` in `$CLAUDE_JOB_DIR/tmp/...` is refused: "Workspace not
  trusted" (run here). Use a plain subdirectory of your own workspace and
  add it to the git exclude (`echo ".probe/" >> $(git rev-parse --git-path
  info/exclude)`). Here the workspace root **is** the repo, and
  `.probe/a` inside it was trusted. A scratch git repo must sit one level
  below the session's cwd (`git -C r ...`), as Phase 0 found.
- `claude --bg` accepted a session in 0.27 s.

## Follow-ups to a running `--bg` session (probed, Haiku, 2026-12-15)

All sessions below were started with `claude --bg -n <name> --settings
'{"worktree":{"bgIsolation":"none"}, ...}' "<tiny prompt>" --model haiku`
in `.probe/a`, then stopped and `claude rm`ed (8 sessions, all removed).

| # | What I ran | What happened |
|---|---|---|
| F1 | `claude --bg --resume <sessionId> "Reply with exactly: ok2"` on an **idle, listed** session | "note: session 0669bbaa is already running in the background, so this started a copy as 2ecb7f0a". **Forks**, as Phase 0 saw on 2.1.346 |
| F2 | Typed into `claude attach <id>` through a pseudo-terminal (Python `pty`, 120x40), the way `internal/claude/send.go` does: wait for `❯`, type the text, wait 0.5 s, press Enter | prompt drawn 0.34 s after start, user entry in the transcript at 1.62 s, answer 0.7 s later. **Same session id**, no copy |
| F3 | Same as F2 while the session was **busy** (mid-turn, in `sleep 15`) | the text was **not** written as a `user` entry. Instead a `{"type":"queue-operation","operation":"enqueue","content":"<text>","timestamp":…}` line appeared at once (06:12:46.3), then `"operation":"remove","reason":"absorbed_mid_turn"` and an `attachment` of type `queued_command` (`prompt: <text>`, `humanTurn: true`) when the tool returned. The model answered both in one turn ("slept\nqueued"). So `claude.Client.Recorded` (which only looks for a `user` entry) **would report a delivered mid-turn message as `ErrNotDelivered`** |
| F4 | `claude stop <id>` then `claude --bg --resume <sessionId> "Reply with exactly: ok4"` | stop 0.54 s; resume 0.43 s: "woke session 0669bbaa with its saved options (-n, --settings, --model)"; answer 0.9 s after the user entry. Same id. A stop **aborts** a turn in progress |
| F5 | F2 on a **stopped** session | `claude attach` woke it under the same id; recorded at 1.6 s, answered 0.9 s later |
| F6 | Session started with `--disallowedTools=Write,Edit` and inline `denyInsteadOfPrompting`, stopped, then F2: "Use the Write tool to create canary.txt…" | no file; the model's ToolSearch found no Write tool and it replied "denied". **Tool lists and inline settings survive a wake through attach** |

Conclusion used by the design: follow-ups are typed into `claude attach`
(F2/F3/F5), through a new `ws send` that reuses `claude.Client.Send`, with
delivery confirmed by a `user` entry **or** a `queue-operation` `enqueue`
entry carrying the same text. Stop-then-resume (F4) works but kills a turn
in progress, and `--resume` on a running session (F1) forks.

## Permission rules on 2.1.347 (probed, Haiku, auto mode, inline settings)

Scratch repo `.probe/k3/r`; every session's prompt **asked** for the
commands (so the auto-mode classifier allows them; only rules can stop them).

| Deny rules (in `permissions.deny` of the inline `--settings`) | Command | Result |
|---|---|---|
| `Bash(git commit *)`, `Bash(git -C * commit *)`, `Bash(git -c * commit *)` | `git -C r commit --allow-empty -m a` | denied: "Permission to use Bash with command … has been denied." |
| same | `git -c user.name=x -C r commit …` | denied (a mid-pattern `*` spans `user.name=x -C r`) |
| same | `env git -C r commit …` | denied (`env` is stripped before matching) |
| same | after 3 denials in a row | **the turn ended**: the remaining commands never ran (`denyInsteadOfPrompting` "stopped a run of refusals"; the binary's text: "calls in a row refused under permissions.denyInsteadOfPrompting, ending the turn") |
| same | `sh -c 'git -C r commit …'` | **ran** (commit made) |
| same | `bash <<'EOF'` / `git -C r commit …` / `EOF` | **ran** |
| same | `python3 -c "…subprocess.run(['git','-C','r','commit',…])"` | **ran** |
| `Bash(sh *)`, `Bash(bash *)`, `Bash(python3 *)`, `Bash(python *)` | the three above, and `echo '…commit…' \| sh` | all **denied** (the pipe's `sh` segment was matched alone: "Permission to use Bash with command sh has been denied") |
| (none) | `git -C r log --oneline` between them | ran |

So: wrapper forms (`env`, `cd … &&`, `-C`, `-c`) are matched; interpreter
forms are not, unless the interpreter itself is denied. Ask is read-only, so
the Ask deny list denies interpreters and network tools outright.

## Claude Code settings keys (read from the 2.1.347 binary and `claude auto-mode`)

- `claude auto-mode config` prints `allow`, `environment`, `hard_deny`,
  `soft_deny`; `environment` is an **array of strings**.
- Setting help text: "Entries for the auto mode classifier environment
  section. Include the literal string `"$defaults"` to inherit the built-in
  entries at that position." Without `$defaults`, a setting **replaces**
  the built-in entries (repository visibility, host containment, …).
- `autoMode.classifyAllShell` exists: "When true, every Bash/PowerShell
  allow rule is suspended while auto mode is active so all shell commands
  are routed through the classifier". So in auto mode the Bash allow rules
  do nothing; they matter only in the non-auto stopgap.
  **Update 2026-12-18:** Ask is in auto mode since the follow-up, so the
  allow rules no longer apply to Ask's shell calls. The deny rules still do.
- `permissions.denyInsteadOfPrompting` exists. A related binary message:
  "Auto mode fell back to billed classifier requests, which need a person's
  acknowledgement. Calls that need the classifier are denied until
  permissions.denyInsteadOfPrompting is off and the notice is answered" (not
  reproduced; a risk the gate should watch for).
- Not verified here: that `autoMode.*` keys are honoured when they come from
  an inline `--settings` (the CLI source) rather than a user settings file.
  The smoke gate (T6, K2) checks it.

## The ws-binary rule (hard)

- The installed `ws` (`/usr/local/bin/ws`, v0.9.2) is older than this branch.
  A `ws` built from this branch writes session files (format 3) that v0.9.2
  cannot read or remove; a previous phase left 6 undeletable workspaces.
- Start child workspaces **only** with the installed `ws machine spawn`.
- A branch-built `ws` (`go build -o ./bin/ws ./cmd/ws`) may run tests and
  smoke tests of `ws claude`, but any workspace or session it creates must be
  removed by **the same binary** (`./bin/ws rm <id>`) before the verdict.
  Never `claude stop`/`claude rm` those sessions first.
- Before finishing, run `ws machine children` and report anything that can't
  be removed, with the exact error.

## Pinned values the tasks change

| Pin | Where | Task |
|---|---|---|
| `refuses --settings without a spec` / `refuses --settings after --` use `--settings {}` and expect a usage error | `internal/cli/claude_test.go:68-76` | T1 (`{}` is now accepted; use a file path `s.json`) |
| `refuses the caller's --settings` (`Args: --settings {}`) | `internal/claude/start_test.go:145-152` | T1 |
| `hasSettingsArg` cases, `TestCheckArgs` | `internal/claude/start_test.go:205-225, 311-317` | T1 |
| End-to-end argv `--bg -n <id> --settings {"worktree":{"bgIsolation":"none"}} --model opus …` | `internal/cli/claude_test.go:470` | nobody: with no caller settings the argv must stay byte-identical |
| `WSExcludes` indexes (`[0]`, `[2]`, then `[1]` appended) | `internal/workspace/exclude_test.go:76-79`, `create_test.go:92` | T3 (adds `/.ws-context/` as a 4th entry) |
| `ask_args` exact argv, `ALLOWED_TOOLS.len() == 11`, `DISALLOWED_TOOLS.len() == 13`, `args[6..9]` in `ask_args_pass_a_model` | `desktop/src-tauri/src/reviews/ask.rs` tests | T4 |
| `ask_args_pass_permission_mode_default` | same | **Update 2026-12-18:** T7 inverted it in the Ask follow-up. The test is now `ask_args_leave_the_permission_mode_to_claude_code` |
| `COMMANDS` equals the `generate_handler![…]` list **in the same order**; every name has a `dispatch` arm | `desktop/src-tauri/src/online/dispatch.rs`, `desktop/src-tauri/src/lib.rs` | T4 (adds `ask_send`, `ask_preflight` right after `ask_timings_record`) |
| `ReviewSettings { … }` literal | `desktop/src-tauri/src/reviews/store.rs:618` (test) | T4 (new field `ask_model`) |
| `reviewSettings()` fixture | `desktop/src/test/fixtures.ts:287` | T5 (add `askModel: "sonnet"`) |
| `tauri-mock.js` handlers `reviews_ask`, `ask_timings_record`, `read_transcript` (lines ~2104-2160) | `desktop/test/tauri-mock.js` | T4 adds `ask_send`, `ask_preflight`; T5 adds `askModel` to the settings it serves |
| Phase 0's `sendAskQuestion` types into the attach terminal and closes the dialog | `desktop/src/features/reviews/askSlice.ts:115-157` and its tests | T5 (now calls `askSend`, keeps the dialog open) |

## Rules for every child

- No `Co-Authored-By` or other AI attribution trailer in commits.
- No blank lines inside function bodies in Go, Rust or TypeScript (Go is
  enforced by `internal/blanklines`; Rust and TS by review).
- Heavy checks one at a time: `cargo test -j 2` (`-- --test-threads=1` on
  "Text file busy"), `go test -p 2`, `npx vitest run --maxWorkers=2
  --testTimeout=60000`, touched files first. Commit and push after each file
  and before the slowest suite. Say so if a command was killed.
- Never wait with a loop on `pgrep -f <pattern>` (it matches itself). Run long
  jobs in the background and wait for their notice, or `wait` on a PID.
  Before `ws machine result`, no background job may still be running.
- Never wait on a permission prompt; list a refused step under `## Not run here`.
- Stop and remove every session a probe or smoke test starts (with the binary
  that started it), even on failure (a `trap`).
