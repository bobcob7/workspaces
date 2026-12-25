# ws send

```
ws send <WORKSPACE> [--file <path> | --file - | <TEXT>] [--json]
```

Types a message into a workspace's Claude Code session, as a person replying
would: it attaches to the session, types the text at the prompt and presses
Enter, and waits until the session's transcript records it. The session keeps
running. For people and the desktop app.

Every message is pasted as one bracketed paste, so its newlines aren't taken
as Enter. It is pasted only into the empty input box of a session that is idle,
or busy (Claude Code then queues it), and is waiting for nothing; otherwise
nothing is typed. `ws` first writes the session folder's trust in Claude Code's
config, so that it can wake a stopped session.

The text is always sent as a prompt. One that starts with `!` or `/`, or is
only an exit word (`exit`, `quit`, `:q`, `:q!`, `:wq`, `:wq!`), arrives quoted,
as `> /help`: it runs no command and doesn't end the session. Control and
invisible characters that Claude Code drops are removed, and accented letters
are composed (Unicode NFC).

## Flags

| Flag | Meaning |
| --- | --- |
| `--file <path>` | Read the text from a file; `--file -` reads stdin |
| `--json` | Print the result as JSON; without it, `sent to <id>` |

Give the text as the argument or with `--file`, not both. The text can't be
blank, or hold only characters that `ws` removes, and is at most 64 KiB. Inside an agent's workspace this is `person_only`.

## JSON output

```json
{"workspace":"fix-login-d8efb24f","session":"d12c2de1","sent":true}
```

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Inside an agent's workspace, or `WS_AGENT_WORKSPACE` set | `person_only` | 4 |
| No such workspace on this machine | `workspace_not_found` | 3 |
| Blank or over-long text, or the workspace has no Claude Code session | `usage` | 2 |
| Claude Code doesn't list the session, or didn't record the message in time, or `claude attach` exited before Enter was pressed | `claude_failed` | 1 |
| Claude Code doesn't trust the session's folder, and `ws` couldn't trust it; nothing is typed | `claude_untrusted` | 1 |
| Claude isn't at an empty prompt, such as with a dialog open or unsent text in the box; open the session, or try again. If this happens after the paste, the message says the text may be left in the input box: send or clear it there | `session_dialog_open` | 1 |

## Examples

```console
$ ws send fix-login-d8efb24f "Stop and summarize where you are."
$ ws send fix-login-d8efb24f --file followup.md --json
```
