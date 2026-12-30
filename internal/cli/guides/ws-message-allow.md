# ws message allow

```
ws message allow <MESSAGE-ID> --sha256 <HASH> [--json]
```

Approves a `blocked_action` item of the feed: an action Claude Code's reviewer
blocked. A `claude-headless` agent's is listed when the auto mode classifier
denied it, but it has no terminal to type into, so it can't be allowed
(`no_terminal`): send the agent a message instead. The daemon types into the agent's session:

```
I approve the action that was just blocked. Run it once:
<command>
```

Read the whole command first (`ws message item <ID>` prints it with its hash).
`--sha256` is the item's `blocked.command_sha256`, so the approval is of the
command you were shown.

The approval is typed before any notice of an answer. While it can't be typed (a
dialog, a busy or stopped session, or one `ws` can't reach) it is tried again every 30 seconds, for 10 minutes; then the
item can be allowed again. An approval that waits is held in memory only, so a
restarted daemon types none.

If `ws` can't tell whether Claude got it (Claude didn't record it, the text was
left in the input box, an unexplained failure, or the daemon died while typing),
it is never offered or typed again, after 10 minutes and restarts too: the item
shows `blocked.allow_refused` `maybe_sent`, and the same command blocked again
is `blocked_again`. Open the session to see, then `ws message read` the item.

A second `allow` while one waits does nothing (`duplicate`). Once typed, the
item closes as `allowed`.

It is refused when `blocked.allow` is false (`blocked.allow_refused`:
`not_bash`, `subagent`, `too_long`, `hidden_characters`, `no_reviewer`,
`blocked_again`, `maybe_sent`, `no_terminal`, `unreadable_record`), when the item is closed, and when another
action of the workspace was blocked since. Open the session to decide there.
`hidden_characters` is any character that draws nothing or draws as a space
other than the ordinary one.

## Flags

| Flag | Meaning |
| --- | --- |
| `--sha256 <HASH>` | Required: the item's `command_sha256` |
| `--json` | Print the item's message as `ws message send` does; without it, one line of text |

## JSON output

```json
{"id":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","seq":7,"thread":"m-01JFA3C7XK3M9V0T8R4Q6W2B1D","kind":"note",
 "to":{"kind":"person","workspace":"","environment":""},"state":"queued","duplicate":false,"answer":null,
 "warnings":[]}
```

`state` is the item's, before the approval is typed.

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Inside an agent's workspace, or `WS_AGENT_WORKSPACE` set | `person_only` | 4 |
| An id that is no item | `no_message` | 3 |
| No `--sha256`, another command's hash, not a blocked action, or one that can't be allowed | `usage` | 2 |
| The item is closed, or a newer action was blocked | `not_a_question` | 4 |
| The ws daemon is not running: nothing was stored. Ask the person to start it (the desktop app does), then retry | `daemon_unavailable` | 1 |

## Examples

```console
$ ws message item m-01JFA3C7XK3M9V0T8R4Q6W2B1D --json
$ ws message allow m-01JFA3C7XK3M9V0T8R4Q6W2B1D --sha256 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08
```
