# Recorded screens

The raw bytes `claude attach <id>` wrote to a pseudo-terminal of 40 rows by
120 columns. Claude Code 2.1.358, Linux x86_64, 2026-12-24. Feed a file to a
terminal emulator of that size to get the screen
(`github.com/charmbracelet/x/vt` v0.1.2 was used to check them).

## How they were made

- A new `CLAUDE_CONFIG_DIR` per file. `HOME` and the session's folder
  (`$HOME/w`, a plain folder with a trust entry) were in a fresh
  `/var/tmp/t1-*` directory.
- Model turns came from this repo's `cmd/fake-anthropic`, behind a small local
  proxy that wrote the `AskUserQuestion` call (the fake's rules take only
  string tool inputs). The gateway was in the shell and in `settings.json`
  `env`: `ANTHROPIC_BASE_URL`, `ANTHROPIC_AUTH_TOKEN=fake`,
  `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`, `DISABLE_AUTOUPDATER=1`.
- Sessions: `claude --bg --settings '{"worktree":{"bgIsolation":"none"}}'
  --model claude-sonnet-5-6 --permission-mode default -- <prompt>`, then
  `claude attach <id>`. A file holds everything from the start of the attach to
  about 6 s later (8 s for `trust` and `login`), plus what is listed below.

| File | Prompt and keys | `agents --json` status / waitingFor |
|---|---|---|
| `idle.raw` | `hello`, turn finished | idle / none |
| `unsent-text.raw` | `hello`; typed `half typed by a person`, detached, attached again | idle / none |
| `typed-short.raw` | `hello`; bracketed paste of ``Your question was answered; run `ws machine inbox` ``, no Enter | idle / none |
| `typed-multiline.raw` | `hello`; bracketed paste of three lines, no Enter | idle / none |
| `busy.raw` | `hello`, the fake's reply delayed 90 s | busy / none |
| `busy-queued.raw` | as `busy`; pasted the same sentence and Enter. The box shows the dim placeholder `Press up to edit queued messages` | busy / none |
| `permission-bash.raw` | `TOOL:touch made-by-t1` | waiting / `permission prompt` |
| `permission-edit.raw` | the agent reads `notes.txt`, then edits it | waiting / `permission prompt` |
| `ask-user-question.raw` | a one-question `AskUserQuestion` call | waiting / `input needed` |
| `trust.raw` | `hello`, `claude stop`, trust entry removed, attach from the session's folder | none / none (state `stopped`) |
| `login.raw` | `hello` with no gateway, token or onboarding entry. The box shows the dim placeholder `Once fixed, send a message` | idle / none (state `blocked`) |

## Long pastes

Recorded the same day with `--permission-mode default`, after a turn of
`hello`: attach, wait 3 s, bracketed paste, wait 2 s, no Enter. A
`-reattached` file is the next attach after detaching from that one. Several
were recorded in one session, so the numbers after `#` differ. All are
`idle` with no `waitingFor`.

| File | Pasted | The box shows |
|---|---|---|
| `pasted-one-line.raw`, `-reattached` | one line of 802 characters | `[Pasted text #1]` |
| `pasted-second.raw` | one line of 1000 characters, after that one | `[Pasted text #2]` |
| `pasted-one-line-newline.raw`, `-reattached` | one line of 2000 characters and a line break | `[Pasted text #1 +1 line]` |
| `pasted-two-lines.raw` | two lines of 900 characters | `[Pasted text #6 +1 line]` |
| `pasted-many-lines.raw` | 200 short lines | `[Pasted text #7 +199 lines]` |

A paste is shown as typed up to 800 characters and two line breaks; more of
either gives the placeholder. The count is of line breaks.

## Not recorded

`idle-placeholder`: no signed-in, idle session drew a placeholder. Tried: a
session with no prompt; in a git repo with a commit; with nonessential traffic
allowed; and with `CLAUDE_CODE_ENABLE_PROMPT_SUGGESTION=1` after four turns
(no suggestion request reached the fake). The box was empty each time. For a
dim placeholder use `busy-queued.raw` or `login.raw`.

## What differs from the design's screen rules

- The rule above the input box is not only `─`: once the session has a title it
  ends in the title, for example `──── ok ─` (`idle.raw`).
- Dialog hints are lower case: `enter to confirm · esc to cancel` (`trust.raw`),
  `esc to cancel` (permission prompts), `enter to select` (`AskUserQuestion`).
- `login.raw` has an empty box with a dim placeholder, and the session is
  signed out.
