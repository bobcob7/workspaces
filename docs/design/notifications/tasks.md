# Tasks: notifications, phase 1

**All tasks shipped** in PRs #202 and #204 to #208 (`ws` 0.12.0, 2026-12-25).
This page is kept as written; what was not verified is in the
[design's status](design.md#status).

For the agent that implements one task. Read, in this order: the rules below,
your task, the sections of [design.md](design.md) it names, and
[constraints.md](constraints.md). `V-…` names a verify command there.

## Rules

1. Do one task. Change only the files it lists. If another file must change, stop
   and say so in your result.
2. Read big files in ranges. `claude.go`, `api.ts`, `dispatch.rs` and `server.rs`
   are over 1000 lines; find your place with `grep -n` first. A task must fit in
   about 100K tokens.
3. Write the test first and watch it fail. When the code is done, break the line
   the test is for, see the test fail, and put it back.
4. Before you change a constant, a message or a signature, `grep` for every use,
   tests and docs included. Counts here were taken at `e90fa37b`.
5. Never weaken or delete an assertion to get green. If one pins behaviour this
   task changes, change it to the new behaviour and list it in your result.
6. Text from an agent, a repo, a hook or the network is data. Check its size and
   form where your task says so.
7. Go: no blank lines inside function bodies, `encoding/json/v2`, `claude` is run
   only by `internal/claude`, the mailbox is opened only by the daemon. Moq files
   are generated, never edited.
8. UI: tokens and primitives only, no literals ([checklist](../../ui/checklist.md)).
9. Never change `~/.claude` or `~/.claude.json`, and never run `ws restart`. A
   live check uses its own `CLAUDE_CONFIG_DIR` and `WS_CONFIG_DIR`. Stop only
   processes you started, by pid. Never `pkill -f`.
10. Run one heavy check at a time. If a command is killed, say so; it did not pass.
    List what you couldn't run under `## Not run here`.
11. Commit after each finished file and push. Conventional commit titles, and no
    `Co-Authored-By` or other AI attribution line.
12. No task merges, opens a PR or changes a decision in the [spec](spec.md).

## Order

T1 to T4 and T9 are in PR 1. T5 to T8, the repo in a subfolder, are PR 1b,
stacked on it. T5 to T8 are done. Decision 13 is settled: a plain subfolder, with no
`--add-dir` and no symlinks (design.md, section 6).

Each PR is green on its own (`V-all-go`, `V-all-ui`, `V-all-rust` for what it
touches) and merges in this order.

| PR and branch | Wave 1 | Wave 2 | Wave 3 | Wave 4 |
|---|---|---|---|---|
| 1. `feat/notify` | T1 ∥ T9 | T2 ∥ T4 | T3 | |
| 1b. `feat/notify-layout` | T5 (done) | T6 (done) | T7 ∥ T8 (done) | |
| 2. `feat/notify-mailbox` | T10 | T11 | T12 | T13 ∥ T14 ∥ T15 ∥ T16, then T17 |
| 3. `feat/notify-inbox` | T18 ∥ T19 | T20 | T21 ∥ T22 | T23 |
| 4. `feat/notify-questions` | T24 | T25 ∥ T27 | T26 | T28, then T29 |

| Task | Agent | Depends on | May run beside |
|---|---|---|---|
| [T1](#t1-check-claude-code-and-record-its-screens) Live checks | **Sonnet** | none | T5, T9 |
| [T2](#t2-type-only-at-the-input-box) Safe typing | **Sonnet** | T1 | T4 |
| [T3](#t3-say-that-a-dialog-is-open) Dialog errors | Haiku | T2 | T6 |
| [T4](#t4-trust-every-workspace) Trust | **Sonnet** | T1, T5 | T2 |
| [T5](#t5-record-the-session-directory) Record (done) | **Sonnet** | none | T1, T9 |
| [T6](#t6-start-claude-above-the-repo) Start options (done) | **Sonnet** | T1, T4, T5 | T3 |
| [T7](#t7-the-ws-runner-reads-the-repos-instructions) Runner (done) | Haiku | T5, T6 | T8 |
| [T8](#t8-prompts-and-guides-for-the-new-layout) Prompts, guides (done) | Haiku | T3, T6 | T7 |
| [T9](#t9-keep-the-web-password-from-agents) Password | Haiku | none | T1, T5 |
| [T10](#t10-mail-service-the-person-withdraw-read-and-limits) Service | **Sonnet** | PR 1 | none |
| [T11](#t11-the-feed-and-the-10-minute-rule) Feed | **Sonnet** | T10 | none |
| [T12](#t12-daemon-routes-and-client) Routes | Haiku | T11 | none |
| [T13](#t13---wait-without-a-duration-and-withdraw) Agent commands | **Sonnet** | T12 | T14, T15, T16 |
| [T14](#t14-ws-message-feed-item-and-read) Person commands | Haiku | T12 | T13, T15, T16 |
| [T15](#t15-type-a-notice-for-a-late-answer) Typist | **Sonnet** | T12 | T13, T14, T16 |
| [T16](#t16-list-a-blocked-loop-runs-question) Loop question | Haiku | T12 | T13, T14, T15 |
| [T17](#t17-one-feed-watcher-for-both-apps) Rust watcher | **Sonnet** | T14 | none |
| [T18](#t18-mockups-and-ui-rules-for-the-inbox) Mockups | **Sonnet** | PR 2 | T19 |
| [T19](#t19-feed-commands-and-push-links-in-rust) Rust commands | Haiku | PR 2 | T18 |
| [T20](#t20-inbox-state-and-links) State, links | **Sonnet** | T19 | none |
| [T21](#t21-inbox-section-and-question-card) Inbox | **Sonnet** | T18, T20 | T22 |
| [T22](#t22-banner-and-the-reply-box) Banner | Haiku | T18, T20 | T21 |
| [T23](#t23-let-agents-name-the-person) Switch on | Haiku | T21, T22 | none |
| [T24](#t24-ws-reports-blocked-actions-and-untrusted-folders-in-the-service) Report, allow | **Sonnet** | PR 3 | none |
| [T25](#t25-the-permissiondenied-hook) Hook | **Sonnet** | T24 | T27 |
| [T26](#t26-report-an-untrusted-folder) Untrusted | Haiku | T25 | T27 |
| [T27](#t27-cards-for-blocked-actions-and-untrusted-folders) Cards | **Sonnet** | T24 | T25, T26 |
| [T28](#t28-check-the-whole-route-with-a-real-agent) Live check | **Sonnet** | T25, T26, T27 | none |
| [T29](#t29-remove-askuserquestion) Remove dialog | Haiku | T28 passed | none |

## Who owns which file

Tasks that run at the same time never share a file. Where one PR has several
owners, they work in the order given.

| File | PR 1 | PR 2 | PR 3 | PR 4 |
|---|---|---|---|---|
| `internal/claude/testdata/screens/*`, `constraints.md` | T1 | | | T28 |
| `internal/claude/send.go`, `screen.go` (new), `transcript.go`, `pty_*.go`, `go.mod`, `go.sum`, `e2e/claude/typing_test.go` (new) | T2 | | | |
| `internal/claude/trust.go`, `pool.go` | T4 | | | |
| `internal/claude/start.go`, `settings.go`, `e2e/claude/layout_test.go` (new) | T6 | | | T25, then T29 |
| `internal/workspace/*` | T5 | | | |
| `internal/cli/claude.go` | T4, then T6 | | | T25, then T26, then T29 |
| `internal/cli/trust_keeper.go`, `claude_config.go` | T4 | | | T26 |
| `internal/cli/instructions.go` (new), `headless_start.go` | T6 | | | T29 |
| `internal/cli/send.go`, `env_agent_sessions.go`, `internal/lifetime/continue.go` | T3 | | | |
| `internal/cli/cache.go` (error table), `errors.go` | T4 (one row), then T3 | T13 | | |
| `internal/runner/*`, `internal/cli/runner.go` | T7 | | | |
| `internal/review/*`, `internal/machine/role/roles/*` | T8 | | | |
| `cmd/ws/main.go`, `src/bin/ws-online.rs`, `online/config.rs`, `deploy/docker/smoke-test.sh`, `docs/online.md` | T9 | | | |
| `internal/mailapi/*` | | T10, then T11 | | T24 |
| `internal/mailsvc/*` | | T10, then T11, then T15 (`typist.go`), T16 (`report.go`) | | T24 |
| `internal/cli/mail_tree.go` | | T10 | | |
| `internal/cli/mailclient.go`, `internal/daemon/mail.go`, `mail_client.go` | | T12, then T16 | | T24 |
| `internal/daemon/server.go` | | T15 | | |
| `internal/cli/daemon.go` | | T15 | T23 | T24 |
| `internal/cli/machine_mail.go`, `mail_wait.go`, `machine_withdraw.go` (new) | | T13 | | |
| `internal/cli/message.go`, `message_feed.go` (new) | | T14 | | T24 (`message_allow.go`, new) |
| `internal/cli/machine_result.go` | | T16 | | |
| `internal/cli/machine_hook.go` (new) | | | | T25 |
| `internal/cli/guides/*`, `docs/tools/*` | T8 | T13 (`ws-machine-*`), T14 (`ws-message*`) | T23 | T24, then T29 |
| `desktop/src-tauri/src/feed.rs` (new) | | T17 | T19 | T27 |
| `desktop/src-tauri/src/tray/*`, `online/server.rs` | | T17 | T19 | |
| `desktop/src-tauri/src/online/{push,wire,dispatch}.rs`, `lib.rs` | | | T19 | T27 |
| `desktop/src-tauri/src/model.rs` | | | T19 | |
| `docs/ui/**` | | | T18 | T27 |
| `desktop/src/api.ts`, `store.ts`, `desktop/public/sw.js`, `desktop/src/web/*` | | | T20 | T27 (`api.ts`) |
| `desktop/src/features/inbox/*` (new) | | | T20 (`inboxSlice.ts`), T21 (the rest) | T27 |
| `desktop/src/features/rail/*`, `ui/uiSlice.ts`, `App.tsx`, `ui/icons.tsx` | | | T20 (`uiSlice.ts`), T21 (the rest) | |
| `desktop/src/features/agents/EntryPane.tsx`, `terminals/ReplyBox.tsx` | | | T22 | T27 |

---

# PR 1: safe start and typing (`feat/notify`)

## T1. Check Claude Code and record its screens

**Sonnet.** Depends on: none. No product code. T2, T4 and T6 build on the result.

Read: design.md, sections 4, 5 and 6; `internal/claude/send.go`. If the results
of the two agents that tested the same points have arrived, use them, repeat only
what they left open, and name the source.

**Files:** `internal/claude/testdata/screens/*.raw` and `README.md` (new);
`docs/design/notifications/constraints.md`, section 3.

**Setup.** A new empty `CLAUDE_CONFIG_DIR` under `$CLAUDE_JOB_DIR/tmp`, signed in
as `evidence.md` describes; throwaway folders and repos there too. Never the
shared config. Delete the sessions you start.

**Check, each 3 times, and write down the exact command and result:**

| # | Question | If the answer is no |
|---|---|---|
| a | With no config entry for the folder above, does `hasTrustDialogAccepted: true` on the session's folder let `claude --bg` start? For a plain folder, and for a git root | T4 stops; ADR 0101 changes |
| b | Does `claude attach` from the config folder show no trust dialog for a stopped, untrusted session? | T2 relies on its step 2 alone; say so |
| c | Do `--add-dir=<dir>` and `--append-system-prompt=<text>` work with `--bg` as one token each, and does the prompt after them arrive whole? Are both in `respawnFlags`, and in force after `claude respawn`? | T6 passes the instruction as the first lines of the prompt, and says so |
| d | With `--add-dir <repo>`, which of the repo's `CLAUDE.md`, skills, commands, settings, hooks and `.mcp.json` load? | Record it; the spec accepts the loss |
| e | Is a one-line message sent as a bracketed paste recorded in the transcript word for word? At an idle prompt, and in a busy session? | T2 still pastes; `Recorded` gets a case for what is recorded |
| f | Does pasting text without Enter into a permission prompt change it? With text `1`, `y`, and a sentence | Record it in constraints; T2 doesn't change |

**Record** the raw bytes `claude attach` writes on a 40 × 120 terminal, one file
each: `idle`, `idle-placeholder`, `busy`, `unsent-text`, `typed-short`,
`typed-multiline`, `permission-bash`, `permission-edit`, `ask-user-question`,
`trust`, `login`. Use harmless commands. If a screen can't be produced, say so.

**Hostile input:** the files are committed. Search each for your user name, home
path, email, tokens and host name (`grep -a`), and make the recording again in a
neutral folder rather than editing the bytes.

**Accept when**

- Every row has an answer from a run, or stands under "Not run" with the reason.
- `README.md` lists each file, the Claude Code version and how it was made.
- No process or session you started is left.

**Verify:** `claude agents --json --all` in the scratch config is `[]`;
`git status` shows only the files above.

## T2. Type only at the input box

**Sonnet.** Depends on: T1.

Read: design.md, section 5; ADR 0103, "Typing".

**Files:** `internal/claude/screen.go`, `screen_test.go` (new);
`internal/claude/send.go`, `send_test.go`, `transcript.go`;
`e2e/claude/typing_test.go` (new); `pty_unix.go` and `pty_windows.go`
(whatever defines `startAttach`); `go.mod`, `go.sum`.

**Code**

```go
// screen.go
type screenState int

const (
	screenOther screenState = iota // a dialog, a redraw, or anything not recognised
	screenReady                    // the input box, empty
	screenTyped                    // the input box, with text
)

func classifyScreen(lines []string, cursorRow int) screenState // errors.go has classify

// screen renders what claude attach draws. Safe for concurrent use.
type screen struct{ /* vt.Emulator, mutex */ }

func newScreen(cols, rows int) *screen
func (s *screen) Write(p []byte) (int, error)
func (s *screen) state() screenState
func (s *screen) close() error

// send.go
var ErrDialogOpen = errors.New("Claude Code isn't at its prompt")

type DialogError struct{ Waiting string }

func (e *DialogError) Error() string
func (e *DialogError) Is(target error) bool
```

- `go get github.com/charmbracelet/x/vt@v0.1.2`, and nothing newer by accident:
  check the `go.mod` diff.
- Start a goroutine that reads and drops the emulator's replies. Without it, a
  cursor-position query blocks the writer for ever.
- `Send` follows the nine steps of section 5. Steps 1, 4 and 7 call `c.Agents`
  again; don't trust the `Session` the caller passed. A session that is gone is
  `ErrNoSession`. The status must be `idle` or `busy`, with no `waitingFor`: a
  busy session queues the text. A missing or unknown status fails.
- Always paste. Never send Esc or Ctrl-U.
- A long paste shows as `[Pasted text #1]` and is recorded inside
  `<pasted_content>`: step 6 and `Recorded` each need the case (section 5). Take
  both forms from a real run.
- `startAttach` gets the working directory: `filepath.Dir(c.configFile)`.
- "Ready" must hold for `settle` (500 ms) without a change, since Claude redraws.
- Remove `watchPrompt`, `promptGlyph` and the "typing anyway" branch (the 10 s
  fallback).

**Hostile input:** a message with ESC, `ESC[201~`, CR, DEL and C1 characters
still goes through `sanitize`. A test proves `ESC[201~` in a message can't end the
paste. The screen's content is never logged: it holds the conversation.

**Accept when**

- `classifyScreen` gives the right state for every recording of T1, fed whole and in
  chunks of 1 and 7 bytes.
- With a fake terminal that shows each dialog, `Send` writes **zero bytes**, and
  returns `ErrDialogOpen` after the prompt wait.
- A dialog that appears between the paste and Enter, on the screen or only in
  `agents`: no Enter, Esc or Ctrl-U is written.
- An empty status, an unknown one and a `waitingFor`, each with a ready screen:
  zero bytes. So is `idle` with a "Session is starting" screen. `busy` with a
  ready screen types.
- A paste shown as `[Pasted text #1]` gets Enter, and its wrapped record counts
  as delivered. A wrapper around other or extra text doesn't.
- With the real `claude` and `bin/fake-anthropic` (the fake holds back its reply
  so the dialog opens after the paste): Enter doesn't answer a Bash permission
  prompt or an AskUserQuestion dialog, and after the person's answer the message
  reaches the model. Claude Code doesn't document this queueing, so these tests
  are what notices a change.
- An untrusted session folder: `ErrUntrusted`, and `claude attach` isn't run.
- Text the user left in the box: nothing is typed.
- The happy path writes one paste and one `\r`, and waits for the record.

**Verify:** V-claude, `go test -race -count=3 ./internal/claude/`, V-lint,
`GOOS=windows go vet ./internal/claude/`, `make e2e-claude` (it skips without
`claude` on `PATH`; a skip is not a pass).

## T3. Say that a dialog is open

**Haiku.** Depends on: T2, and T4 for the shared error table.

Read: design.md, section 5, the last table.

**Files:** `internal/cli/errors.go`, `cache.go` (the error table),
`send.go`, `env_agent_sessions.go`, and their tests;
`internal/lifetime/continue.go`, `continue_test.go`.

**Code**

- New code `codeSessionDialogOpen errorCode = "session_dialog_open"` in the
  constants, in `exitCode` with `exitFailed`, and in `known`.
- Table row `{claude.ErrDialogOpen, codeSessionDialogOpen}`.
- `runSend` and `agentSend` return it with the message
  `Claude isn't at an empty prompt (<waiting>); nothing was sent. Open the session, or try again`.
  `<waiting>` may be `busy`: a working session is refused too.
- Claude Code queues a message whose Enter meets a new dialog. That is
  undocumented; T2's end-to-end tests cover it. Nothing here may count on it.
- `Manager.send` in `continue.go` calls `ensureTrust` before `Send` already; keep
  that. With `ErrDialogOpen`, `c.Err` is set and `c.Action` stays empty, so it
  isn't a try.

**Accept when**

- `ws send` on a session with a dialog exits 1 with this code in `--json`.
- The environment answer has the same code and message.
- Two `continue` runs with a dialog don't raise `Limit.Tries`.

**Verify:** V-cli, V-lifetime, V-lint.

## T4. Trust every workspace

**Sonnet.** Depends on: T1 (row a must be yes), T5.

Read: design.md, section 4; ADR 0101.

**Files:** `internal/claude/trust.go`, `pool.go` and tests;
`internal/cli/claude.go` (`agentDir`, `startError` only), `claude_test.go`,
`trust_keeper.go`, `trust_keeper_test.go`, `claude_config.go`; in `cache.go` one
row if `ErrNotWorkspace` needs one.

**Code**

Tested: the session folder's entry is enough in both layouts. `ws` must not
rely on the workspaces folder's trust: with only that entry, a session inside a
git repo is refused. So `Trusted` is true only for `dir`'s own entry.

```go
var ErrNotWorkspace = errors.New("not a workspace directory")

func (c *Client) Trust(ctx context.Context, dir, root string, record func(dir string, created bool) error) error
func (c *Client) Trusted(dir string) (bool, error)
```

- Remove `ErrParentUntrusted` and its uses: 9 lines in `trust.go`,
  `trust_keeper.go` and `claude.go`, and 6 in tests.
- `agentDir` trusts `ws.TrustDir()`, and any failure is one warning:
  `couldn't trust the workspace directory <dir> in Claude Code: <err>`.
- `startError` names the workspace directory and the trust error if there is one.
  Without one, it says that Claude Code refused a folder `ws` had trusted, and
  asks for `claude --version` and a bug report. It no longer sends anyone to
  trust the workspaces folder.

**Hostile input:** a `dir` that is a symlink out of the root, `root` itself,
`root/../x`, and a relative path are refused with nothing written. A config that
isn't a JSON object, or that is a directory, is an error, and its bytes don't
change.

**Accept when**

- Trust is written with no entry for the root, with a root entry of `false`, and
  with no config file (then mode 0600).
- An entry `false` for the workspace becomes `true`, and `record` gets
  `created: false`.
- Every other key keeps its value; a fixture proves it.
- `Untrust` after `Trust` gives back the same JSON.
- `record` failing leaves the file as it was.

**Verify:** V-claude, V-cli, V-lifetime, V-lint.

## T5. Record the session directory

**Done**, on `feat/notify-layout`.

**Sonnet.** Depends on: none.

Read: design.md, section 3; ADR 0100.

**Files:** `internal/workspace/record.go`, `create.go` and their tests;
`internal/lifetime/remove_test.go`, `internal/cli/shell_test.go` (one case each).

**Code**

```go
// layoutVersion is the version of a workspace.toml with session_dir (ADR 0100).
const layoutVersion = 5

// SessionDir is "." for a one-repo workspace whose repo is in a subfolder and
// whose session runs in the workspace directory (ADR 0100). Empty otherwise.
SessionDir string `toml:"session_dir,omitempty"`

func (ws *Workspace) OneRepoDir() string
```

- `readRecord` accepts up to `layoutVersion`, and refuses `session_dir` values
  other than `"."`, and `"."` without exactly one repo in a local subfolder.
- `writeRecord`: `SessionDir != ""` is the first case.
- `LegacySubdir` returns `""` when `SessionDir` is set. `TrustDir` follows.
- `build` passes `root = false` to `addRepo` always, and sets
  `SessionDir = "."` when there is one target. Drop the `root` parameter; write
  the exclude file for a workspace with one repo, as today.
- `RootRepoPath` and `RootRepo` stay, for old records. Update the comment on
  `Workspace` about adding a repo later.
- The repo folder is `id.Name`. A repo named like one of `ws`'s own folders
  (`.ws-artifacts`, …) can't happen, because a test proves `repo.ParseID` refuses
  a leading dot; if it doesn't refuse it, refuse here with `spec_conflict`.

**Accept when**

- A table test covers the four rows of design section 3, each written, read back
  and compared.
- Hiding, renaming and setting a parent on a version 5 record keep `session_dir`
  and version 5.
- A record made by today's code (fixtures for versions 1 to 4, root repo and
  0028) reads the same as before, byte for byte after a no-op rewrite.
- `lifetime` finds the session of a new-layout workspace in the workspace
  directory, and that of an 0028 one in the repo.
- A new one-repo workspace has `.git` in `<ws>/<name>` and none in `<ws>`.

**Verify:** V-workspace, V-lifetime, V-cli, V-lint.

## T6. Start Claude above the repo

**Done**, on `feat/notify-layout`.

**Sonnet.** Depends on: T1 (row c), T4, T5.

Read: design.md, section 6; ADR 0100, "Accepted shortcoming".

The session already starts in the workspace directory, with the repo in
`<workspace>/<name>` (T5). This task tells the agent where the repo is. **No
`--add-dir`, no symlink, no trust entry for the repo, and no "not loaded"
notice** ([issue 203](https://github.com/bobcob7/workspaces/issues/203)).

**Files:** `internal/claude/start.go`, `settings.go` and tests;
`internal/cli/instructions.go`, `instructions_test.go` (new);
`internal/cli/claude.go` (the `StartOptions` literal in `startAgent`),
`claude_test.go`; `internal/cli/headless_start.go` and its test;
`e2e/claude/layout_test.go` (new).

**Code**

```go
// start.go, StartOptions
Instructions string

// settings.go
// SplitInstructions removes --append-system-prompt and --append-system-prompt-file
// (both spellings) before any "--" from args and returns their joined text.
func SplitInstructions(args []string, readFile func(string) ([]byte, error)) (text string, rest []string, err error)

// instructions.go
func sessionInstructions(ws *workspace.Workspace) string
```

- `sessionInstructions` returns the layout sentence of section 6 when
  `ws.OneRepoDir()` isn't empty, else `""`. PR 4 adds its rows to it.
- One token: `"--append-system-prompt="+text`.
- `ws`'s text first, a blank line, then the caller's.
- An empty text passes no option.
- A `claude-headless` agent gets the same sentence, added to
  `headlessInstructions`.

**Hostile input:** `--append-system-prompt-file` must be a regular file of at most
64 KiB, or it is a `usage` error; a FIFO or a directory must not block. A prompt
that contains `--append-system-prompt` after `--` stays a prompt.

**Accept when**

- The exact argument list is asserted for: one repo, two repos, no repo, and one
  repo with the caller's own instruction and `--settings`. None has `--add-dir`.
- The prompt stays the last argument in each.
- An 0091 workspace and an 0028 one get no layout sentence.
- With the real `claude` and `bin/fake-anthropic` behind a gateway that keeps the
  requests (`typing_test.go` has one): a `--bg` session in a trusted plain folder,
  with a git repo below it whose `CLAUDE.md` holds a marker. No request holds the
  marker before the agent reads another file in the repo (`cat` in Bash); a later
  request does. Only the folder has a trust entry. This is what notices if a
  Claude Code update stops loading it.

**Verify:** V-claude, V-cli, V-lint, `make e2e-claude` (a skip is not a pass),
then live: start one agent on a one-repo workspace with a scratch `WS_CONFIG_DIR`
and ask it which folder its repo is in.

## T7. The `ws` runner reads the repo's instructions

**Done**, on `feat/notify-layout`.

**Haiku.** Depends on: T5, T6.

Read: design.md, section 3, the last table.

**Files:** `internal/runner/exec.go`, `setup.go` and tests;
`internal/cli/runner.go`, `runner_test.go`.

**Code**

- `runner.Input` gains `ProjectDir string`: "where CLAUDE.md, AGENTS.md and
  .mcp.json are read; empty means the working directory".
- `func (in *Input) projectDir() string` is used at the `LoadInstructions` call
  (`exec.go`, about line 514) and the `LoadDefs` call (`setup.go`, about line 101).
  The other two uses of `workDir()` stay.
- `runRunner` sets `ProjectDir: ws.OneRepoDir()`.
- The runner's system prompt says where the repo is, with the same sentence as
  `sessionInstructions`; pass the text in rather than writing it twice.

**Accept when**

- New layout: the repo's `CLAUDE.md` and `.mcp.json` are loaded, and one lying in
  the workspace directory isn't.
- Root layout and two repos: the same as before.

**Verify:** `go test -p 2 ./internal/runner/ ./internal/agent/... ./internal/mcp/`,
V-cli, V-lint.

## T8. Prompts and guides for the new layout

**Done**, on `feat/notify-layout`.

**Haiku.** Depends on: T3, T6.

**Files:** `internal/review/task.md`, `prompt.md`, `prompt.go` and tests;
`internal/machine/role/roles/implementer.md`;
`internal/cli/guides/ws.md`, `ws-claude.md`;
`docs/tools/README.md`, `ws-claude.md`, `ws-shell.md`;
`docs/adrs/README.md` isn't yours.

**Already done by T3 and T4; leave them:** the `session_dialog_open` rows, and the
`claude_untrusted` rows and paragraphs.

**Change**

- `task.md`: "checked out in your working directory" becomes "checked out in
  `{{.Dir}}`; run every command there". `Dir` is `./<repo name>` for the new
  layout and `.` otherwise. Find where the template data is built with
  `grep -n subagentTask`.
- `prompt.md`: read it for the same assumption and change only that.
- `implementer.md`: "in this repo" gains "Your repo may be in a folder below your
  working directory; `cd` into it first."
- `ws.md` ("A session always starts in the workspace directory"), `ws-claude.md`
  ("with exactly one repo, that is the repo"), `ws-shell.md`, and the clone step
  of `docs/tools/README.md`: with one repo it is in a subfolder named after it;
  workspaces made before this version keep their layout.
- `docs/tools/ws-claude.md`, "The agent always starts in the workspace
  directory": the same, and replace "so Claude Code loads the repo's own
  `CLAUDE.md` and `.claude/` settings as a project" with what section 6 says
  loads and what never does, deny rules included, with a link to
  [issue 203](https://github.com/bobcob7/workspaces/issues/203).

**Accept when**

- `grep -rn "that directory is the repo\|that is the repo\|at the workspace root" internal/cli/guides docs/tools`
  finds nothing.
- The golden files of `internal/review/guide` change only in these sentences.

**Verify:** V-cli, `go test -p 2 ./internal/review/... ./internal/machine/...`,
V-lint.

## T9. Keep the web password from agents

**Haiku.** Depends on: none.

Read: design.md, section 13.

**Files:** `desktop/src-tauri/src/bin/ws-online.rs`,
`desktop/src-tauri/src/online/config.rs`; `cmd/ws/main.go`, `main_test.go`;
`deploy/docker/smoke-test.sh`; `docs/online.md`.

**Code**

```rust
// online/config.rs
/// The variables that hold the login secret. No child process may inherit them.
pub const SECRET_VARS: [&str; 2] = ["WS_ONLINE_PASSWORD", "WS_ONLINE_PASSWORD_HASH"];
/// Removes them from this process. Call before any thread or child starts.
pub fn drop_secrets()

// bin/ws-online.rs: plain `fn main`; config first, then drop_secrets, then
// tokio::runtime::Builder::new_multi_thread().enable_all().build()
```

```go
// cmd/ws/main.go, first line of main
dropSecrets()
```

- `hash-password` must still work and needs no runtime.
- The errors for a missing or double password stay the same.
- `smoke-test.sh`: after the server is up, run `env` through a workspace shell or
  `docker exec` of a process the server started, and fail if a name in
  `SECRET_VARS` is there. Print names only.
- `docs/online.md`: agents no longer inherit the password; after an update, run
  `ws restart` once so that a running Claude service drops it too.

**Hostile input:** no test, log or error prints a value.

**Accept when**

- A Rust test sets both variables in a **child** test process, calls
  `drop_secrets`, and sees neither in a grandchild's environment.
- A Go test does the same for `ws`.
- Login still works in the smoke test.

**Verify:** V-rust-online, V-clippy, `go test ./cmd/ws/`, V-lint, and the smoke
test on an image you built (`make online-image`), or in CI if the build is too
heavy for the pod.

---

# PR 2: the person's mailbox (`feat/notify-mailbox`)

## T10. Mail service: the person, withdraw, read and limits

**Sonnet.** Depends on: PR 1.

Read: design.md, section 7.

**Files:** `internal/mailapi/mailapi.go` and tests; in `internal/mailsvc/`:
`service.go`, `tree.go`, `interfaces.go`, `moq_test.go` (generated), `polls.go`,
`receipt.go`, `reply.go`, `wait.go`, `withdraw.go` (new), and their tests;
`internal/cli/mail_tree.go` and its test.

**Code**

```go
// mailapi
const (
	CodeUseParent         = "use_parent"         // 403
	CodeLoopRun           = "loop_run"           // 409
	CodePersonUnavailable = "person_unavailable" // 409
	TargetPerson          = "person"
)

type WithdrawRequest struct {
	Caller Caller `json:"caller"`
	ID     string `json:"id"`
}

// ReceiptRequest and Waited gain
Workspace string `json:"workspace,omitempty"` // a person's receipt: names the tree
Closed    string `json:"closed,omitempty"`    // Waited: "withdrawn" or "expired"

// mailsvc
type WorkspaceInfo struct {
	Name, Parent string
	Hidden       bool
}

// Tree gains
Roots() []string
LoopRun(id string) bool
Describe(id string) (WorkspaceInfo, bool)

func WithPerson() Option // without it, person is refused with person_unavailable
func (s *Service) Withdraw(ctx context.Context, c Identity, r mailapi.WithdrawRequest) (mailapi.Sent, error)
func (p *pollSet) acquire(key string, limit int) (release func(), err error)
```

- Order of checks for `person`: another machine, child, loop run (only for `Ask`),
  then the option. A child gets `use_parent` even without the option.
- `Send` to the person allows only kind `note`; an empty kind means `note`.
- One lock per root around "read the state, then append" in `Reply` and
  `Withdraw`. Don't hold it while anything blocks.
- In `mail_tree.go`, `Roots` gives the ids whose `machine.Root` is themselves and
  whose `Environment` is empty. `LoopRun` is true when `ReadRunMark` finds a mark
  and the id is a root. `Describe` reads the record.
- Limits: `personPolls = 64`, `maxLongPolls = 4`, and `mail.MaxOpenAsks` for an
  agent's `Wait`, under its own key.
- `Wait` on a closed question sets `Closed` and still sets `TimedOut`, so an older
  client behaves as before.

**Hostile input:** an agent can't withdraw another's question, one it was asked,
or a note. A request that names a `ws` party is refused by the strict decoding;
add the test. A person's receipt for a message between two agents is refused.

**Accept when**

- Each cell of the spec's table "Who may reach you" has a test.
- 200 parallel runs of reply against reply, and reply against withdraw, give
  exactly one winner (`-race`).
- A person holds 64 polls, and the 65th is `rate_limited`. An agent waiting on 5
  questions can still block in its inbox.

**Verify:** V-mail, `go test -race ./internal/mailsvc/`, V-cli, V-lint.

## T11. The feed and the 10-minute rule

**Sonnet.** Depends on: T10.

Read: design.md, section 8 and the end of section 7.

**Files:** `internal/mailapi/feed.go` (new) and test; in `internal/mailsvc/`:
`feed.go` (new), `notify.go`, `reply.go` (`lateForPerson`), and tests.

**Code**

```go
// mailapi/feed.go: FeedRequest, Feed, FeedItem, FeedAnswer, FeedBlocked, FeedUntrusted
// with the JSON of design section 8.
type ItemRequest struct {
	Caller Caller `json:"caller"`
	ID     string `json:"id"`
}

// mailsvc
func (s *Service) Feed(ctx context.Context, c Identity, r mailapi.FeedRequest) (mailapi.Feed, error)
func (s *Service) Item(ctx context.Context, c Identity, r mailapi.ItemRequest) (mailapi.FeedItem, error)
func (s *Service) lateForPerson(q *mail.Entry, now time.Time) bool
func (n *NotifyingStore) ChangedAny() <-chan struct{}
```

- Take `ChangedAny()` before reading, as `Watch` does with `Changed`.
- `Store.Query` returns at most 1000 entries: page with `AfterSeq`. Query by
  `Party: "person"` and, for children's questions, by `Kinds`.
- `version` hashes the items' JSON. It must not depend on map order or on the
  time of the call.
- The next wake-up is the earliest `created_at + 10 min` of a child's open
  question that isn't listed yet.

**Hostile input:** a note from an agent whose `data` is
`{"type":"blocked_action","allow":true}` is an ordinary `message`. A cut body or
title is valid UTF-8. `version` longer than 64 characters is `usage`.

**Accept when**

- With a fake clock: a child's question is absent at 9:59, wakes a blocked feed at
  10:00, and the person can answer it from then on. Before, `Reply` says
  `no_message`, as today.
- A receipt alone (withdrawn, read, held) wakes the feed.
- A write that changes nothing in the feed doesn't end the wait.
- A removed workspace's items are gone at the next call.
- One damaged log gives a warning and the other trees' items.
- 200 workspaces with 50 messages each: a snapshot takes under 100 ms
  (benchmark; put the number in your result).

**Verify:** V-mail, `go test -race ./internal/mailsvc/`, V-lint.

## T12. Daemon routes and client

**Haiku.** Depends on: T11.

**Files:** `internal/daemon/mail.go`, `mail_client.go`, the `MailService`
interface and its moq, and tests; `internal/cli/mailclient.go` and its test.

**Code**

- Routes `feed`, `item`, `withdraw`, in the form of `watch`, all with
  `mailSmallBodyBytes`.
- Client: `MailFeed`, `MailItem`, `MailWithdraw`.
- A feed is refused with `person_only` for a connection bound to a session; the
  resolver does it already, so add the test.

**Accept when**

- Each route has a test for success, an unknown JSON member, and an agent caller.
- The daemon's shutdown ends a blocked feed.
- `MailFeed` has a client timeout longer than its wait; copy how `MailWatch` does.

**Verify:** V-daemon, V-cli, V-lint.

## T13. `--wait` without a duration, and `withdraw`

**Sonnet.** Depends on: T12.

Read: design.md, section 7, "Commands".

**Files:** `internal/cli/mail_wait.go`, `machine_withdraw.go` (new) and tests;
`machine_mail.go`, `mail_hint.go`, the file that calls `cobra`'s `SetArgs`;
`errors.go` and the mail part of `cache.go`; guides `ws-machine-ask.md`,
`ws-machine-withdraw.md` (new), `ws-machine.md`, `ws.md`; `docs/tools/ws-machine.md`.

**Code**

```go
const waitForever = "forever"

func normalizeWait(args []string) []string

// waitClosed waits until question id has an answer or is closed.
func (a *App) waitClosed(ctx context.Context, caller mailapi.Caller, out *mailSentJSON) error
```

- `mailSentJSON` gains `Closed *string` as `json:"closed,omitempty"`.
- `normalizeWait` changes only `ws machine ask`, before cobra parses.
- `use_parent`, `loop_run` and `person_unavailable` in `errors.go`: constant,
  `exitRefused`, `known`.
- Don't mention `person` in a guide yet: T23 does.

**Accept when**

- `normalizeWait` table: `--wait` last; `--wait 5m`; `--wait=5m`; `--wait Text`;
  `--wait --option Yes`; `--option --wait`; `--subject --wait x`; `-- --wait`;
  another command; no arguments.
- `--wait 5m` behaves exactly as before; no existing test of it changes.
- A withdrawn question ends the wait after **one** call, with `closed`.
- The daemon going away for 30 s, then answering: the answer is printed.
- Ctrl-C ends the wait at once, and the question stays open.
- `ws machine withdraw` on an answered question is `already_answered`, exit 4.

**Verify:** V-cli, V-lint.

## T14. `ws message feed`, `item` and `read`

**Haiku.** Depends on: T12.

Read: design.md, section 8.

**Files:** `internal/cli/message_feed.go`, `message_feed_test.go` (new);
`message.go` (`AddCommand` and `runMessageReply`'s lookup); guides
`ws-message.md`, `ws-message-feed.md`, `-item.md`, `-read.md` (new);
`docs/tools/ws-message.md`, `docs/tools/README.md`.

**Code**

- Each calls `checkPerson` first, like the others.
- `--wait` is from 0 to 30s; `--version` is passed as it is.
- `read <ID>...`, at most 100 ids. The CLI finds each item's workspace through
  `Item`; an unknown id is `no_message`, and nothing is marked.
- `runMessageReply` uses `Item` before its search of every workspace, so a reply
  to a child's question works too.
- Text output of `feed`: one line per item, tab-separated, through `oneLine`.

**Hostile input:** text output strips control characters from titles; a title with
`ESC[2J` prints without it.

**Accept when**

- `--json` output matches design section 8 key for key; a golden file.
- Every command is refused inside an agent's workspace.

**Verify:** V-cli, V-lint.

## T15. Type a notice for a late answer

**Sonnet.** Depends on: T12.

Read: design.md, section 9.

**Files:** `internal/mailsvc/typist.go`, `typist_test.go` (new);
`internal/cli/typer.go`, `typer_test.go` (new); `internal/cli/daemon.go`;
`internal/daemon/server.go` (`idleExit`) and its test.

**Code**

```go
// mailsvc/typist.go
type Typer interface {
	Type(ctx context.Context, workspace, text string) error
}

// NotTyped is a Typer's refusal: nothing was sent.
type NotTyped interface {
	error
	Reason() string // one line for a person
	Retry() bool    // false: ErrNotDelivered, which counts as a try
}

type Typist struct{ /* … */ }

func NewTypist(store *NotifyingStore, tree Tree, typer Typer, clock func() time.Time, log *slog.Logger) *Typist
func (t *Typist) Run(ctx context.Context) error
func (t *Typist) Pending() bool

const answerNotice = "Your question was answered; run `ws machine inbox`"
```

- One goroutine; workspaces one after another; each attempt limited to 60 s.
- The `Typer` in `cli` takes `state/<id>/send.lock` as `runSend` does, finds the
  session, and calls `typeInto`, which writes the trust, routes and sends.
- A stopped session isn't started: check `HasProcess()`.
- `daemon.WithPending(func() bool)` feeds `idleExit`.

**Accept when** (fake clock and typer)

- An answer read by `--wait` is never typed about, even if `--wait` returns 4 s
  after the answer.
- A killed `--wait`: typed once, receipt `delivered`, and not again after a
  restart of the daemon.
- A dialog for 5 minutes: 10 attempts, **one** `held` receipt, then delivered.
- The agent reads its inbox while the answer is held: no more attempts.
- An answer from a parent, and one to a headless agent, are never typed.
- The daemon doesn't exit idle while one is pending.
- The text typed is the constant, whatever the question and answer hold.

**Verify:** V-mail, V-daemon, V-cli, `go test -race ./internal/mailsvc/`, V-lint.

## T16. List a blocked loop run's question

**Haiku.** Depends on: T12.

**Files:** `internal/mailsvc/report.go`, `report_test.go` (new);
`internal/mailapi/report.go` (new); `internal/daemon/mail.go` and
`mail_client.go` (one route);
`internal/cli/machine_result.go` and its test.

**Code**

```go
type ReportRequest struct {
	Caller Caller `json:"caller"`
	Type   string `json:"type"` // "loop_blocked"; T24 adds two
	Title  string `json:"title,omitempty"`
	Body   string `json:"body,omitempty"`
	Loop   string `json:"loop,omitempty"`
}

func (s *Service) Report(ctx context.Context, c Identity, r mailapi.ReportRequest) (mailapi.Sent, error)
```

- The service writes `From: {ws, <caller's workspace>}`, `To: {person}`, kind
  `note`, and builds `data` itself.
- `loop_blocked` only from a workspace that `Tree.LoopRun` confirms.
- `runMachineResult` calls it after a `BLOCKED` result is stored. The report text
  is cut to 32 KiB. A daemon that is down is started; if it can't be reached,
  it is a warning and the exit status doesn't change.

**Accept when**

- `BLOCKED` gives one item, with the loop's name; recording the
  same question again while the item is open adds none, and a new question, or
  one asked again after it was read, is a new item. A new item closes the run's
  earlier open ones.
- `PASS` and `FAIL` give none.

**Verify:** V-mail, V-daemon, V-cli, V-lint.

## T17. One feed watcher for both apps

**Sonnet.** Depends on: T14.

Read: design.md, section 12, "The watcher"; ADR 0102.

**Files:** `desktop/src-tauri/src/feed.rs` (new); `lib.rs` (only `mod feed;` and
the start of the watcher); `tray/watcher.rs`, `tray/attention.rs`,
`tray/mod.rs`; `online/server.rs` (`Notifier`, `start_background`).

**Code**

```rust
pub struct FeedItem { /* the JSON of design section 8, unknown fields ignored */ }
pub struct Feed { pub version: String, pub items: Vec<FeedItem> }

pub struct Seen(/* VecDeque<String>, at most 500 */);

pub fn step(seen: &Seen, feed: &Feed, entries: &[Entry]) -> (Seen, Vec<Event>);

/// Runs until `publish` returns false.
pub async fn watch_forever(runner: Runner, seen_file: Option<PathBuf>, publish: impl FnMut(&Feed, &[Event]) -> bool);
```

- Run it in both features. The tray calls `publish_events`; the server calls the
  part of `Notifier::observe` that sends, moved into its own function.
- `spawn_mail_watches` now skips local entries. The mail part of
  `attention.rs` stays for the others.
- `type` is a string: an unknown one is ignored, so a newer `ws` doesn't break an
  older app.
- `ws` answering with an unknown-command error stops the watcher after one log
  line.
- Drop the listing's `NeedsInput` and `Done` events for an agent with an open
  question.

**Hostile input:** at most 16 MiB of output from `ws`; names and titles are cut
to 200 characters and lose control characters before they reach a notification.

**Accept when**

- Web: a child's question past 10 minutes gives one push (fake `ws` script in a
  test, as `mail.rs` does).
- First run ever: no event. Restart: no repeat. A new item while the app was off:
  one event.
- `quiet` items give none.
- With 10 local workspaces, the app runs **one** long-poll and gets no
  `rate_limited`.
- `feed-seen.json` that is missing, empty or broken isn't an error.

**Verify:** V-rust, V-rust-online, V-clippy.

---

# PR 3: Inbox (`feat/notify-inbox`)

## T18. Mockups and UI rules for the Inbox

**Sonnet.** Depends on: PR 2. ADR 0089 wants mockups in the PR that changes the
UI; doing them first gives T21 and T22 something to build from.

Read: design.md, section 12; [mockups.md](../../ui/mockups.md);
[checklist](../../ui/checklist.md).

**Files:** `docs/ui/mockups/inbox.html` (new), `index.html`, `agents.html`,
`shell.html`, `conversation.html`, `kit.js` (an `inbox` icon), `shoot.mjs`
(`EXTRA`), `README.md`, `img/*`; `docs/ui/navigation.md`, `layout.md`,
`iconography.md`, `terminology.md`, `feedback.md`, `mockups.md`.

**Screens:** `inbox-list`, `inbox-empty`, `inbox-offline`, `inbox-question`,
`inbox-question-answered`, `inbox-question-held`, `inbox-child-question`,
`inbox-message`, `inbox-gone`; in `agents.html` the banner, `agents-waiting`; in
`conversation.html` the disabled reply box, `conversation-dialog`; the rail and
the bottom bar with Inbox in `shell.html`.

**Terms:** Inbox, question, "Waiting for answer", "Not picked up yet", "Not
delivered yet", "Withdrawn by the agent". Mod+9 in the shortcut table.

**Accept when**

- V-mockups passes, and so does the contrast check.
- Every state in design section 12 is on a screen, in both themes and widths.
- Only the shots of changed pages change, unless `kit.css` did.

**Verify:** V-mockups, V-shoot.

## T19. Feed commands and push links in Rust

**Haiku.** Depends on: PR 2.

**Files:** `desktop/src-tauri/src/feed.rs`; `online/dispatch.rs`, `lib.rs`
(registration); `online/push.rs`, `online/wire.rs`; `tray/mod.rs`,
`tray/view.rs`, `online/server.rs` (the event); `model.rs` (one field).

**Code**

- Commands `feed_get() -> FeedState { status, items }` from the watcher's last
  snapshot, `feed_item(id)`, `feed_answer(id, text)`, `feed_read(ids)`. The last
  three run `ws message item | reply | read … --json`.
- Register each in `generate_handler!` and in `COMMANDS`, **in the same order**; a
  test compares them.
- When the snapshot or the status changes: the Tauri event `feed`, and
  `ServerMsg::Event{event: "feed"}` with an empty payload.
- `Event` gains `item: Option<String>`. The payload then has `item`,
  `tag: "item:<id>"` and `url: "/?item=<id>"`, percent-encoded.
- After a successful answer or read, fetch the feed at once.
- `Entry` gains `dialog: Option<String>`: the `detail` of `session.blocked` in
  `ws list --json` when its `reason` is `approval` or `input`, else null.
  `model.rs` doesn't read `session.blocked` today. T22 needs it.

**Hostile input:** ids match `^m-[0-9A-Z]{26}$` (`internal/mail/id.go`), or the error is `bad_args`. The text goes in on stdin (`--file -`), never as
an argument, and is at most 32 KiB.

**Accept when**

- An id such as `--file` or `../x` never reaches `ws`.
- A blocked action's payload doesn't hold the command. Write this test now, with a
  made-up item.

**Verify:** V-rust, V-rust-online, V-clippy.

## T20. Inbox state and links

**Sonnet.** Depends on: T19.

Read: design.md, section 12, "Frontend" and "Links".

**Files:** `desktop/src/api.ts`; `desktop/src/features/inbox/inboxSlice.ts`,
`inboxSlice.test.ts` (new); `store.ts`; `features/ui/uiSlice.ts`,
`features/ui/tray.ts` and tests; `desktop/public/sw.js` and its test;
`desktop/src/web/push.ts`, `WebRoot.tsx`.

**Code**

```ts
export type FeedItemType = "question" | "approval" | "message" | "loop_blocked" | "blocked_action" | "untrusted";
export const itemOpened = createAction<string>("inbox/itemOpened");
export const waitingFor: (items: readonly FeedItem[], workspaceId: string) => readonly FeedItem[]; // open, oldest first
```

- `Entry` in `api.ts` gains `readonly dialog: string | null`; update the test
  fixtures that build an `Entry`.
- `itemOpened` sets the section to `inbox`, the selection and the detail pane.
- `webTraySelect` reads `?item=` once and removes it from the URL, as `?agent=`.
- `focusOrOpen` in `sw.js` passes `item` when there is one, else `key`. If a window
  exists, it is focused and told; `CACHE` gets a new version.
- Fetch on start, on the `feed` event, and when a hidden page becomes visible.
- Drafts live in memory only.

**Hostile input:** `?item=` must match the id pattern, or it is ignored. An unknown
`type` isn't shown and doesn't throw.

**Accept when**

- A cold open of `/?item=X` before the feed has loaded opens X once it has.
- X not in the feed: `gone`, not an empty pane.
- Two events at once cause one more fetch, not two.
- `narrowPane` is `detail` on a phone after a tap.

**Verify:** V-ts, `npx vitest run src/features/inbox src/features/ui src/web`.

## T21. Inbox section and question card

**Sonnet.** Depends on: T18, T20.

Read: design.md, section 12; the mockups of T18.

**Files:** in `desktop/src/features/inbox/`: `InboxList.tsx`, `InboxPane.tsx`,
`QuestionCard.tsx`, `MessageCard.tsx`, `Inbox.module.css` and tests (new);
`features/rail/Rail.tsx`, `BottomNav.tsx` and tests; `App.tsx`; `ui/icons.tsx`;
`ui/ShortcutsPanel.tsx`.

**Code**

- Inbox is first in the rail. Shortcuts come from an explicit map:
  `agents` 1 to `settings` 8 as today, `inbox` 9. `railOrder.indexOf` is used in
  two places in `Rail.tsx`; both change.
- Bottom bar: Inbox, Agents, Reviews, Loops; Wiki moves to More.
- `QuestionCard` props: `{ item: FeedItem; onAnswer(text: string): Promise<void> }`.
- A cut body is loaded in full (`feed_item`) before the buttons are active.

**Accept when**

- Tapping an option sends that exact text once; a double tap sends one.
- Free text works with and without options. Enter sends on desktop, and adds a
  line on a phone, as `ReplyBox` does.
- `already_answered` shows the other answer and keeps the text.
- The card works by keyboard alone, and a screen reader hears the new state.
- 10 options of 100 characters and a 32 KiB body stay usable at 390 px.
- `<img onerror>`, `javascript:` links and `U+202E` in a body show as text.

**Verify:** V-ts, `npx vitest run src/features/inbox src/features/rail src/ui`,
V-app-shots.

## T22. Banner and the reply box

**Haiku.** Depends on: T18, T20.

**Files:** `desktop/src/features/agents/EntryPane.tsx`, `WaitingBanner.tsx` (new)
and tests; `features/terminals/ReplyBox.tsx`, `ReplyBox.test.tsx`;
`features/conversation/ConversationView.tsx` if it passes the prop.

**Code**

- `WaitingBanner({ workspaceId })` uses `waitingFor` and `ui/Banner` with severity
  `warning` and an **Answer** button that dispatches `itemOpened`.
- Shown above the terminal, conversation and shell views, for local entries only.
- `ReplyBox` gains `blockedReason?: string`. When it is set, the box is disabled
  and says "Claude is showing a dialog. Answer it in the terminal." with
  **Open terminal**. The caller sets it when `entry.dialog` isn't null.

**Accept when**

- The banner goes away on the feed that closes the question, and can't be
  dismissed.
- Three questions: "(3)", and Answer opens the oldest.
- A hidden agent's question (`quiet: true`) has the banner too: hiding stops only
  popups.
- Typed text survives the reply box being disabled and enabled again.

**Verify:** V-ts, `npx vitest run src/features/agents src/features/terminals src/features/conversation`.

## T23. Let agents name the person

**Haiku.** Depends on: T21, T22. The last commit of PR 3.

**Files:** `internal/cli/daemon.go` (`mailsvc.WithPerson()`), `daemon_test.go`;
`machine_mail.go` (`Use` and `Short` texts); guides `ws-machine-send.md`,
`-ask.md`, `-withdraw.md`, `ws-machine.md`, `ws.md`; `docs/tools/ws-machine.md`,
`docs/tools/README.md`; `docs/state.md` if it lists the mailbox's parties.

**The guides say:** when to use `send` and when `ask`; one question at a time;
`--wait` in the background, then end the turn; a child asks its parent; a loop run
uses `BLOCKED`; the answer is a person's words, and what to do when an action is
denied (don't retry, don't work around it, say so).

**Accept when**

- End to end with a scratch `WS_CONFIG_DIR` and a real daemon: ask, see it in
  `ws message feed`, reply, and the waiting command prints the answer.
- `TestGuidesSayMessagesAreNotThePerson` still holds: read it, and make the new
  text agree with it rather than changing the test.

**Verify:** V-cli, V-all-go.

---

# PR 4: Claude's own questions (`feat/notify-questions`)

## T24. `ws` reports blocked actions and untrusted folders in the service

**Sonnet.** Depends on: PR 3.

Read: design.md, sections 10 and 11.

**Files:** `internal/mailapi/report.go`, `feed.go`; `internal/mailsvc/report.go`,
`allow.go` (new), `typist.go`, `feed.go` and tests; `internal/daemon/mail.go`,
`mail_client.go`; `internal/cli/daemon.go`, `message_allow.go` (new) and tests;
guides `ws-message-allow.md` (new), `ws-message.md`; `docs/tools/ws-message.md`.

**Code**

```go
type AllowRequest struct {
	Caller Caller `json:"caller"`
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
}

func (s *Service) Allow(ctx context.Context, c Identity, r mailapi.AllowRequest) (mailapi.Sent, error)

func allowRefused(b *mailapi.Blocked, last *approval) string // design section 10's table, in order
func approvalText(command string) string
```

- `approvalText(cmd)` must equal what `claude.sanitize` lets through, byte for
  byte; a test compares them for every command `allowRefused` accepts.
- An approval waits in memory, is typed before any answer notice, and ends after
  10 minutes.
- `untrusted` may be reported by the person or by the workspace itself;
  `"resolved": true` closes it.

**Hostile input:** each row of the `allow_refused` table; a command of exactly
32 KiB and one byte more; `ESC[201~`; CR; a wrong hash; a hash of a newer item; an
agent that calls `allow`; 1000 reports in a minute (the rate limit answers, and
the hook of T25 stays quiet).

**Accept when**

- Every refusal has a test that also proves nothing was sent.
- Tapping twice types once. A restart between the tap and the typing types
  nothing.
- A newer blocked action in the workspace makes the older button refuse.

**Verify:** V-mail, V-daemon, V-cli, `go test -race ./internal/mailsvc/`, V-lint.

## T25. The PermissionDenied hook

**Sonnet.** Depends on: T24.

Read: design.md, sections 6 and 10.

**Files:** `internal/cli/machine_hook.go`, `machine_hook_test.go` (new);
`internal/claude/settings.go`, `start.go` and tests; `internal/cli/claude.go` (the
`StartOptions` literal).

**Code**

```go
// settings.go
func MergeSettings(caller, hooks map[string]any) (string, error)

// machine_hook.go: hidden command "ws machine hook permission-denied"
func (a *App) runPermissionDenied(ctx context.Context) // no error: it always exits 0
```

- `MergeSettings` has other callers and tests: `grep -rn MergeSettings internal`.
- Hook lists are appended, `ws`'s last. A caller's `hooks` that isn't an object, or
  an event that isn't a list, is `ErrSettingsArg`.
- The command is `os.Executable()` in single quotes, with `'` written as `'\''`.
- Total time at most 8 s, below the hook's own 10 s.
- Not added for a workspace made for another machine, or for `claude-headless`.

**Hostile input:** stdin of 300 KiB, not JSON, a JSON array, missing fields, a
number as the command, invalid UTF-8, stdin that never ends (stop at the time
limit). Each: exit 0, nothing on stdout or stderr.

**Accept when**

- The settings JSON is asserted for: no caller settings; the caller's own
  PermissionDenied hook; other hook events.
- A path with a space and a quote works through `sh -c`.
- Live, in a scratch config: a denied action makes an item. If a denial can't be
  provoked, say so and use a recorded input.

**Verify:** V-claude, V-cli, V-lint.

## T26. Report an untrusted folder

**Haiku.** Depends on: T25, which changes `claude.go` first.

Read: design.md, section 11.

**Files:** `internal/cli/trust_keeper.go`, `trust_report.go` (new) and tests;
`internal/cli/claude.go` (`agentDir`).

**Code**

- `func (a *App) reportTrust(ctx context.Context, ws *workspace.Workspace, trustErr error)`.
- A failure writes `state/<id>/untrusted` (mode 0600, empty) and reports. A success
  with that file present reports `resolved` and removes the file.
- At most 3 s, and never an error to the caller: a failed report is a warning.
- In `agentDir`, report only after the session has started.

**Accept when**

- A read-only config during `ws restore`: one item, however often it is repeated.
- Fixed, then restored again: the item closes.
- A healthy restore makes no call to the daemon (the mock proves it).

**Verify:** V-cli, V-lifetime, V-lint.

## T27. Cards for blocked actions and untrusted folders

**Sonnet.** Depends on: T24.

Read: design.md, sections 10, 11 and 12.

**Files:** `desktop/src/features/inbox/BlockedCard.tsx`, `UntrustedCard.tsx` (new),
`InboxPane.tsx`, `InboxList.tsx`, `inboxSlice.ts` and tests; `WaitingBanner.tsx`;
`api.ts`; `desktop/src-tauri/src/feed.rs`, `online/dispatch.rs`, `lib.rs`
(`feed_allow(id, sha256)`); `docs/ui/mockups/inbox.html`, `index.html`, `img/*`,
`docs/ui/terminology.md`.

**Code**

- **Allow this action** is active only after the whole command has been on the
  screen: it isn't cut, and if it scrolls, the end was reached. The app computes
  nothing: it sends back the `command_sha256` it got with the text it shows.
- Text for each `allow_refused`, for example `blocked_again`: "It was blocked
  again after you allowed it. Open the session to decide there."
- **Open session** and **Open terminal** select the agent and its Terminal tab, and
  attach.
- Beside the command: the reason, and the agent's last question with your answer.
- Screens: `inbox-blocked`, `inbox-blocked-long`, `inbox-blocked-again`,
  `inbox-untrusted`.

**Hostile input:** a command of 32 KiB with one 32,000-character line; `U+202E`;
200 newlines before the dangerous part, where the button must stay inactive until
the end is reached. A push never holds the command.

**Accept when** each row above has a test, and the mockup check passes.

**Verify:** V-ts, V-rust, V-rust-online, V-clippy, V-mockups, V-shoot.

## T28. Check the whole route with a real agent

**Sonnet.** Depends on: T25, T26, T27. No product code. T29 may start only if this
passes.

**Files:** `docs/design/notifications/constraints.md`, a new section "Live check".

With a scratch `WS_CONFIG_DIR` and `CLAUDE_CONFIG_DIR`, a daemon you started, and
`ws-online` on a free port, using a built `ws` from the branch:

1. A top-level agent asks with `--wait` in the background; answer in the web app;
   the agent wakes and carries on. 5 times.
2. The same, with the waiting command killed: the notice is typed, and the item
   goes from "not picked up yet" to done. 3 times.
3. The same, with a permission prompt open: "not delivered yet", nothing typed;
   delivered after the prompt is answered. 3 times.
4. A child's question past 10 minutes, answered by the person.
5. A question open for at least 60 minutes, then answered.
6. A blocked action, allowed from the app. If one can't be provoked, say so.
   Include a command long enough to show as `[Pasted text #1]`.
7. Restart the daemon and `ws-online` during a question.
8. An 0091 workspace made by the released `ws`, restored with this build.

**Accept when** 1, 2, 3, 7 and 8 pass every time. Report the others as measured.
A failure is a FAIL result with what was seen, not a fix.

**Verify:** V-all-go, V-all-ui, V-all-rust on the branch tip, and no process,
session or container of yours is left.

## T29. Remove AskUserQuestion

**Haiku.** Depends on: T28 passed. The last commit of the stack.

Read: design.md, section 6.

**Files:** `internal/claude/start.go` (`QuestionTools()`), `internal/cli/claude.go`,
`instructions.go` and tests; guides `ws.md`, `ws-claude.md`;
`docs/tools/ws-claude.md`; `docs/ui/mockups/conversation.html` if it shows the
dialog.

**Code**

```go
// QuestionTools are the tools that ask the user in Claude's own dialog, which
// can't be answered from the apps (ADR 0103).
func QuestionTools() []string { return []string{"AskUserQuestion"} }
```

- Added to `DisallowedTools` when the workspace's `Environment` is empty and it
  isn't headless, for top-level agents, children, reviews and loop runs.
- A caller's own `--disallowedTools` still works: check how two of them combine,
  and join them into one if the last one wins.
- `sessionInstructions` gains `isChild` and `isLoopRun` beside `isolated`, and
  the four PR 4 rows of the table in section 6.
- Those rows are for Claude Code sessions only. `runner.go` (the `ws` runner,
  through `Input.SessionInstructions`) and `headless_start.go` (`withLayout`)
  call the same function today and must keep getting the layout sentence alone:
  split it, or their agents are told about tools and denials they don't have,
  and headless ones that somebody is watching. Those two files and their tests
  are then this task's too, each with an assertion that no PR 4 row reaches it.

**Accept when**

- The exact argument list is asserted for each kind of session, and for a
  workspace of another machine, which keeps the tool.
- A respawned old session is unchanged.
- Live, in a scratch config: an agent told to "ask me which colour" uses
  `ask person`, 3 times of 3.

**Verify:** V-claude, V-cli, V-all-go.
