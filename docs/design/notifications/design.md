# Notifications, phase 1: design

How the approved [spec](spec.md) is built. The decisions are in ADRs
[0100](../../adrs/0100-single-repo-in-a-subfolder.md),
[0101](../../adrs/0101-trust-every-workspace.md),
[0102](../../adrs/0102-person-mailbox-and-inbox.md) and
[0103](../../adrs/0103-claude-questions-through-ws.md). The work is split in
[tasks.md](tasks.md); what was proven to run is in
[constraints.md](constraints.md).

**[T1]** marks a point that depends on a live check of Claude Code. Task T1
makes those checks first.

Trust and typing were since tested on Claude Code 2.1.358 (Linux, a fake model
server, `default` and `plan` mode, `ws`'s own code imitated). Sections 4 and 5
hold the results.

**Decision 13 is settled:** the repo of a new one-repo workspace is a plain
subfolder and the session starts above it, with no `--add-dir` and no symlinks.
What Claude Code then doesn't load is a shortcoming
([ADR 0100](../../adrs/0100-single-repo-in-a-subfolder.md#accepted-shortcoming),
[issue 203](https://github.com/bobcob7/workspaces/issues/203)).

## Status

Phase 1 is built: PRs #202 and #204 to #208, released as `ws` 0.12.0 on
2026-12-25. Phases 2 to 4 of the [spec](spec.md#implementation) aren't built.
This page is the design it was built from; where it differs from the code, the
code and the [tool pages](../../tools/README.md) are right.

Not verified at release, or known to be missing:

- No real phone, Mac or push notification has been tried
  ([live check](constraints.md#live-check)).
- Blocked-action items haven't been tried with a real model or a real auto mode
  reviewer: the live check used real Claude Code with a fake model and a
  scripted reviewer, so whether a real reviewer accepts the approval is
  unknown.
- The "folder not trusted" item hasn't been tried live. A folder of an agent
  spawned by another agent that `ws` can't trust gives a warning only.
- No real model has been seen following the instruction to ask with
  `ws machine ask`.
- A new one-repo workspace doesn't load the repo's settings, hooks or
  `.mcp.json` ([issue 203](https://github.com/bobcob7/workspaces/issues/203)).
- `WS_ONLINE_USERNAME` is still passed to agents; only the two password
  variables are removed.

## Contents

1. [What contradicts or bends the spec](#1-what-contradicts-or-bends-the-spec)
2. [The pull requests](#2-the-pull-requests)
3. [Workspace layout](#3-workspace-layout)
4. [Trust](#4-trust)
5. [Safe typing](#5-safe-typing)
6. [Starting Claude](#6-starting-claude)
7. [Messages to the person](#7-messages-to-the-person)
8. [The feed](#8-the-feed)
9. [Getting the answer to the agent](#9-getting-the-answer-to-the-agent)
10. [Blocked actions](#10-blocked-actions)
11. [Folder not trusted](#11-folder-not-trusted)
12. [The apps](#12-the-apps)
13. [The web password](#13-the-web-password)
14. [Failure cases](#14-failure-cases)

## 1. What contradicts or bends the spec

**The code contradicts decision 13 in one place.** ADR 0091 recognises an old
workspace, whose session runs inside the repo, by its data: one repo whose path
isn't `"."`. A new workspace with its repo in a subfolder has the same data, so
`ws` would look for its session in the wrong folder and trust the wrong folder.
The record gets a new key to tell them apart ([section 3](#3-workspace-layout)).

Where the spec left room, this design chose:

| # | Spec | Chosen here |
|---|---|---|
| 1 | `--wait` with no value | Today `--wait` needs a duration. Both forms work: `--wait` waits until the question closes, `--wait 5m` as before |
| 2 | A child "asks its parent" | `ask person` from a child is refused with `use_parent`, and the message gives the command to run. It isn't redirected silently |
| 3 | "After 10 minutes" | Applies to a question to any ancestor on this machine. The person's answer and the parent's race; the first one wins |
| 4 | "On another machine: phase 3" | A workspace made for another machine is refused with `person_unavailable`, and keeps AskUserQuestion |
| 5 | A loop run "ends as blocked with its question listed" | The question is the report of `ws machine result BLOCKED`. It is an item that closes when read, or when the run asks a different question |
| 6 | "The exact command" | **Allow this action** is offered only for a Bash command the app can show whole. For another tool, a command over 32 KiB, one with hidden characters, or one from a subagent, only **Open session** |
| 7 | "If it is blocked again" | The same command blocked in the same workspace after an approval |
| 8 | "Holds the message, tries again" | An answer notice is retried until Claude records it, at most 3 times if Claude doesn't. An approval is retried for 10 minutes, then offered again, because it says "just blocked" |
| 9 | "If ws cannot write the trust setting" at creation | If Claude Code then refuses to start, the workspace is removed, as today, and the caller gets the error. No item can point to it. If the session does start, there is an item |
| 10 | Popups for `send person` | They follow the "finished" notification setting. Questions, blocked actions and untrusted folders follow "needs input" |
| 11 | "ws never types into a dialog" | Also covers the app's reply box, which types into the terminal: it is disabled while Claude shows a dialog |
| 12 | Password removal | Moved into the first PR. It is independent, and safer early |

## 2. The pull requests

Merge in this order. Each is squash-merged, then the next branch is rebased
with `git rebase --onto origin/main <old tip of the base>`.

| PR | Branch | After it merges |
|---|---|---|
| 1. Safe start and typing | `feat/notify` | `ws` never types into a dialog, trusts every workspace, and no longer hands agents the web password. Nothing new to see in the apps. Includes these documents |
| 1b. Repo in a subfolder | `feat/notify-layout` | A new one-repo workspace holds its repo in a subfolder, its session starts above it and is told where the repo is, and `ws`'s runner, prompts and guides agree (T5 to T8) |
| 2. The person's mailbox | `feat/notify-mailbox` | The whole back end: the feed, `withdraw`, the 10-minute rule, late answers. The web app alerts on mailbox messages as the desktop app does, and the four-workspace limit is gone. `person` as a target is still refused, with `person_unavailable` |
| 3. Inbox | `feat/notify-inbox` | Inbox, question card, banner; a tap opens the exact question. The last commit lets agents name `person` |
| 4. Claude's own questions | `feat/notify-questions` | Blocked actions and untrusted folders are items; last commit: AskUserQuestion is removed |

Nothing half works in between. The Conversation tab reads mail only for
headless and `ws` runner agents, so before PR 3 a question from a background
Claude agent would alert and then have no place to be answered. That is why
`person` is switched on by the last commit of PR 3: one option,
`mailsvc.WithPerson()`, passed in `internal/cli/daemon.go`, and the guides with
it. `withdraw` and `--wait` without a duration work from PR 2, for questions to a
parent. No agent is *told* to use `ask person` before PR 4.

## 3. Workspace layout

New one-repo workspace `fix-login-d8efb24f` of `github.com/bobcob7/buff-bear`:

```
workspaces/fix-login-d8efb24f/          session starts here; plain folder
├── buff-bear/                          the clone
├── .ws-artifacts/  .ws-context/  …     as today
```

```toml
version = 5
id = "fix-login-d8efb24f"
path = "/data/ws/workspaces/fix-login-d8efb24f"
session_dir = "."
[[repos]]
path = "buff-bear"
```

| Record | Session directory | `TrustDir()` | `LegacySubdir()` |
|---|---|---|---|
| One repo, path `"."` (ADR 0091) | workspace | workspace | `""` |
| One repo, path `x`, no `session_dir` (ADR 0028) | `workspace/x` | `workspace/x` | `x` |
| One repo, path `x`, `session_dir = "."` (new) | workspace | workspace | `""` |
| No repo, or several | workspace | workspace | `""` |

- `SessionDir` other than `""` or `"."` is a parse error. So is `"."` in a
  record that doesn't have exactly one repo.
- `writeRecord` checks `SessionDir` before `Environment`, `Parent` and `Hidden`,
  so the version is 5. Hiding, renaming or re-parenting rewrites the record and
  must keep the key.
- `Workspace.OneRepoDir()` returns the absolute path of the only repo when it is
  in a subfolder of a new-layout workspace, else `""`. The instruction
  ([section 6](#6-starting-claude)) and the `ws` runner use it.

What assumed that the working directory is the repo:

| Place | Change |
|---|---|
| `internal/runner` (`LoadInstructions`, `mcp.LoadDefs`) | Read from `Input.ProjectDir` when set, else as today |
| `internal/review/task.md` | "checked out in `{{.Dir}}`" |
| `internal/machine/role/roles/implementer.md` | "in this repo" becomes "`cd` into the repo folder first" |
| `internal/cli/list.go` | None: it already prints a repo's path or name |
| `machine_publish`, `machine_wiki`, `wiki/hub`, `review` | None: they join `ws.Path` and `repo.Path` |
| Guides `ws.md`, `ws-claude.md` and `docs/tools/ws-claude.md` | New text |

## 4. Trust

`Client.Trust(ctx, dir, root, record)` keeps its arguments, but `root` changes
meaning: it is the folder `dir` must be inside, not one whose trust is checked.

1. Resolve symlinks in both. If `dir` isn't strictly below `root`, or any
   part of it below `root` is a symlink, return `ErrNotWorkspace` and write nothing.
2. Take Claude Code's lock and read the config. A missing file is an empty
   config. Malformed JSON is an error, and the file isn't touched.
3. Already `true`: return.
4. Call `record`, then write through a temp file and a rename, as today. A new
   file has mode 0600.

`Client.Trusted(dir) (bool, error)` reads without the lock: true only when `dir`
itself has the entry. A trusted folder above it doesn't count.

`SeedOverlay` keeps only the entries it keeps today. The overlay's own config is
written by the `Trust` call that follows.

**Tested.** The entry on the session's folder is enough while the folder above
is untrusted, in the new layout and in the old one (the folder is the repo). An
entry written while Claude's background service runs takes effect at once.

**`ws` must not rely on the workspaces folder's trust.** With only that entry,
a new-layout session started (7 of 7), but an old-layout one, inside a git repo,
was refused (8 of 8). `ws` writes the session folder's own entry every time.

Removing the entry doesn't stop a running session, and Claude Code doesn't
restore it: after a stop, `respawn` exits 1. Writing before every restart covers
this.

## 5. Safe typing

`Client.Send` keeps its signature. It types only when Claude Code says the
session is idle or busy, with no `waitingFor`, **and** the screen shows an empty
input box. Anything missing or unknown fails, and the message is held.

```
1. list sessions again          gone -> ErrNoSession; waitingFor set -> ErrDialogOpen
2. Trusted(session folder)      false                       -> ErrUntrusted
3. attach from the config folder, never the session's folder
4. wait up to 10 s for both     time is up                  -> ErrDialogOpen
     status "idle" or "busy" and no waitingFor (claude agents --json)
     an empty input box, for 500 ms
5. paste the message (always as a bracketed paste, no Enter)
6. wait up to 2 s for the box to hold the message           -> ErrDialogOpen
7. list sessions again          status unknown, or waitingFor set -> ErrDialogOpen
   and look at the box again    it no longer holds the message -> ErrDialogOpen
8. Enter
9. wait up to 15 s for the transcript to record it          -> ErrNotDelivered
```

A message with nothing left to type once cleaned is `ErrBlankMessage`, before
step 1. If `claude attach` exits during steps 4 to 7, `Send` stops at once with
`ErrAttachExited`: it isn't a dialog. A failure after step 5 and before step 8
says the text may be left in the input box.

`Send` only reads the trust. Its callers write it first: `ws send` and
`agent.send` through one helper in `cli`, `typeInto`, the daemon's `Typer`
through `typeWith`, and `ws continue` through `lifetime`.

On any error the terminal is hung up. No key is sent to "clean up", not Esc and
not Ctrl-U: it would go to whatever is on the screen.

Today `Send` types after 10 s whatever is on the screen. **That fallback is
removed**: when the time is up, nothing is typed. A stopped session is woken by
the attach, so only step 4 can require a status of it.

```go
// DialogError is ErrDialogOpen with what was seen.
type DialogError struct {
	Waiting string // waitingFor, or what else was wrong
	Pasted  bool   // the text was pasted, and may be left in the box
}

func (e *DialogError) Is(target error) bool { return target == ErrDialogOpen }
```

A busy session is typed into: Claude Code queues the message, and refusing it
would break `ws send` and the app's reply box while an agent works.

**Only ever a prompt.** Before the paste the message is cleaned: line breaks
become LF, the control and invisible characters Claude Code would drop are
removed, and it is composed (NFC), so that the box and the transcript hold what
was sent. Then, if what a reader would see starts with `!` or `/`, or is only an
exit word (`exit`, `quit`, `:q`, `:q!`, `:wq`, `:wq!`), it is prefixed with
`> `. So a slash command sent by `ws send` or the app's reply box arrives as
quoted text and doesn't run.

**Why both checks.** The status alone says `idle` for a person's half-typed
draft, for `!` shell mode (where typed text runs as a command), and often while
the screen still shows "Session is starting". The screen alone can't be trusted:
every dialog captured draws a `❯`. At a permission or plan prompt the box even
shows pasted text, which is why step 7 asks again.

**The screen.** Operating system commands, such as the window title, are
dropped first: `x/vt` 0.1.2 ends one at the byte `0x9C` inside `✳` and draws the
rest of the title into the input box. What `claude attach` draws then goes through
`vt.NewEmulator(ptyCols, ptyRows)`. The emulator answers terminal queries, such
as the cursor position, through its own `Read`; those answers must be drained,
and they are not sent to Claude, as today. A test proves a query doesn't block.

`classifyScreen` takes the screen's lines, with dim text blanked, and the
cursor's row, and returns
`screenReady`, `screenTyped` or `screenOther`:

- The block that holds the cursor starts with `❯` and lies between two
  full-width rules of `─`. The rule above may end in the session's title, as in
  `──── ok ─`.
- `screenReady` if that box has only the glyph, or only dim placeholder text.
- `screenTyped` if the box isn't empty.
- Everything else, including an empty screen, is `screenOther`. A starting
  session draws its rules and `❯` dim, so it is one.

Dialog hints are lower case (`esc to cancel`). A signed-out session shows an
empty box with a dim placeholder, so it reads as ready.

**Windows.** Claude Code hides the terminal's cursor and then puts it in the
box. ConPTY doesn't pass on where a hidden cursor was put: it is left where the
last draw ended, on the footer (seen with 2.1.358 on `windows-latest`). So on
Windows "the block that holds the cursor" is the block that holds the cursor
Claude Code draws, a cell in reverse video, and the terminal's is ignored; a box
with no such cell is `screenOther`. The bracketed paste itself reaches
`claude.exe` whole, because it reads its console as VT input. A program that
leaves the console in its default mode gets the paste without its markers.

The rule was tried with a prototype in another emulator. **[T1]** records real
screens into `internal/claude/testdata/screens/<name>.raw`, and the test runs
`classify` on each. If a recorded screen disagrees with the rule, stop and say
so: don't loosen it.

If the box already holds text the user left there, `ws` doesn't type
(`DialogError{Waiting: "unsent text in the box"}`). Today it would append to it
and send both.

**Long pastes.** A paste of more than 800 characters, or with more than two
line breaks, shows in the box as a placeholder and is recorded in the transcript
inside `<pasted_content>` (2.1.358; recorded in
[testdata/screens](../../../internal/claude/testdata/screens/README.md)). So:

- Step 6 accepts the box holding the message (white space ignored), or nothing
  but one paste placeholder whose count is the message's line breaks:
  `[Pasted text #1]` with none, `[Pasted text #2 +1 line]` with one and
  `[Pasted text #2 +30 lines]` with 30. The box was empty before the paste.
- A placeholder left in the box is unsent text, on a later attach too, so a
  second send pastes nothing over it.
- `Recorded` also accepts an entry, typed or queued, that is exactly the message
  inside `<pasted_content id="877f">\n…\n</pasted_content id="877f">`. A
  `<pasted_content` in the message is stored there as `<\pasted_content`.
  Without this a delivered message is reported as `ErrNotDelivered` and typed
  again.

**The race that remains.** Nothing makes step 7 and Enter one action.

- A dialog the agent raises between them was not answered by the Enter (Bash,
  Write, AskUserQuestion and elicitation, 12 of 12). When the Bash or question
  dialog was then answered, the message had been queued and reached the model
  (6 of 6). **This is undocumented**, so `ws` has tests for it that run the real
  `claude`.
- A second attached client that opens a panel or `!` mode, or types, in that
  window is not covered. This interleaving was not tested.
- A dialog that opens between step 4 and the paste gets the paste. No dialog
  acted on a paste alone (42 of 42), but `ws`'s text may stay in the box. Later
  sends then see unsent text and hold until the person sends or clears it.

**What callers do with `ErrDialogOpen`:**

| Caller | Does |
|---|---|
| `ws send`, `agent.send` on an environment | Error `session_dialog_open`, exit 1: "Claude isn't at an empty prompt (permission prompt); nothing was sent. Open the session, or try again". After the paste: "…; the message wasn't sent, but the text may be left in the input box. Open the session and send or clear it" |
| `ws continue` | The item fails with `session_dialog_open`, and the command exits 1. It isn't counted as a try, and the next run tries again |
| The daemon's answer notice and approval | Held and retried ([section 9](#9-getting-the-answer-to-the-agent)) |

## 6. Starting Claude

Claude starts in the workspace directory. With one repo, the repo is the plain
folder `<workspace>/<name>`. `ws` passes **no `--add-dir`** and makes no
symlink, so the repo needs no trust entry: the workspace directory's own entry
([section 4](#4-trust)) is the only one.

**What loads from the repo.** A tester measured this with no `--add-dir`
(Claude Code 2.1.358, a fake model server):

| From `<workspace>/<name>` | Loaded |
|---|---|
| `CLAUDE.md` and its imports, `.claude/CLAUDE.md`, rules, `CLAUDE.local.md` | once the agent reads or writes a file in the repo (`Read`, `Write` and `cat` in Bash, 3 of 3 each) |
| skills | only after `Read` or `Write` of a file in the repo |
| settings (deny rules included), `env`, hooks, `.mcp.json`, slash commands, agents | never |

The "never" row is accepted
([issue 203](https://github.com/bobcob7/workspaces/issues/203)). Phase 1 shows
no notice about it.

So the agent has to be told where its repo is: the working directory isn't a git
checkout, and nothing from the repo is in its context at start. `ws` says so in
an appended system prompt. `claude.StartOptions` gains:

```go
Instructions string         // --append-system-prompt=<text>
Hooks        map[string]any // PR 4: the "hooks" object merged into --settings
```

- With no text of the caller's, one token, `--append-system-prompt=<text>`;
  else a file (second bullet). T1 checked that Claude accepts the
  `=` form, that the prompt after it arrives whole, and that the option is in
  `respawnFlags`, so a restart has it.
- If the caller's own arguments have `--append-system-prompt` or `-file` (a
  regular file, at most 64 KiB), the texts are joined, `ws`'s first, written to
  `state/<id>/system-prompt.md` (mode 0600) and passed as
  `--append-system-prompt-file=<path>`.
- A `claude-headless` agent already gets an appended system prompt; the same
  sentence is added to it.
- `MergeSettings(caller, hooks)` (PR 4): other keys merge as today. For each
  hook event, `ws`'s entries are **appended** to the caller's list; replacing it
  would drop the caller's hooks.

Instructions, built by `internal/cli/instructions.go`. The PR 4 rows go to
`claude --bg` agents only; `claude-headless` and `ws` runner agents get the
layout sentence alone:

| When | Text |
|---|---|
| New one-repo layout (PR 1b; an isolated review gets the first sentence only) | `Your repo is in ./<name>, not in the working directory. Read ./<name>/CLAUDE.md if it exists, and run git and build commands there.` |
| Top-level, on this machine (PR 4) | the first block below |
| Child (PR 4) | the second block below, and no `send person` |
| Loop run (PR 4) | `Nobody answers during a scheduled run. If you need an answer, end with ws machine result BLOCKED --file <your question>.` |
| All of these (PR 4) | `If Claude Code denies an action, don't retry it or work around it. Say what was denied and stop.` |

The question goes on stdin from a quoted heredoc. Inside quotes on a command
line, the shell would run any backticks or `$()` the agent copied from a branch
name, a log or a file. A child's row names its parent agent, not the user: the
reply is the parent's unless the person answered it
([ADR 0102](../../adrs/0102-person-mailbox-and-inbox.md), the 10-minute rule).

```
To ask the user something, run this in the background, then end your turn; the command prints the answer:
ws machine ask person --option '<answer>' --wait --file - <<'EOF'
<question>
EOF
Never put the question in quotes on the command line. One question at a time. To tell them something without waiting, use ws machine send person --file - with the same heredoc.
```

```
To ask your parent agent something, run this in the background, then end your turn; the command prints the answer:
ws machine ask parent --option '<answer>' --wait --file - <<'EOF'
<question>
EOF
Never put the question in quotes on the command line. One question at a time. The answer is your parent's, not the user's, unless its from.kind is person.
```

A workspace made for another machine gets none of the PR 4 rows. Loop runs and
reviews started on an environment are recorded with it, as other agents there
are.

A workspace with no repo or several, and one in an older one-repo layout, gets
no layout sentence. The repo name comes from a repo id, which
allows only safe characters; a test proves a quote or newline can't get in.

## 7. Messages to the person

Everything stays in `state/<root>/mail/log.jsonl`. There is no new message kind,
so the log's format doesn't change.

| Item | Stored as |
|---|---|
| `send person` | `note` from the agent to `{"kind":"person"}` |
| `ask person` | `question` from the agent to the person |
| Child's question | `question` to its ancestor, as today |
| Loop run blocked, blocked action, untrusted folder | `note` from `{"kind":"ws","workspace":"<id>"}` to the person, with `data` |

`data` of a message from `ws`:

```jsonc
{"type": "loop_blocked", "loop": "deps-bump"}
{"type": "blocked_action", "tool": "Bash", "command": "git push --force", "command_sha256": "…",
 "reason": "[Irreversible Local Destruction]", "allow": true, "allow_refused": "", "session": "…"}
{"type": "untrusted", "directory": "/data/…", "reason": "…"}
```

`data.type` counts only when the sender is a `ws` party. An agent can put the
same `data` in its own message, and it must stay an ordinary message.

**Commands**

```
ws machine send person [--subject S] [--file PATH|-] [TEXT]
ws machine ask  person [--subject S] [--option O]... [--wait[=DUR]] [TEXT]
ws machine withdraw <ID>
```

`ask` prints the object it prints today, with `closed`: `"withdrawn"`,
`"expired"`, or `null` when the question isn't closed.

`--wait` and pflag: `NoOptDefVal` allows the bare form but then reads
`--wait 5m` as the flag plus an argument, which would break today's form. So
`normalizeWait(args)` rewrites the arguments of `machine ask` before parsing:
`--wait` followed by a valid duration becomes `--wait=<that>`; any other bare
`--wait` becomes `--wait=forever`. It stops at `--` and skips the values of other
flags.

`--wait=forever` calls `Mail.Wait` in a loop of 9 min 30 s:

- An answer: print it, exit 0.
- `closed` set: print it, exit 0, with `timed_out` `false`, as `--wait DUR`
  does too. `Mail.Wait` returns at once for a closed question, so a loop that
  looks only at its own `TimedOut` would spin.
- The daemon is gone: start it again and retry every 5 s for up to 10 minutes,
  then `daemon_unavailable`. The question stays stored.

**Errors**

| Code | HTTP | Exit | When |
|---|---|---|---|
| `use_parent` | 403 | 4 | A child names `person` |
| `loop_run` | 409 | 4 | A loop run asks the person |
| `person_unavailable` | 409 | 4 | The workspace was made for another machine, or another machine started its tree; before PR 3, always |
| `too_many_open` | 429 | as today | A sixth open question |

All three are `exitRefused`, like `not_in_tree`.

**Limits.** `pollSet.acquire(key, limit)`: person 64, agent 4 as today. An
agent's `Mail.Wait` uses its own key `wait:<workspace>` with limit
`mail.MaxOpenAsks`, so waiting on five questions doesn't lock it out of its
inbox.

**Service changes**

- `resolve`: `person` for an agent returns `target{party: person, root: f.root}`
  after the checks above.
- `Tree` gains `Roots() []string`, `LoopRun(id string) bool` and
  `Describe(id string) (WorkspaceInfo, bool)` with `Name`, `Hidden`, `Parent`.
- `Withdraw`: only the sender, only its own open question or approval request.
  It writes a `cancelled` receipt. Answered already: `already_answered`.
- `Receipt` accepts the person, with `Workspace` naming the tree as `Reply`
  does, and only for state `read` on a message to the person.
- `Reply`: the addressee check gets two exceptions, `lateForPerson(q, now)` and a
  child's approval request to an ancestor, which the person may decide at once.
  Such a decision is neither to nor from the ancestor, so a watch of a workspace
  also lists the decisions on approval requests to it.
  Whoever decides, an allow of a request whose input was cut
  (`input_truncated`, over 2 KiB) is refused: an allow runs the whole input.
- Reply and withdraw read the state, then append. Two at once could both pass
  the check, so both run under one lock per root in `mailsvc`.

```go
// lateForPerson reports whether the person may answer q, which an agent asked
// an ancestor on this machine at least personAfter ago and nobody answered.
func (s *Service) lateForPerson(q *mail.Entry, now time.Time) bool

const personAfter = 10 * time.Minute
```

## 8. The feed

`ws message feed [--wait DUR] [--version V] --json`, served by
`POST /v1/mail/feed`. Only the person may call it.

```jsonc
// request
{"caller": {"kind": "person"}, "version": "", "wait_ms": 25000}
// answer
{
  "version": "5f2c…",              // sha256 of items, first 32 hex characters
  "items": [{
    "id": "m-01J…", "workspace": "fix-login-d8efb24f", "workspace_name": "Fix login",
    "parent_name": "",             // the workspace's parent's name, for via child
    "loop": "",                    // the loop's name, for loop_blocked
    "type": "question",            // question | approval | message | loop_blocked | blocked_action | untrusted
    "via": "person",               // or "child": a child's question past 10 minutes
    "title": "Merge now?", "body": "…", "truncated": false,
    "options": ["Yes", "Wait"],
    "quiet": false,                // hidden workspace: listed, no popup
    "open": true,
    "closed": null,                // answered | withdrawn | expired | read | allowed
    "created_at": "…", "closed_at": null,
    "answer": null,                // {"text": "Yes", "at": "…", "by": "person",
                                   //  "delivery": "waiting"|"held"|"notified"|"read", "held_reason": ""}
    "blocked": null,               // {"tool","command","reason","allow","allow_refused",
                                   //  "delivery","held_reason","question","answer"}
    "untrusted": null              // {"directory","reason"}
  }],
  "warnings": []
}
```

- **Items:** every open one, and up to 200 closed in the last 7 days. A question
  isn't open once it is answered; `answer.delivery` then says whether the agent
  has it.
- **`approval`** is an approval request to the person. Nothing sends one today;
  the desktop app already alerts on it, so the feed keeps it. Its card only has
  **Open agent**.
- **Order:** open first, then newest first; ties by id.
- **Title:** the subject, else the first non-empty line of the body, cut at 120
  characters.
- **Body** and `answer.text` are cut at 4 KiB on a character boundary, with
  `truncated: true`. `ws message item <ID> --json` returns one item whole.
- **Size:** past 8 MiB of encoded items, closed ones are left out and open ones
  are cut to their titles; past 12 MiB no more are listed, and a warning says
  how many. The apps refuse more than 16 MiB of output.
- **Workspaces:** an item whose workspace no longer exists is left out. That is
  how removal closes a question.
- **Blocking:** `NotifyingStore` gains `ChangedAny()`, a channel closed at the
  next write to any root. The wait ends at the first of: a change, the wait's
  end, or the next moment a child's question turns 10 minutes old. If the new
  snapshot has the same version, it keeps waiting. `wait_ms` is at most 30000.
- **A tree that can't be read** is skipped with a warning, so one damaged log
  doesn't hide every other item.
- `ws message read <ID>...` marks messages read; that closes `message`,
  `loop_blocked`, `untrusted` and `blocked_action` items.

`answer.delivery`, from the answer's own state:

| State of the answer | `delivery` | The app says |
|---|---|---|
| `queued` | `waiting` | not picked up yet |
| `held` | `held` | not delivered yet, with **Open session** |
| `delivered` | `notified` | not picked up yet |
| `read` | `read` | nothing |

## 9. Getting the answer to the agent

The normal path is `ask --wait`: `Mail.Wait` returns the answer and marks it
read. The `typist`, one goroutine in the daemon, covers the rest.

It looks at each root when that root changes, every 30 s, and at start. An
answer needs a notice when all of these hold:

- it is from the person, to an agent on this machine, in state `queued` or
  `held`;
- it was made at least 5 s ago, and `Awaited(root, question)` is false. The 5 s
  cover the gap between two rounds of `--wait`;
- the workspace's session is a background Claude session. Headless Claude and
  the `ws` runner get their mail from the daemon already.

Then, under `state/<id>/send.lock`, it types exactly:

```
Your question was answered; run `ws machine inbox`
```

| Result | Receipt on the answer | Next |
|---|---|---|
| Typed and recorded | `delivered` | Never typed again |
| `ErrDialogOpen` before the paste, `ErrUntrusted` | `held`, with the reason in `detail` | Again after 30 s |
| `ErrNotDelivered`, or a dialog after the paste | `held`, with the reason | Again after 5 min, 3 times at most |
| No session, or it is stopped | `held`, "the agent is stopped" | Again when it runs; `ws` doesn't start it |

`held` can follow `held` and go to `delivered`; `mail.advances` allows both.
A `held` receipt is written only when the reason changes, or the log would grow
every 30 s.

The typed text never contains the answer or any text from an agent. The daemon
stays up while a notice is pending: `typist.Pending()` joins its idle check.

```go
type Typer interface {
	Type(ctx context.Context, workspace, text string) error // claude.ErrDialogOpen, …
}
```

`cli` implements `Typer` with the lock and `typeWith` (which `typeInto` calls), which writes the trust,
routes the session and calls `claude.Send`. The reasons cross as an interface error with `Reason()` and
`Retry()`; `mailsvc` imports `claude` only to check what `Send` would change in a command.

## 10. Blocked actions

**The hook.** `ws` adds to the settings of every background Claude session on
this machine:

```json
{"hooks": {"PermissionDenied": [{"hooks": [
  {"type": "command", "command": "'/usr/local/bin/ws' machine hook permission-denied", "timeout": 10}]}]}}
```

The path is `os.Executable()`, quoted for `sh`. The command is hidden from the
guides. It reads at most 256 KiB of JSON from stdin, takes the workspace from
`cwd` as other verbs do, and calls `POST /v1/mail/report`. It **always exits 0
and prints nothing**, whatever happens, because Claude Code reads a hook's
output. Errors go to the daemon log if it can be reached.

```jsonc
// Claude Code's input, the fields used
{"session_id": "…", "cwd": "…", "tool_name": "Bash", "tool_use_id": "toolu_…",
 "tool_input": {"command": "git push --force"}, "reason": "[…]", "agent_id": "…"}
// POST /v1/mail/report
{"caller": {"kind": "agent", "workspace": "…"}, "type": "blocked_action",
 "blocked": {"tool", "command", "reason", "session", "tool_use_id", "subagent": false}}
```

The service sets `allow`. `allow_refused` is the first reason that applies:

| `allow_refused` | When |
|---|---|
| `not_bash` | The tool isn't Bash. `command` is then the input as JSON |
| `subagent` | `agent_id` is present: the main session didn't run it |
| `too_long` | Over 32 KiB. The command is cut and marked |
| `hidden_characters` | Anything `Send` would remove or compose, a control character other than newline and tab, a space other than U+0020, or a character that draws nothing (format, private use, unassigned, filler, variation selector, U+2800) |
| `no_reviewer` | The reason starts with "Auto mode could not evaluate" or contains "Classifier unavailable" |
| `blocked_again` | The last approval in this workspace was for the same command, or one for it may have been typed |
| `maybe_sent` | Shown on the item itself once its approval may have been typed |
| `unreadable_record` | `ws` can't read the workspace's session record, so how its agent runs is unknown. A spent item stays `maybe_sent`; one whose approval waits keeps its delivery, with `allow` false |

Two reports with the same `tool_use_id` are one item. At most 20 blocked items
per workspace are open; an older one is closed as `read`.

The item also shows the agent's last question to the person, and the answer.

**Allow.** `ws message allow <ID> --sha256 <hash>` → `POST /v1/mail/allow`. The
service refuses unless the caller is the person, the item is open and `allow` is
true, no newer blocked action exists in that workspace, and the hash equals the
stored one. Then it types:

```
I approve the action that was just blocked. Run it once:
<command>
```

**Not tested:** a long command makes a paste that is recorded as
`<pasted_content>`. The reviewer may not count that as the person's words, and
then the block isn't cleared. T28 checks it.

Before typing, the daemon records on the item (a `held` receipt) that the
approval may have been typed; without that record it types nothing. Then:

- typed: receipt `read` with detail `allowed`, and the item closes as `allowed`;
- refused before anything was typed (a dialog, a stopped or busy session, a
  failure to reach it): `held` with the reason, retried every 30 s for 10
  minutes, then the item offers the button again;
- anything else: the record stays. The item is never offered or typed again,
  across the 10 minutes and a restart, and marking it read keeps the record.

The pending approval is in memory only, so a restarted daemon doesn't type an
old one. A second tap while one is pending does nothing.

An agent could run the hook command itself and so forge an item, or call
`ws message allow` from outside its workspace. Decision 3 accepts this; the
apps show the whole command before the button is active.

## 11. Folder not trusted

`EnsureTrust` and `agentDir` return the write error, as today. The CLI then
also reports it: `POST /v1/mail/report` with `type: "untrusted"`, the directory
and the reason. The reason is `ws`'s own error text, cut to 500 characters.

- One open item per workspace. A repeated failure updates nothing.
- When a later `EnsureTrust` succeeds, the CLI reports `"resolved": true` and the
  item closes. It is sent only if the state file `state/<id>/untrusted` exists,
  which the failure wrote, so a healthy restart makes no extra call.
- If the daemon can't be reached, the warning on stderr is all there is.
- An interrupted write, or a config another process holds locked, is not
  reported. The item's title says `ws` couldn't record trust: Claude Code may
  trust the folder through a parent.

**Open terminal** selects the agent and its Terminal tab, and attaches. The app
attaches from the session's folder, so Claude's dialog appears there.

## 12. The apps

### The watcher (Rust, both apps)

`desktop/src-tauri/src/feed.rs` runs one `ws message feed --wait 25s --version V`
at a time and replaces `spawn_mail_watches` for local agents (agents on other
machines keep their own watch until phase 3). Both the tray and the web server's
`Notifier` start it. After a failure it waits 30 s; the feed shows as offline
meanwhile. The existing `Pace` slows down a call that returns too fast.

`feed::step(seen: &Seen, feed: &Feed) -> (Seen, Vec<Event>)` is pure. It returns
an event for each open item that isn't `quiet` and isn't in `seen`. `Seen` is
kept in `feed-seen.json` in the app's data folder (0600, last 500 ids), so an
item that arrived while the app was off alerts once, and a restart repeats
nothing. **The first run ever** marks everything as seen.

While an agent has an open question, the listing's own "needs input" and "done"
events for it are dropped, or each question would alert twice, unless the
question is quiet or the agent is showing a prompt or dialog. In the same way a
blocked loop run's item stands in for the listing's own alert for that run,
but only the item of this block: one made no earlier than the run's
`loop_run.blocked_at`. An item from an earlier block stands in for nothing, so a
report that failed leaves the listing to alert (which ADR 0057 does once per run
while the app runs).

| Item | Title | Body |
|---|---|---|
| Question | `Fix login asks` | The title |
| Question of a child | `Fix login's child asks` | The title |
| Message | `Fix login` | The title |
| Loop run | `Loop deps-bump is blocked` | The title |
| Blocked action | `Fix login: action blocked` | `Claude Code blocked an action.` The command may hold a secret, so a lock screen never shows it |
| Untrusted | `Fix login: folder not trusted` | `Open the app to see why.` |

More than 3 at once become one summary, as today.

Push payload: `tag` is `item:<id>`, `key` stays the agent's key, `url` is
`/?agent=<key>` in PR 2 and `/?item=<id>` from PR 3, which also adds `item`.

In PR 2 the only items are children's late questions, so a tap that opens the
agent does what the desktop app does today.

### Frontend

`features/inbox/inboxSlice.ts` holds the last feed. `api.feedGet()` reads the
watcher's last snapshot; the event `feed` (Tauri event, or `ServerMsg::Event`)
says that a new one is there. No browser tab starts a `ws` process.

```ts
export interface InboxState {
  readonly items: readonly FeedItem[];
  readonly status: "loading" | "ready" | "offline" | "unsupported"; // unsupported: this ws has no feed
  readonly selected: string | null;
  readonly drafts: Readonly<Record<string, string>>; // free text, by item id
}
```

**Inbox** is a section like the others: a list and a detail pane.

- List groups: `Waiting for you`, then `Earlier`. Badge: the open items that
  aren't `quiet`.
- **Question card:** agent name (a link to the agent), age, the whole body as
  plain text with links, one button per option, a text field and **Send**. An
  option sends at once (decision 1). While sending, all are disabled. Then it
  shows the answer and its delivery.
- `already_answered`, or a question that closes while it is open, shows what
  happened and keeps the typed text.
- **Message:** marked read when it has been shown for 1 s.
- A long body or a long list of options scrolls inside the card; the buttons
  stay visible on a phone.

**Banner** in `EntryPane`, above the terminal and the conversation: "Waiting for
answer", the title on one line, and **Answer**, which opens the item. With
several: "Waiting for answer (3)", and Answer opens the oldest. It can't be
dismissed. Only an open question raises it: a message or another item doesn't.
A blocked action uses "Claude Code blocked an action" and **Review**.

An action whose approval may have reached Claude (`maybe_sent`) is not "Not
delivered yet": `ws` won't type it again. Its card says to check the session
before doing anything and keeps **Dismiss**, its row says "May have run, check
the session", and the banner, when it is the newest, "A blocked action may have
run, check the session".

**Links.** `?item=<id>` on load, and `{type: "select", item}` from the service
worker, dispatch `itemOpened(id)`. An id that isn't in the feed is read by
itself; if `ws` no longer has it the pane says "This item is no longer here",
and another failure offers Retry. It is never an empty pane. An old service worker sends only
`key`, which still opens the agent.

**Navigation.** Rail: Inbox first, Mod+9. Phone: Inbox takes the first slot of
the bottom bar, and Wiki moves to More.

**Text from agents** is rendered as text. Only `http:` and `https:` links are
clickable. In a command, hidden characters show as `U+202E`.

## 13. The web password

`ws-online` reads its config, then removes `WS_ONLINE_PASSWORD` and
`WS_ONLINE_PASSWORD_HASH` from its environment before it starts a thread or a
process. So `main` can't be `#[tokio::main]`; it builds the runtime after that.

`cmd/ws` also unsets both at the start of `main`, for a `ws` started by an older
`ws-online` or by hand.

A Claude background service that is already running keeps its old environment
until `ws restart`. The variables also stay readable in `/proc/1/environ` of the
container for the same user; decision 3 accepts that.

## 14. Failure cases

| What fails | What happens |
|---|---|
| The daemon is down when an agent asks | It is started, as today. If that fails: `daemon_unavailable`, nothing stored |
| The daemon restarts during `--wait` | The command retries for 10 minutes; the question is stored |
| The waiting command is killed | The typist types the notice after the answer |
| The agent never reads the answer | The item says "not picked up yet" |
| Parent and person answer together | The first wins; the other gets `already_answered` |
| The agent withdraws while the person types | The card says "Withdrawn by the agent" and keeps the text |
| The workspace is removed | Its items leave the feed; the card says it is no longer here |
| The app was off | Open items alert once at the next start |
| Two apps are open | Both alert. Answering in one closes the item in the other at the next feed |
| An older `ws` with a newer app | `feed` is an unknown command: Inbox says to update `ws`, and the watcher stops until restart |
| Claude Code redraws its input box | Typing stops with `ErrDialogOpen`; items show "not delivered yet" |
| `ws`'s text is left in the input box | Nothing more is typed until the person sends or clears it; items show "not delivered yet" |
| The model gateway is set only in the shell's environment | Attaching from another folder can stop the session with "No LLM gateway" (6 of 6). `Send` attaches from the config folder, so it can hit this; with the gateway in settings `env` the session woke |
| Push subscription expired | As today |
