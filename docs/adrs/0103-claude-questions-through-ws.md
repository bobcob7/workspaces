# 0103. `ws` removes Claude's question dialog, reports blocked actions, and types only at a prompt it recognises

- Status: Proposed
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
and a short instruction, and type only when the rendered screen shows Claude's
input box.**

1. **Typing.** Before typing, `ws` checks the session's `waitingFor` and its
   trust, attaches from a folder that isn't the session's, and renders the
   screen with `github.com/charmbracelet/x/vt`. It types only if it recognises
   the empty input box, and presses Enter only if its own text is then in the
   box. Anything else is `ErrDialogOpen`, and nothing is typed. The old "type
   anyway after 10 seconds" is removed.
2. **Questions.** `--disallowedTools` gains `AskUserQuestion` for workspaces on
   this machine. Workspaces made for another machine keep it.
3. **Blocked actions.** The hook runs `ws machine hook permission-denied`, which
   reports to the daemon and always exits 0 without output.
4. **Approval.** `ws message allow <ID> --sha256 <hash>` types the approval. The
   hash is of the command the person was shown.

### Why this option

Recognising the input box fails safe: a dialog that Claude Code adds or redraws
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
- Sessions already running keep the dialog and have no hook.
- `ws` depends on more of Claude Code's behaviour. The recorded screens in
  `internal/claude/testdata/screens/` are re-recorded when it changes.

## References

[^send]: This repo at e90fa37b: `internal/claude/send.go` (`watchPrompt`, `typeMessage`).
[^evidence]: Measured 2026-12-23/24, Linux pod, Claude Code 2.1.358; few trials, one model.
[^flags]: Read 2026-12-24 from the `state.json` of a session `ws` started on Claude Code 2.1.358: `respawnFlags` holds `--settings` and `--disallowedTools=SendMessage,ListAgents`.
