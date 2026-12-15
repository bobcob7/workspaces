# ws send

```
ws send <WORKSPACE> [--file <path> | --file - | <TEXT>] [--json]
```

Types a message into a workspace's Claude Code session, as a person replying
would: it attaches to the session, types the text at the prompt and presses
Enter, and waits until the session's transcript records it. The session keeps
running. A message with line breaks is typed as one bracketed paste, so its
newlines aren't taken as Enter. For people and the desktop app.

## Flags

| Flag | Meaning |
| --- | --- |
| `--file <path>` | Read the text from a file; `--file -` reads stdin |
| `--json` | Print the result as JSON; without it, `sent to <id>` |

Give the text as the argument or with `--file`, not both. The text can't be
blank and is at most 64 KiB. Inside an agent's workspace this is `person_only`.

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
| Claude Code doesn't list the session, or didn't record the message in time | `claude_failed` | 1 |

## Examples

```console
$ ws send fix-login-d8efb24f "Stop and summarize where you are."
$ ws send fix-login-d8efb24f --file followup.md --json
```
