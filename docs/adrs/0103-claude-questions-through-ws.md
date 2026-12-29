# 0103. `ws` removes Claude's question dialog, reports blocked actions, and types only at a prompt it recognises

- Status: Accepted (2026-12-25)
- Date: 2026-12-24
- Amends: [0047](0047-ws-continue-after-usage-limit.md) (how `ws` types into a
  session) and [0024](0024-claude-code-client.md) (the options `claude --bg` is
  started with)

## Context

### Problem

Claude Code asks the user things inside its own terminal: questions, permission
prompts and the trust dialog. `ws` can't answer them from a phone, and when it
types a message while one is open, the keys go to the dialog. How should `ws`
start and type into Claude so that questions reach the person and no dialog is
answered by accident?

### What a solution needs

1. **Never type into a dialog**, including one `ws` has never seen.
2. **Questions go through [0102](0102-person-mailbox-and-inbox.md).**
3. **The person sees a blocked action** and can approve that one action.
4. **It survives a restart** of the session.

### Relevant facts

- `Send` types when it sees `❯`, or after 10 seconds without it. Dialogs draw
  `❯` too[^send].
- `claude agents --json` gives a `waitingFor` for a permission prompt, but not
  for the trust dialog, where the session reads as stopped[^evidence].
- `agents` says `idle` with no `waitingFor` while a person's draft or `!` shell
  mode is in the input box, so it isn't enough alone[^probe].
- `claude attach` from a folder other than the session's shows no trust dialog;
  it exits 1[^evidence].
- `--settings`, `--disallowedTools` and the other start options are kept in the
  job's `respawnFlags`, which a respawn uses[^flags].
- The PermissionDenied hook, given with `--settings`, received the command and
  the reason[^evidence].
- Typing the approval followed by the command cleared a block 3 of 3
  times[^evidence].

## Decision

**We will start Claude without AskUserQuestion, with a PermissionDenied hook
and a short instruction, and type only when the session is idle or busy, waits
for nothing, and the rendered screen shows Claude's empty input box.**

1. **Typing.** `ws` types only if `claude agents --json` says `idle` or `busy`
   (a busy session queues the text) with no `waitingFor`, the folder is trusted, and the screen, rendered with
   `github.com/charmbracelet/x/vt` from a folder that isn't the session's, shows
   an empty input box. It pastes the text (bracketed paste) and presses Enter
   only if the box then holds it and the session still reads idle or busy with no
   `waitingFor`. Otherwise it
   sends no key, not Esc or Ctrl-U either, and returns `ErrDialogOpen`. The old
   "type anyway after 10 seconds" is removed.
   A message is always a prompt: one that starts with `!` (shell mode) or `/`
   (a command), or is an exit word (`exit`, `quit`, `:q`, `:q!`, `:wq`, `:wq!`),
   is pasted with `> ` in front of it. A space wouldn't do: Claude Code trims it
   before a command or an exit word[^modes].
2. **Questions.** `--disallowedTools` gains `AskUserQuestion` for workspaces on
   this machine. Workspaces made for another machine keep it.
3. **Blocked actions.** The hook runs `ws machine hook permission-denied`, which
   reports to the daemon and always exits 0 without output.
4. **Approval.** `ws message allow <ID> --sha256 <hash>` types the approval. The
   hash is of the command the person was shown.

### Why this option

Requiring both fails safe: a dialog that Claude Code adds or redraws
isn't recognised, so `ws` holds the message. Weak: a redesign of the input box
stops all typing until `ws` is updated. The message is then shown as not
delivered, and nothing is lost.

## Alternatives

### Look for known dialogs instead

**Pros**

- A redesigned input box doesn't stop typing.

**Cons**

- A new dialog gets typed into, which is the failure being fixed.

### Block AskUserQuestion with a hook

**Pros**

- The refusal can explain what to use instead.

**Cons**

- The user ruled it out: "enforce only if there's not a way to disable the tool
  entirely". There is one.

## Consequences

- One new dependency, used only by the typing code.
- A busy session is typed into, and Claude Code queues the message.
- A person can't run a slash command through `ws send` or the reply box; it
  arrives as a quoted prompt.
- A Claude Code release that adds a mode character or an exit word needs `ws`
  updated.
- A race remains between the last check and Enter. A dialog the agent raised
  there was not answered, and the message was queued[^probe]. That is
  undocumented, so tests with the real `claude` cover it. Another attached
  client acting in that window is not covered.
- A long paste is recorded inside `<pasted_content>`, which the delivery check
  must accept[^probe].
- Sessions already running keep the dialog and have no hook.
- `ws` depends on more of Claude Code's behaviour. The recorded screens in
  `internal/claude/testdata/screens/` are re-recorded when it changes.

## References

[^send]: This repo at e90fa37b: `internal/claude/send.go` (`watchPrompt`, `typeMessage`).
[^evidence]: Measured 2026-12-23/24, Linux pod, Claude Code 2.1.358; few trials, one model.
[^probe]: Measured 2026-12-24, Linux pod, Claude Code 2.1.358, a fake model server; `ws`'s typing and screen rule were imitated.
[^modes]: Measured 2026-12-24, Linux pod, Claude Code 2.1.358, a fake model server: pasted text and Enter. `#`, `&` and `?` arrived as prompts.
[^flags]: Read 2026-12-24 from the `state.json` of a session `ws` started on Claude Code 2.1.358: `respawnFlags` holds `--settings` and `--disallowedTools=SendMessage,ListAgents`.
