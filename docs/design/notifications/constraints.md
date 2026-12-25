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

### Checked by T1

2.1.358, Linux pod, 2026-12-24, `cmd/fake-anthropic` for every model turn,
scratch `CLAUDE_CONFIG_DIR` and `HOME`, permission mode `default`. **Probe**
marks a result taken from the tester's report (workspace
`notify-probe-trust-054adde6`) and not repeated; it imitated `ws`'s trust write
and typing rather than running `ws`. `<bg>` is
`claude --bg --settings '{"worktree":{"bgIsolation":"none"}}' --model claude-sonnet-5-6 --permission-mode default`.
"Trust X" is `projects[X].hasTrustDialogAccepted: true` in `.claude.json`.

| # | Question and command | Result | Runs |
|---|---|---|---|
| a | Trust only the session's folder, nothing above; `<bg> -- <prompt>` in it | **Yes.** Starts for a plain folder and for a git root; with no entry both are refused. `respawn` and attach also work (3/3 each). Probe | plain 11/11, git root 11/11, no entry 4/4 and 4/4 |
| b | `claude stop`, remove the folder's entry, then `claude attach <id>` with the config folder as working directory | **No dialog.** Exit 1, `Couldn't wake <id> — Workspace not trusted`; the session stays `stopped`; no entry is written | 3/3 |
| b | The same with the entry kept (control) | Wakes and draws the input box; `idle` | 3/3 |
| c | `<bg> --add-dir=<dir> --append-system-prompt=<two lines> -- <two-line prompt>`, and without `--`; then `stop`, `respawn <id>` and another turn | **Yes.** Prompt whole, both system lines in the request, a skill in `<dir>` listed; both options are in `respawnFlags` as one token each and in force after `respawn` | 3/3 with `--`, 3/3 without |
| d | `<bg> --add-dir=<ws>/repo` in `<ws>` | See below. Probe | 3 per case |
| e | Idle: bracketed paste, check the box, Enter | **Word for word** for the one-line notice, a 374-char line, a 3-line message and `1`. 2499 chars shows as `[Pasted text #1]` and is recorded wrapped in `<pasted_content>`; the limit is between. Probe | 3/3 each |
| e | Busy (reply delayed 25 s): paste, 1.5 s, Enter | **Word for word**: the transcript has a `queue-operation` `enqueue` and then a `user` entry equal to the message, for the notice, `1` and a 320-char line | 3/3 each |
| f | Bracketed paste, no Enter, into a permission prompt; the notice and `1` | Nothing answered; the pasted text shows in the box and the prompt stays. Also held for plan approval, `AskUserQuestion`, MCP elicitation, trust, MCP server approval and `/model` (42/42 in all). Probe | 3 each |
| f | The same with `y`, on a Bash prompt | Nothing run, still `waiting` / `permission prompt` | 3/3 |
| g | What do the screens look like? | [testdata/screens](../../../internal/claude/testdata/screens/README.md) | 1 each |

**(d) What `--add-dir <repo>` loads** (probe). The added repo needs its own
trust entry, or `--bg` refuses with `Added folder not trusted`; a plain folder
under a trusted one doesn't.

| From `<repo>` | Loaded |
|---|---|
| skills, slash commands, agents | at start |
| `CLAUDE.md` and its imports, `.claude/CLAUDE.md`, rules, `CLAUDE.local.md` | when a file in the repo is read or written; at start with `CLAUDE_CODE_ADDITIONAL_DIRECTORIES_CLAUDE_MD=1` |
| path-scoped rules, nested `CLAUDE.md` | on a matching file |
| settings allow and **deny** rules, `env`, hooks, `.mcp.json` | **never**, with or without `--add-dir` |

Plugins were not tried. The options survive `respawn`.

**What T2 must know** (probe unless it is about a recorded screen):

- A lone `1` typed raw approves a permission prompt or a plan, and answers
  `AskUserQuestion`, before Enter. Text and Enter at `AskUserQuestion` submits
  the text as the answer, pasted or not.
- At `/model` and `/theme` Enter saves a choice; with a person's draft the text
  is appended to it; in `!` mode it runs as a shell command.
- `agents` says `idle` for a draft and for `!` mode, so the screen must be
  checked too. After a wake it can say `idle` while the screen still shows
  "Session is starting".
- A dialog that opened after the text was in the box was not answered by Enter
  (12/12; undocumented).
- With the gateway only in the shell's environment, `respawn` then attach, or
  attach from another folder, can stop the session with `No LLM gateway`. With
  it in settings `env` it woke 6 of 6.
- The recorded screens disagree with design section 5 in three places: the rule
  above the box carries the session's title, dialog hints are lower case, and a
  signed-out session shows an empty box. No `idle-placeholder` screen could be
  made.

Not run: real models and Anthropic's API, `auto` mode, macOS, Windows, remote
machines, other Claude Code versions, plugins.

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

## Live check

T28, run at `e60f5c08` on 2026-12-25 (UTC), Linux pod (x86_64, 48 CPUs), Claude
Code 2.1.358, `ws` and `ws-online` built from the branch, each scratch set with
its own `HOME`, `CLAUDE_CONFIG_DIR`, `WS_CONFIG_DIR`, `XDG_RUNTIME_DIR` and
daemon. Answers were given in the web app with headless Chromium.

**Result:** items 1, 2, 3, 7 and 8 passed every time. **Item 6 fails on this
branch**, and fails for a long one-line command even with T25 merged in.
Item 6 passes since the long paste fix: see "Item 6 after the long paste fix".

| # | Item | Passes | Seen |
|---|---|---|---|
| 1 | Ask with `--wait` in the background, answer in the web app | 5/5 | The agent woke 1–2 s after the answer with `"body":"Yes"`, ran its next command, and the item closed as answered and read. No notice was typed. While it waits, `claude agents` says `busy` / `working` |
| 2 | The same, waiting command killed (`kill -9`) | 3/3 | The card said "Not picked up yet"; about 8 s later the exact notice was typed, the agent ran `ws machine inbox`, and the answer became `read` |
| 3 | The same, with a permission prompt open | 3/3 | "Not delivered yet", "the agent isn't at its prompt"; after 40 s the prompt was unchanged and no notice had been sent. Pressing `1` in an attached terminal ran the command, and the notice arrived 9–16 s later |
| 4 | A child's question past 10 minutes | 1/1 | Listed as `i4's child`, "i4 hasn't answered in 10 minutes."; answered by the person, the child woke within 1 s. No notice was typed |
| 5 | A question open 60 minutes, then answered | 1/1 | Answered after 60 min 49 s. The same waiting process was still running; it printed the answer and the agent woke |
| 6 | A blocked action, allowed from the app, on this branch | **0/1** | Claude Code blocked the command and it didn't run, but **no item appeared**. The session's `--settings` has no `PermissionDenied` hook and `ws machine hook` is an unknown operation: T25 is on `origin/feat/notify-t25` (`09796dcc`) and isn't merged here |
| 7 | Daemon and `ws-online` restarted during a question | 3/3 | `kill -9` of the daemon, then `ws-online` restarted. The feed was identical before and after (open and closed items); the answer woke the agent. In one round nothing else started the daemon for 20 s, and the waiting command did |
| 8 | A root-repo workspace made by `ws` from `origin/main`, restored with this build | 3/3 | `ws restore` brought back all three. Each woke with a web answer, and each got the typed notice after its wait was killed |

### Item 6 with T25 merged

Not this branch: a throwaway build of the tree `git merge-tree` gives for
`e60f5c08` and `09796dcc` (conflicts only in `docs/tools/ws-message.md` and
`guides/ws-message-feed.md`). Nothing was merged or pushed from it.

| Command | Passes | Seen |
|---|---|---|
| Short, one line | 1/1 | Card with Allow; the approval was typed, the command ran once, the item closed as allowed |
| Over 2900 characters, three newlines | 1/1 | Allow enabled only after scrolling to the end; typed, submitted, ran, closed as allowed |
| Over 2900 characters, one line | **0/2** | The approval was pasted into the box as `[Pasted text #N +1 line]` and **Enter was never pressed**. The card said "Not delivered yet" |

- **Cause.** `pastePlaceholder` (`internal/claude/send.go:72`) accepts
  `+N lines` only. Claude Code writes `+1 line` for the approval of a long
  one-line command, which has one newline. The line is the same on this branch.
- **What followed (1 run).** Enter pressed by hand submitted the approval and
  the command ran. The card stayed "Not delivered yet", and `ws` pasted the
  approval into the box a second time. About 10 minutes after Allow, the card
  offered **Allow this action** again, for a command that had already run.
- **What the reviewer gets.** A long approval is recorded wrapped in
  `<pasted_content>`, both multi-line and submitted by hand.

### Item 6 after the long paste fix

Run at `e416fddb` (T25 and the `+1 line` fix both in) on 2026-12-25 (UTC), with
the same pod, Claude Code and scratch directories as above, Allow pressed in
the web app.

| Command | Passes | Seen |
|---|---|---|
| Blocked, 3015 characters, one line | **2/2** | Allow enabled only after scrolling to the end. The approval showed as `[Pasted text #1 +1 line]` (seen in 1 run's log) and was submitted about 1.5 s after the tap, once, wrapped in `<pasted_content>`. The command ran once. The item closed as Allowed, and no message was left open |

- The reviewer was again scripted. 2.1.358 asks it for a
  `<severity>N</severity>` score, and the transcript it shows has one JSON line
  per turn and per action. The proxy scored a `BLOCKME` command 90 until a
  user line held the approval and that command, then 0.
- After the first run the header still read "1 need input", with no open item.
  Not investigated; `cmd/fake-anthropic` answers Claude Code's other side
  requests with `ok`.

### Also checked

| Check | Passes | Seen |
|---|---|---|
| `send person` shows in the Inbox with no banner | 1/1 | A `Message` item, marked read when shown; no "Waiting for answer" on that agent. An agent with an open question did show the banner |
| Items survive a killed daemon | 3/3 | Item 7 |

### What was not real

- **The model.** Every turn came from `cmd/fake-anthropic` with scripted rules,
  behind a logging proxy. No agent decided anything, and none was told by a
  prompt how to ask the person.
- **The auto mode reviewer.** With a gateway, 2.1.358's server-side check
  refuses every action, so items 6 ran with `CLAUDE_CODE_AUTO_MODE_SERVER=0`,
  and the proxy answered the classifier: it blocked commands marked `BLOCKME`
  until a user message held the approval and the command. **Whether a real
  reviewer accepts the approval, above all one in `<pasted_content>`, is still
  unknown.**
- The permission prompt came from an `ask` rule for `touch`.
- "Released `ws`" was a build of `origin/main` (`cec7da9e`), and the reboot was
  `claude stop` and `claude daemon stop`.
- Not run: a phone, push notifications, the desktop app, macOS, Windows, remote
  machines.
